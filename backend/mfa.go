package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	qrcode "github.com/skip2/go-qrcode"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var errOTP = errors.New("invalid second factor")
var errBanned = errors.New("IP banned during authentication")

type Challenge struct {
	IP         string
	Remember   bool
	Enrollment bool
	Secret     string
}

func (s *Store) encryptSecret(secret string) (string, error) {
	block, err := aes.NewCipher(s.mfaKey)
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawStdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(secret), []byte("quartz-totp-v1"))), nil
}
func (s *Store) decryptSecret(encoded string) (string, error) {
	block, err := aes.NewCipher(s.mfaKey)
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	data, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil || len(data) < aead.NonceSize() {
		return "", errOTP
	}
	plain, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], []byte("quartz-totp-v1"))
	return string(plain), err
}
func (s *Store) mfaEnabled() (bool, error) {
	var n int
	err := s.db.QueryRow("SELECT count(*) FROM settings WHERE name='totp_secret'").Scan(&n)
	return n > 0, err
}

// Enrollment requires a server-generated key as well as the password.
func (s *Store) prepareEnrollment(output string) error {
	enabled, err := s.mfaEnabled()
	if err != nil {
		return err
	}
	if enabled {
		return errors.New("TOTP already enabled")
	}
	key := randomToken()
	_, err = s.db.Exec("INSERT INTO settings(name,value) VALUES('totp_setup',?) ON CONFLICT(name) DO UPDATE SET value=excluded.value", digest(key))
	if err != nil {
		return err
	}
	data, err := json.Marshal(map[string]string{"setupKey": key})
	if err != nil {
		return err
	}
	return os.WriteFile(output, data, 0600)
}
func (s *Store) resetMFA() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, statement := range []string{"DELETE FROM settings WHERE name IN ('totp_secret','totp_setup','totp_last_step')", "DELETE FROM totp_recovery", "DELETE FROM mfa_challenges", "DELETE FROM sessions"} {
		if _, err = tx.Exec(statement); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Store) issueChallenge(ip string, remember, enrollment bool, setupKey string, now int64) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	secret := ""
	if enrollment {
		var stored string
		if err := s.db.QueryRow("SELECT value FROM settings WHERE name='totp_setup'").Scan(&stored); err != nil || stored != digest(setupKey) {
			return "", "", errOTP
		}
		key, err := totp.Generate(totp.GenerateOpts{Issuer: "quartz", AccountName: "admin", SecretSize: 20})
		if err != nil {
			return "", "", err
		}
		secret = key.Secret()
	}
	encrypted, err := s.encryptSecret(secret)
	if err != nil {
		return "", "", err
	}
	token := randomToken()
	if _, err = s.db.Exec("DELETE FROM mfa_challenges WHERE expires<=? OR ip=?", now, ip); err != nil {
		return "", "", err
	}
	_, err = s.db.Exec("INSERT INTO mfa_challenges(digest,ip,remember,enrollment,secret,expires) VALUES(?,?,?,?,?,?)", digest(token), ip, remember, enrollment, encrypted, now+300)
	return token, secret, err
}
func (s *Store) challenge(token, ip string, now int64) (Challenge, error) {
	var x Challenge
	var encrypted string
	if len(token) != 43 {
		return x, errOTP
	}
	err := s.db.QueryRow("SELECT ip,remember,enrollment,secret FROM mfa_challenges WHERE digest=? AND ip=? AND expires>?", digest(token), ip, now).Scan(&x.IP, &x.Remember, &x.Enrollment, &encrypted)
	if err != nil {
		return x, errOTP
	}
	x.Secret, err = s.decryptSecret(encrypted)
	return x, err
}
func validateStep(code, secret string, now int64) (int64, bool) {
	for _, offset := range []int64{0, -1, 1} {
		step := now/30 + offset
		if step < 0 {
			continue
		}
		valid, err := totp.ValidateCustom(code, secret, time.Unix(step*30, 0), totp.ValidateOpts{Period: 30, Skew: 0, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err == nil && valid {
			return step, true
		}
	}
	return 0, false
}
func (s *Store) completeMFA(token, ip, code string, now int64) (string, bool, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.challenge(token, ip, now)
	if err != nil {
		return "", false, nil, errOTP
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", false, nil, err
	}
	defer tx.Rollback()
	var bannedUntil int64
	var permanent bool
	banErr := tx.QueryRow("SELECT banned_until,permanent FROM ip_security WHERE ip=?", ip).Scan(&bannedUntil, &permanent)
	if banErr != nil && banErr != sql.ErrNoRows {
		return "", false, nil, banErr
	}
	if permanent || bannedUntil > now {
		return "", false, nil, errBanned
	}
	var storedSecret string
	err = tx.QueryRow("SELECT value FROM settings WHERE name='totp_secret'").Scan(&storedSecret)
	enabled := err == nil
	if err != nil && err != sql.ErrNoRows {
		return "", false, nil, err
	}
	if x.Enrollment && enabled {
		return "", false, nil, errOTP
	}
	secret := x.Secret
	if !x.Enrollment {
		if !enabled {
			return "", false, nil, errOTP
		}
		secret, err = s.decryptSecret(storedSecret)
		if err != nil {
			return "", false, nil, err
		}
	}
	step, valid := validateStep(code, secret, now)
	if !valid {
		if x.Enrollment {
			return "", false, nil, errOTP
		}
		result, err := tx.Exec("DELETE FROM totp_recovery WHERE digest=?", digest(strings.ToUpper(strings.TrimSpace(code))))
		if err != nil {
			return "", false, nil, err
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return "", false, nil, errOTP
		}
	} else {
		var last int64
		err = tx.QueryRow("SELECT CAST(value AS INTEGER) FROM settings WHERE name='totp_last_step'").Scan(&last)
		if err != nil && err != sql.ErrNoRows {
			return "", false, nil, err
		}
		if step <= last {
			return "", false, nil, errOTP
		}
		if _, err = tx.Exec("INSERT INTO settings(name,value) VALUES('totp_last_step',?) ON CONFLICT(name) DO UPDATE SET value=excluded.value", step); err != nil {
			return "", false, nil, err
		}
	}
	var recovery []string
	if x.Enrollment {
		encrypted, err := s.encryptSecret(x.Secret)
		if err != nil {
			return "", false, nil, err
		}
		if _, err = tx.Exec("INSERT INTO settings(name,value) VALUES('totp_secret',?)", encrypted); err != nil {
			return "", false, nil, err
		}
		for i := 0; i < 8; i++ {
			raw := make([]byte, 8)
			if _, err = rand.Read(raw); err != nil {
				return "", false, nil, err
			}
			value := strings.ToUpper(hex.EncodeToString(raw))
			recovery = append(recovery, value)
			if _, err = tx.Exec("INSERT INTO totp_recovery(digest) VALUES(?)", digest(value)); err != nil {
				return "", false, nil, err
			}
		}
		for _, query := range []string{"DELETE FROM sessions", "DELETE FROM settings WHERE name='totp_setup'", "DELETE FROM mfa_challenges"} {
			if _, err = tx.Exec(query); err != nil {
				return "", false, nil, err
			}
		}
	} else {
		if _, err = tx.Exec("DELETE FROM mfa_challenges WHERE digest=?", digest(token)); err != nil {
			return "", false, nil, err
		}
	}
	session := randomToken()
	if _, err = tx.Exec("INSERT INTO sessions(digest,expires) VALUES(?,?)", digest(session), now+30*86400); err != nil {
		return "", false, nil, err
	}
	if _, err = tx.Exec("UPDATE ip_security SET failures=0,failure_start=0,totp_errors=0,totp_start=0 WHERE ip=?", ip); err != nil {
		return "", false, nil, err
	}
	if err = tx.Commit(); err != nil {
		return "", false, nil, err
	}
	return session, x.Remember, recovery, nil
}
func (a *App) beginMFA(w http.ResponseWriter, r *http.Request, remember bool) {
	enabled, err := a.store.mfaEnabled()
	if err != nil {
		fail(w, 503, "登录暂不可用")
		return
	}
	setupKey := r.Header.Get("X-Setup-Key")
	if !enabled && setupKey == "" {
		fail(w, 403, "请通过服务器提供的绑定链接启用二次验证")
		return
	}
	token, _, err := a.store.issueChallenge(a.clientIP(r), remember, !enabled, setupKey, a.now().Unix())
	if err != nil {
		fail(w, 403, "绑定授权无效")
		return
	}
	writeJSON(w, 200, map[string]any{"totpRequired": true, "challenge": token, "enrollment": !enabled})
}
func (a *App) mfaSetup(w http.ResponseWriter, r *http.Request) {
	if !a.mutation(w, r) {
		return
	}
	var input struct {
		Challenge string `json:"challenge"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	x, err := a.store.challenge(input.Challenge, a.clientIP(r), a.now().Unix())
	if err != nil || !x.Enrollment {
		fail(w, 401, "绑定请求已失效")
		return
	}
	url := "otpauth://totp/quartz:admin?secret=" + x.Secret + "&issuer=quartz&algorithm=SHA1&digits=6&period=30"
	png, err := qrcode.Encode(url, qrcode.Medium, 220)
	if err != nil {
		fail(w, 503, "二维码暂不可用")
		return
	}
	writeJSON(w, 200, map[string]string{"secret": x.Secret, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
}
func (a *App) verifyMFA(w http.ResponseWriter, r *http.Request) {
	if !a.mutation(w, r) {
		return
	}
	var input struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if _, err := a.store.challenge(input.Challenge, a.clientIP(r), a.now().Unix()); err != nil {
		fail(w, 401, "验证请求已过期，请重新登录")
		return
	}
	token, remember, codes, err := a.store.completeMFA(input.Challenge, a.clientIP(r), input.Code, a.now().Unix())
	if err == errOTP {
		a.failedLogin(w, r, true)
		return
	}
	if err == errBanned {
		a.blockIP(w, r)
		return
	}
	if err != nil {
		fail(w, 503, "验证暂不可用")
		return
	}
	if old, err := r.Cookie(a.cookieName()); err == nil {
		_ = a.store.removeSession(old.Value)
	}
	a.setSessionCookie(w, token, remember)
	writeJSON(w, 200, map[string]any{"ok": true, "recoveryCodes": codes})
}
func (a *App) setSessionCookie(w http.ResponseWriter, token string, remember bool) {
	c := &http.Cookie{Name: a.cookieName(), Value: token, Path: "/", HttpOnly: true, Secure: !a.dev, SameSite: http.SameSiteLaxMode}
	if remember {
		c.MaxAge = 30 * 86400
		c.Expires = a.now().Add(30 * 24 * time.Hour)
	}
	http.SetCookie(w, c)
}
func loadMFAKey(dir string) ([]byte, error) {
	path := filepath.Join(dir, "totp.key")
	key, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, err
		}
		err = os.WriteFile(path, key, 0600)
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("invalid TOTP encryption key")
	}
	return key, nil
}
