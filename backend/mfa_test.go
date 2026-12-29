package main

import (
	"encoding/json"
	"github.com/pquerna/otp/totp"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func setupChallenge(t *testing.T, a *App) (string, string) {
	t.Helper()
	key := randomToken()
	a.store.db.Exec("INSERT INTO settings(name,value) VALUES('totp_setup',?) ON CONFLICT(name) DO UPDATE SET value=excluded.value", digest(key))
	token, secret, err := a.store.issueChallenge("127.0.0.1", true, true, key, a.now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	return token, secret
}
func codeAt(t *testing.T, secret string, now int64) string {
	t.Helper()
	code, err := totp.GenerateCode(secret, time.Unix(now, 0))
	if err != nil {
		t.Fatal(err)
	}
	return code
}
func TestMFAEnrollmentAndRecovery(t *testing.T) {
	a, h := fixture(t)
	a.requireMFA = true
	h = a.routes()
	if call(h, "POST", "/api/auth/login", `{"username":"admin","password":"test-password-only"}`, "", a.origin).Code != 403 {
		t.Fatal("unenrolled password bypass")
	}
	oldSession := owner(t, a)
	token, secret := setupChallenge(t, a)
	body, _ := json.Marshal(map[string]string{"challenge": token})
	w := call(h, "POST", "/api/auth/totp/setup", string(body), "", a.origin)
	if w.Code != 200 || !strings.Contains(w.Body.String(), secret) {
		t.Fatal("QR setup missing")
	}
	body, _ = json.Marshal(map[string]string{"challenge": token, "code": codeAt(t, secret, a.now().Unix())})
	w = call(h, "POST", "/api/auth/totp", string(body), "", a.origin)
	if w.Code != 200 || len(w.Result().Cookies()) != 1 {
		t.Fatal(w.Body.String())
	}
	var r struct{ RecoveryCodes []string }
	json.Unmarshal(w.Body.Bytes(), &r)
	if len(r.RecoveryCodes) != 8 {
		t.Fatal("recovery codes missing")
	}
	if a.store.session(oldSession, a.now().Unix()) {
		t.Fatal("old session survived enrollment")
	}
	var encrypted string
	a.store.db.QueryRow("SELECT value FROM settings WHERE name='totp_secret'").Scan(&encrypted)
	if encrypted == secret || strings.Contains(encrypted, secret) {
		t.Fatal("plaintext secret")
	}
	recovered, err := a.store.decryptSecret(encrypted)
	if err != nil || recovered != secret {
		t.Fatal("secret decrypt failed")
	}
	token, _, err = a.store.issueChallenge("127.0.0.1", false, false, "", a.now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = a.store.completeMFA(token, "127.0.0.1", codeAt(t, secret, a.now().Unix()), a.now().Unix()); err != errOTP {
		t.Fatal("TOTP replay accepted")
	}
	if _, _, _, err = a.store.completeMFA(token, "127.0.0.1", r.RecoveryCodes[0], a.now().Unix()); err != nil {
		t.Fatal(err)
	}
	token, _, _ = a.store.issueChallenge("127.0.0.1", false, false, "", a.now().Unix())
	if _, _, _, err = a.store.completeMFA(token, "127.0.0.1", r.RecoveryCodes[0], a.now().Unix()); err != errOTP {
		t.Fatal("recovery replay accepted")
	}
}
func TestMFAChallengeExpiryBindingAndErrorConversion(t *testing.T) {
	a, h := fixture(t)
	a.requireMFA = true
	h = a.routes()
	token, secret := setupChallenge(t, a)
	if _, err := a.store.challenge(token, "192.0.2.1", a.now().Unix()); err != errOTP {
		t.Fatal("IP binding missing")
	}
	if _, err := a.store.challenge(token, "127.0.0.1", a.now().Unix()+300); err != errOTP {
		t.Fatal("expired challenge accepted")
	}
	for i := 0; i < 6; i++ {
		body, _ := json.Marshal(map[string]string{"challenge": token, "code": "wrong"})
		if call(h, "POST", "/api/auth/totp", string(body), "", a.origin).Code != 401 {
			t.Fatal(i)
		}
	}
	s, _ := a.store.ipStatus("127.0.0.1", a.now().Unix())
	if s.Failures != 1 || s.TOTPErrors != 0 {
		t.Fatal(s)
	}
	for _, offset := range []int64{-30, 0, 30} {
		if _, valid := validateStep(codeAt(t, secret, a.now().Unix()+offset), secret, a.now().Unix()); !valid {
			t.Fatal(offset)
		}
	}
	if _, valid := validateStep("12", secret, a.now().Unix()); valid {
		t.Fatal("short code accepted")
	}
}
func TestMFASuccessAndConcurrentCodeReuse(t *testing.T) {
	a, _ := fixture(t)
	token, secret := setupChallenge(t, a)
	_, _, _, err := a.store.completeMFA(token, "127.0.0.1", codeAt(t, secret, a.now().Unix()), a.now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	now := a.now().Unix() + 30
	token, _, _ = a.store.issueChallenge("127.0.0.1", true, false, "", now)
	var wg sync.WaitGroup
	success := make(chan bool, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _, err := a.store.completeMFA(token, "127.0.0.1", codeAt(t, secret, now), now)
			success <- err == nil
		}()
	}
	wg.Wait()
	close(success)
	count := 0
	for ok := range success {
		if ok {
			count++
		}
	}
	if count != 1 {
		t.Fatal(count)
	}
}
func TestMFAResetAndPersistence(t *testing.T) {
	dir := t.TempDir()
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.prepareEnrollment(filepath.Join(dir, "enroll.json")); err != nil {
		t.Fatal(err)
	}
	secret := "JBSWY3DPEHPK3PXP"
	encrypted, _ := s.encryptSecret(secret)
	s.db.Exec("INSERT INTO settings(name,value) VALUES('totp_secret',?)", encrypted)
	s.db.Close()
	s, err = openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	var e string
	s.db.QueryRow("SELECT value FROM settings WHERE name='totp_secret'").Scan(&e)
	v, err := s.decryptSecret(e)
	if err != nil || v != secret {
		t.Fatal("mfa key persistence")
	}
	if err = s.resetMFA(); err != nil {
		t.Fatal(err)
	}
	if enabled, _ := s.mfaEnabled(); enabled {
		t.Fatal("reset failed")
	}
}

func TestPasswordChallengeDoesNotClearFailures(t *testing.T) {
	a, _ := fixture(t)
	a.requireMFA = true
	h := a.routes()
	token, secret := setupChallenge(t, a)
	if _, _, _, err := a.store.completeMFA(token, "127.0.0.1", codeAt(t, secret, a.now().Unix()), a.now().Unix()); err != nil {
		t.Fatal(err)
	}
	if err := a.store.loginFailure("127.0.0.1", a.now().Unix(), false); err != nil {
		t.Fatal(err)
	}
	w := call(h, "POST", "/api/auth/login", `{"username":"admin","password":"test-password-only","remember":true}`, "", a.origin)
	if w.Code != 200 || len(w.Result().Cookies()) != 0 {
		t.Fatal("password-only login created session")
	}
	var result struct {
		Challenge    string
		TOTPRequired bool
	}
	json.Unmarshal(w.Body.Bytes(), &result)
	if !result.TOTPRequired || result.Challenge == "" {
		t.Fatal("missing second factor")
	}
	state, _ := a.store.ipStatus("127.0.0.1", a.now().Unix())
	if state.Failures != 1 {
		t.Fatal("password cleared failure counters")
	}
	now := a.now().Unix() + 30
	a.now = func() time.Time { return time.Unix(now, 0) }
	body, _ := json.Marshal(map[string]string{"challenge": result.Challenge, "code": codeAt(t, secret, now)})
	w = call(h, "POST", "/api/auth/totp", string(body), "", a.origin)
	if w.Code != 200 || len(w.Result().Cookies()) != 1 {
		t.Fatal(w.Body.String())
	}
	state, _ = a.store.ipStatus("127.0.0.1", now)
	if state.Failures != 0 || state.TOTPErrors != 0 {
		t.Fatal("MFA success did not clear counters")
	}
}
