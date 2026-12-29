package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixture(t *testing.T) (*App, http.Handler) {
	t.Helper()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.db.Close() })
	hash, _ := bcrypt.GenerateFromPassword([]byte("test-password-only"), bcrypt.MinCost)
	if err = s.setPassword(string(hash)); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	files := map[string]string{
		"notes/page.html":  `<html><h1>Shared title</h1><aside>PRIVATE DIRECTORY</aside><article><p>Public content <a href="other">Other note</a><a href="https://example.com/">External</a></p><img src="../images/photo.png"><a href="../files/report.pdf">PDF</a><a href="../static/contentIndex.json">Index</a><div class="transclude"><p>PRIVATE EMBED</p><img src="../images/secret.png"></div><script>alert('secret')</script><p onclick="evil()">Safe</p><img src="javascript:alert(1)"><iframe src="../files/report.pdf"></iframe></article><script>fetch('/static/contentIndex.json')</script></html>`,
		"notes/other.html": "<h1>Private</h1><article>PRIVATE NOTE</article>", "images/photo.png": "photo", "images/secret.png": "secret", "files/report.pdf": "pdf", "static/contentIndex.json": "PRIVATE INDEX", "index.html": "<h1>Home</h1>",
	}
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		_ = os.MkdirAll(filepath.Dir(p), 0700)
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	app := newApp(s, root, "https://notes.test", false)
	app.now = func() time.Time { return time.Unix(1800000000, 0) }
	return app, app.routes()
}
func call(h http.Handler, method, uri, body, token, origin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, uri, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:12345"
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.AddCookie(&http.Cookie{Name: "__Host-quartz_session", Value: token})
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func owner(t *testing.T, a *App) string {
	t.Helper()
	token := randomToken()
	if err := a.store.addSession(token, a.now().Unix()+86400); err != nil {
		t.Fatal(err)
	}
	return token
}
func create(t *testing.T, a *App, h http.Handler, days int) string {
	t.Helper()
	data, _ := json.Marshal(map[string]any{"slug": "notes/page", "days": days})
	w := call(h, "POST", "/api/shares", string(data), owner(t, a), a.origin)
	if w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var result struct{ URL string }
	_ = json.Unmarshal(w.Body.Bytes(), &result)
	return strings.TrimPrefix(result.URL, a.origin+"/s/")
}

func TestLoginSessionAndLogout(t *testing.T) {
	a, h := fixture(t)
	if w := call(h, "POST", "/api/auth/login", `{"username":"admin","password":"wrong","remember":true}`, "", a.origin); w.Code != 401 {
		t.Fatalf("wrong password %d", w.Code)
	}
	w := call(h, "POST", "/api/auth/login", `{"username":"admin","password":"test-password-only","remember":true}`, "", a.origin)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("missing cookie")
	}
	c := cookies[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 30*86400 || c.Path != "/" {
		t.Fatal("unsafe session cookie")
	}
	var stored string
	if err := a.store.db.QueryRow("SELECT digest FROM sessions").Scan(&stored); err != nil || stored == c.Value {
		t.Fatal("session must be hashed")
	}
	if w := call(h, "GET", "/internal/auth", "", c.Value, ""); w.Code != 204 {
		t.Fatal("authenticated request rejected")
	}
	w = call(h, "POST", "/api/auth/logout", "{}", c.Value, a.origin)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if a.store.session(c.Value, a.now().Unix()) {
		t.Fatal("logout must revoke session")
	}
	if call(h, "GET", "/internal/auth", "", c.Value, "").Code != 401 {
		t.Fatal("old session accepted")
	}
}
func TestLoginCSRFAndRateLimit(t *testing.T) {
	a, h := fixture(t)
	body := `{"username":"admin","password":"test-password-only"}`
	for _, origin := range []string{"", "https://evil.test"} {
		if call(h, "POST", "/api/auth/login", body, "", origin).Code != 403 {
			t.Fatal("cross-site login accepted")
		}
	}
	for i := 0; i < 4; i++ {
		call(h, "POST", "/api/auth/login", `{"username":"admin","password":"wrong"}`, "", a.origin)
	}
	if call(h, "POST", "/api/auth/login", body, "", a.origin).Code != 429 {
		t.Fatal("rate limit missing")
	}
	a.now = func() time.Time { return time.Unix(1800007201, 0) }
	if call(h, "POST", "/api/auth/login", body, "", a.origin).Code != 200 {
		t.Fatal("rate limit did not recover")
	}
}
func TestShareManagementRequiresSessionAndOrigin(t *testing.T) {
	a, h := fixture(t)
	if call(h, "GET", "/api/shares?slug=notes/page", "", "", "").Code != 401 {
		t.Fatal("anonymous management")
	}
	session := owner(t, a)
	if call(h, "POST", "/api/shares", `{"slug":"notes/page","days":7}`, session, "https://evil.test").Code != 403 {
		t.Fatal("cross-site share mutation")
	}
	for _, body := range []string{`{"slug":"notes/page","days":8}`, `{"slug":"../private","days":7}`, `{"slug":"index","days":7}`, `{"slug":"notes/missing","days":7}`} {
		if call(h, "POST", "/api/shares", body, session, a.origin).Code == 200 {
			t.Fatal("invalid sharing request accepted")
		}
	}
	if call(h, "PUT", "/api/shares", "{}", session, a.origin).Code != 405 {
		t.Fatal("invalid method accepted")
	}
}
func TestShareLifetimes(t *testing.T) {
	for _, days := range []int{7, 15, 30, 0} {
		t.Run(string(rune('A'+days)), func(t *testing.T) {
			a, h := fixture(t)
			token := create(t, a, h, days)
			x, err := a.store.byToken(token, a.now().Unix())
			if err != nil {
				t.Fatal(err)
			}
			expected := int64(0)
			if days > 0 {
				expected = a.now().Unix() + int64(days)*86400
			}
			if x.Expires != expected {
				t.Fatal("wrong expiry")
			}
			if days > 0 {
				a.now = func() time.Time { return time.Unix(expected, 0) }
				if call(h, "GET", "/s/"+token, "", "", "").Code != 404 {
					t.Fatal("expired share accepted")
				}
				asset := base64.RawURLEncoding.EncodeToString([]byte("images/photo.png"))
				if call(h, "GET", "/s/"+token+"/a/"+asset, "", "", "").Code != 404 {
					t.Fatal("expired asset accepted")
				}
			} else {
				if _, err := a.store.byToken(token, 2000000000); err != nil {
					t.Fatal("permanent share expired")
				}
			}
		})
	}
}
func TestResetDeleteAndTamper(t *testing.T) {
	a, h := fixture(t)
	token := create(t, a, h, 7)
	session := owner(t, a)
	replacement := byte('A')
	if token[44] == replacement {
		replacement = 'B'
	}
	forged := token[:44] + string(replacement) + token[45:]
	if call(h, "GET", "/s/"+forged, "", "", "").Code != 404 {
		t.Fatal("forged token accepted")
	}
	w := call(h, "POST", "/api/shares", `{"slug":"notes/page","days":15,"reset":true}`, session, a.origin)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if call(h, "GET", "/s/"+token, "", "", "").Code != 404 {
		t.Fatal("reset did not revoke")
	}
	var reply struct{ URL string }
	_ = json.Unmarshal(w.Body.Bytes(), &reply)
	newToken := strings.TrimPrefix(reply.URL, a.origin+"/s/")
	if newToken == token || call(h, "GET", "/s/"+newToken, "", "", "").Code != 200 {
		t.Fatal("new link invalid")
	}
	if call(h, "DELETE", "/api/shares", `{"slug":"notes/page"}`, session, a.origin).Code != 200 {
		t.Fatal("delete failed")
	}
	if call(h, "GET", "/s/"+newToken, "", "", "").Code != 404 {
		t.Fatal("delete did not revoke")
	}
}
func TestSharedContentAndAssetsAreIsolated(t *testing.T) {
	a, h := fixture(t)
	token := create(t, a, h, 7)
	w := call(h, "GET", "/s/"+token, "", "", "")
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	body := w.Body.String()
	for _, secret := range []string{"PRIVATE DIRECTORY", "PRIVATE EMBED", "PRIVATE INDEX", "onclick", "javascript:", "contentIndex.json", "secret.png", "/api/shares"} {
		if strings.Contains(body, secret) {
			t.Fatalf("leaked %s", secret)
		}
	}
	if !strings.Contains(body, "Public content") || !strings.Contains(body, "Other note") || !strings.Contains(body, `target="_blank"`) {
		t.Fatal("content/link behavior missing")
	}
	if w.Header().Get("Referrer-Policy") != "no-referrer" || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("unsafe cache/referrer")
	}
	for _, resource := range []string{"images/photo.png", "files/report.pdf", "images/secret.png", "static/contentIndex.json", "notes/other.html", "../notes/other.html"} {
		asset := base64.RawURLEncoding.EncodeToString([]byte(resource))
		code := call(h, "GET", "/s/"+token+"/a/"+asset, "", "", "").Code
		want := 404
		if resource == "images/photo.png" || resource == "files/report.pdf" {
			want = 200
		}
		if code != want {
			t.Fatalf("%s: %d expected %d", resource, code, want)
		}
	}
	if call(h, "GET", "/notes/other", "", "", "").Code != 302 {
		t.Fatal("private note bypass")
	}
}
func TestPersistentSharesAndPasswordChange(t *testing.T) {
	dir := t.TempDir()
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	x, err := s.putShare("notes/page", 0, 1800000000, false)
	if err != nil {
		t.Fatal(err)
	}
	token := s.token(x)
	session := randomToken()
	_ = s.addSession(session, 2000000000)
	_ = s.db.Close()
	s, err = openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	if _, err = s.byToken(token, 1800000001); err != nil {
		t.Fatal("share lost on restart")
	}
	if !s.session(session, 1800000001) {
		t.Fatal("session lost on restart")
	}
	if err = s.setPassword("new-hash"); err != nil {
		t.Fatal(err)
	}
	if s.session(session, 1800000001) {
		t.Fatal("password change did not revoke sessions")
	}
	if _, err = s.byToken(token, 1800000001); err != nil {
		t.Fatal("password change affected sharing")
	}
}
func TestSafePathsAndSymlink(t *testing.T) {
	a, _ := fixture(t)
	for _, p := range []string{"../secret", "/etc/passwd", "notes/../index.html", ".backend/quartz-backend", "notes\\page.html"} {
		if _, err := a.safeFile(p); err == nil {
			t.Fatalf("path accepted %s", p)
		}
	}
	outside := filepath.Join(t.TempDir(), "outside.png")
	_ = os.WriteFile(outside, []byte("secret"), 0600)
	if err := os.Symlink(outside, filepath.Join(a.site, "images", "outside.png")); err == nil {
		if _, err = a.safeFile("images/outside.png"); err == nil {
			t.Fatal("symlink escaped root")
		}
	}
}
func TestExpiryUpdatesKeepLinkButReenableRotates(t *testing.T) {
	a, h := fixture(t)
	token := create(t, a, h, 7)
	session := owner(t, a)
	w := call(h, "POST", "/api/shares", `{"slug":"notes/page","days":30}`, session, a.origin)
	if w.Code != 200 || !strings.Contains(w.Body.String(), token) {
		t.Fatal("valid link should survive expiry change")
	}
	a.now = func() time.Time { return time.Unix(1800000000+30*86400, 0) }
	session = owner(t, a)
	w = call(h, "POST", "/api/shares", `{"slug":"notes/page","days":7}`, session, a.origin)
	if w.Code != 200 || strings.Contains(w.Body.String(), token) {
		t.Fatal("expired link was revived")
	}
	if _, err := a.store.byToken(token, a.now().Unix()); err == nil {
		t.Fatal("expired token revived")
	}
}
func TestConcurrentSharing(t *testing.T) {
	a, _ := fixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := a.store.putShare("notes/page", 7, a.now().Unix(), true); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var count int
	_ = a.store.db.QueryRow("SELECT count(*) FROM shares WHERE slug='notes/page'").Scan(&count)
	if count != 1 {
		t.Fatal("duplicate shares")
	}
}
func TestRedirectAndMalformedBody(t *testing.T) {
	for _, raw := range []string{"https://evil.test/", "//evil.test/", "/\\evil.test/", "/login?next=/login"} {
		if safeNext(raw) != "/" {
			t.Fatalf("unsafe redirect %s", raw)
		}
	}
	a, h := fixture(t)
	w := call(h, "POST", "/api/auth/login", strings.Repeat("x", 5000), "", a.origin)
	if w.Code != 400 {
		t.Fatal("unbounded body accepted")
	}
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewBufferString("{}"))
	req.Header.Set("Origin", a.origin)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 415 {
		t.Fatal("unexpected content type accepted")
	}
}
