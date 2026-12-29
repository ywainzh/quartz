package main

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestFailuresBansAndPermanentIP(t *testing.T) {
	a, h := fixture(t)
	ip := "127.0.0.1"
	now := a.now().Unix()
	for round := 0; round < 4; round++ {
		for i := 0; i < 4; i++ {
			w := call(h, "POST", "/api/auth/login", `{"username":"admin","password":"wrong"}`, "", a.origin)
			expected := 401
			if i == 3 {
				expected = 429
				if round == 3 {
					expected = 403
				}
			}
			if w.Code != expected {
				t.Fatalf("round %d attempt %d: %d %s", round, i, w.Code, w.Body.String())
			}
		}
		s, err := a.store.ipStatus(ip, a.now().Unix())
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 20; i++ {
			call(h, "GET", "/login", "", "", "")
		}
		after, _ := a.store.ipStatus(ip, a.now().Unix())
		if after.Strikes != s.Strikes || after.BannedUntil != s.BannedUntil {
			t.Fatal("Blocked requests escalated or extended ban")
		}
		if round < 3 {
			now += 7201
			a.now = func() time.Time { return time.Unix(now, 0) }
		}
	}
	s, _ := a.store.ipStatus(ip, now)
	if !s.Permanent || s.Strikes != 4 {
		t.Fatal(s)
	}
	if call(h, "GET", "/api/auth/session", "", owner(t, a), "").Code != 403 {
		t.Fatal("existing session bypassed ban")
	}
	if err := a.store.clearIP(ip); err != nil {
		t.Fatal(err)
	}
	if call(h, "GET", "/login", "", "", "").Code != 200 {
		t.Fatal("unban failed")
	}
}
func TestTOTPFailuresConvertAndWindow(t *testing.T) {
	a, _ := fixture(t)
	ip := "192.0.2.3"
	now := a.now().Unix()
	for i := 0; i < 5; i++ {
		if err := a.store.loginFailure(ip, now, true); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := a.store.ipStatus(ip, now)
	if s.Failures != 0 || s.TOTPErrors != 5 {
		t.Fatal(s)
	}
	a.store.loginFailure(ip, now, true)
	s, _ = a.store.ipStatus(ip, now)
	if s.Failures != 1 || s.TOTPErrors != 0 {
		t.Fatal(s)
	}
	for i := 0; i < 2; i++ {
		a.store.loginFailure(ip, now, false)
	}
	if err := a.store.clearLoginFailures(ip); err != nil {
		t.Fatal(err)
	}
	s, _ = a.store.ipStatus(ip, now)
	if s.Failures != 0 {
		t.Fatal(s)
	}
	for i := 0; i < 3; i++ {
		a.store.loginFailure(ip, now, false)
	}
	a.store.loginFailure(ip, now+900, false)
	s, _ = a.store.ipStatus(ip, now+900)
	if s.Failures != 1 || s.BannedUntil != 0 {
		t.Fatal("window not reset", s)
	}
}
func TestShareRequestAndResourceLimits(t *testing.T) {
	a, h := fixture(t)
	token := create(t, a, h, 7)
	for i := 0; i < 60; i++ {
		if call(h, "GET", "/s/"+token, "", "", "").Code != 200 {
			t.Fatal(i)
		}
	}
	w := call(h, "HEAD", "/s/invalid", "", "", "")
	if w.Code != 429 || w.Header().Get("Retry-After") != "7200" {
		t.Fatal(w.Code, w.Header())
	}
	a.store.clearIP("127.0.0.1")
	for i := 0; i < 300; i++ {
		if call(h, "GET", "/_quartz/web.css", "", "", "").Code != 200 {
			t.Fatal(i)
		}
	}
	if call(h, "GET", "/_quartz/web.css", "", "", "").Code != 429 {
		t.Fatal("missing resource limit")
	}
	s, _ := a.store.ipStatus("127.0.0.1", a.now().Unix())
	if s.Strikes != 0 {
		t.Fatal("resource limit escalates ban")
	}
	if call(h, "GET", "/s/"+token, "", "", "").Code != 200 {
		t.Fatal("resources counted as page visits")
	}
}
func TestBanPersistenceAndStrikeExpiry(t *testing.T) {
	dir := t.TempDir()
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		s.loginFailure("2001:db8::1", 1800000000, false)
	}
	s.db.Close()
	s, err = openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	state, _ := s.ipStatus("2001:db8::1", 1800000001)
	if state.Strikes != 1 || state.BannedUntil != 1800007200 {
		t.Fatal(state)
	}
	for i := 0; i < 4; i++ {
		s.loginFailure("2001:db8::1", 1800000000+strikeWindow+1, false)
	}
	state, _ = s.ipStatus("2001:db8::1", 1800000000+strikeWindow+1)
	if state.Strikes != 1 || state.Permanent {
		t.Fatal(state)
	}
}
func TestConcurrentFailedLoginIsAtomic(t *testing.T) {
	a, _ := fixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := a.store.loginFailure("192.0.2.4", a.now().Unix(), false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	s, _ := a.store.ipStatus("192.0.2.4", a.now().Unix())
	if s.Strikes != 1 {
		t.Fatal(s)
	}
}
func TestTrustedProxyAndHealth(t *testing.T) {
	a, _ := fixture(t)
	a.trustedProxies, _ = parseProxyPrefixes("172.28.250.1/32")
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "198.51.100.1:4"
	r.Header.Set("X-Real-IP", "192.0.2.1")
	if a.clientIP(r) != "198.51.100.1" {
		t.Fatal("untrusted IP header")
	}
	r.RemoteAddr = "172.28.250.1:4"
	if a.clientIP(r) != "192.0.2.1" {
		t.Fatal("trusted proxy not used")
	}
	a.store.loginFailure("127.0.0.1", a.now().Unix(), false)
	for i := 0; i < 3; i++ {
		a.store.loginFailure("127.0.0.1", a.now().Unix(), false)
	}
	h := a.routes()
	r = httptest.NewRequest("GET", "/healthz", nil)
	r.RemoteAddr = "127.0.0.1:4"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatal("internal health blocked")
	}
	r = httptest.NewRequest("GET", "/healthz", nil)
	r.RemoteAddr = "127.0.0.1:4"
	r.Header.Set("X-Real-IP", "127.0.0.1")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 429 {
		t.Fatal("public health bypassed ban")
	}
}
