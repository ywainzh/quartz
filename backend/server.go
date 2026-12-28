package main

import (
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed web/*
var web embed.FS

type attempt struct {
	count int
	until time.Time
}
type App struct {
	trustProxy   bool
	store        *Store
	site, origin string
	dev          bool
	now          func() time.Time
	mu           sync.Mutex
	attempts     map[string]attempt
	loginSlots   chan struct{}
}

func newApp(s *Store, site, origin string, dev bool) *App {
	return &App{store: s, site: site, origin: strings.TrimRight(origin, "/"), dev: dev, now: time.Now, attempts: map[string]attempt{}, loginSlots: make(chan struct{}, 2)}
}
func (a *App) cookieName() string {
	if a.dev {
		return "quartz_dev_session"
	}
	return "__Host-quartz_session"
}
func (a *App) authenticated(r *http.Request) bool {
	c, err := r.Cookie(a.cookieName())
	return err == nil && len(c.Value) == 43 && a.store.session(c.Value, a.now().Unix())
}
func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"version": version, "commit": commit})
	})
	mux.HandleFunc("GET /login", a.loginPage)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("GET /api/auth/session", func(w http.ResponseWriter, r *http.Request) {
		if !a.authenticated(r) {
			fail(w, 401, "请先登录")
			return
		}
		writeJSON(w, 200, map[string]string{"user": "admin"})
	})
	mux.HandleFunc("GET /internal/auth", func(w http.ResponseWriter, r *http.Request) {
		if !a.authenticated(r) {
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(204)
	})
	for _, method := range []string{"GET", "POST", "DELETE"} {
		mux.HandleFunc(method+" /api/shares", a.manageShare)
	}
	mux.HandleFunc("GET /s/{token}", a.sharedPage)
	mux.HandleFunc("GET /s/{token}/a/{asset}", a.sharedAsset)
	mux.HandleFunc("GET /_quartz/{file}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("file")
		if name != "web.css" && name != "web.js" {
			http.NotFound(w, r)
			return
		}
		b, err := web.ReadFile("web/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
		w.Write(b)
	})
	{
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/internal/") || strings.HasPrefix(r.URL.Path, "/s/") || strings.HasPrefix(r.URL.Path, "/_quartz/") {
				http.NotFound(w, r)
				return
			}
			if !a.authenticated(r) {
				http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), 302)
				return
			}
			p := strings.TrimPrefix(r.URL.Path, "/")
			// Match Nginx's clean note URLs and directory index pages, without
			// exposing filesystem directory listings or redirecting to index.html.
			p = strings.TrimSuffix(p, "/")
			candidates := []string{p, p + ".html", p + "/index.html"}
			if p == "" {
				candidates = []string{"index.html"}
			}
			for _, candidate := range candidates {
				f, err := a.safeFile(candidate)
				if err != nil {
					continue
				}
				info, err := os.Stat(f)
				if err != nil || !info.Mode().IsRegular() {
					continue
				}
				if acceptsGzip(r.Header.Get("Accept-Encoding")) {
					if compressed, err := a.safeFile(candidate + ".gz"); err == nil {
						if stat, err := os.Stat(compressed); err == nil && stat.Mode().IsRegular() {
							w.Header().Set("Content-Encoding", "gzip")
							w.Header().Set("Vary", "Accept-Encoding")
							w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(candidate)))
							http.ServeFile(w, r, compressed)
							return
						}
					}
				}
				http.ServeFile(w, r, f)
				return
			}
			http.NotFound(w, r)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store, max-age=0")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' https: data:; media-src 'self' https:; font-src 'self'; connect-src 'self'; object-src 'none'; frame-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if !strings.HasPrefix(r.URL.Path, "/s/") && !strings.HasPrefix(r.URL.Path, "/_quartz/") && !strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/internal/") && r.URL.Path != "/login" {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' https: data:; media-src 'self' https:; font-src 'self'; connect-src 'self'; object-src 'self'; frame-src 'self' https:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		} // Private Quartz pages need their inline bootstrap; public share pages remain strict.
		mux.ServeHTTP(w, r)
	})
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
func (a *App) mutation(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Origin") != a.origin {
		fail(w, 403, "请求来源无效")
		return false
	}
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "application/json" {
		fail(w, 415, "请求格式无效")
		return false
	}
	return true
}
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(v) != nil {
		fail(w, 400, "请求内容无效")
		return false
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		fail(w, 400, "请求内容无效")
		return false
	}
	return true
}
func (a *App) rateAllowed(r *http.Request) bool {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	// Production only listens on loopback; Nginx overwrites X-Real-IP.
	if (net.ParseIP(ip).IsLoopback() || a.trustProxy) && !a.dev && net.ParseIP(r.Header.Get("X-Real-IP")) != nil {
		ip = r.Header.Get("X-Real-IP")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for k, v := range a.attempts {
		if !v.until.After(now) {
			delete(a.attempts, k)
		}
	}
	x := a.attempts[ip]
	if x.until.IsZero() {
		if len(a.attempts) >= 256 {
			return false
		}
		x.until = now.Add(10 * time.Minute)
	}
	x.count++
	a.attempts[ip] = x
	return x.count <= 5
}
func (a *App) login(w http.ResponseWriter, r *http.Request) {
	if !a.mutation(w, r) {
		return
	}
	if !a.rateAllowed(r) {
		w.Header().Set("Retry-After", "600")
		fail(w, 429, "尝试过多，请稍后再试")
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Remember bool   `json:"remember"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if len(input.Password) > 72 {
		fail(w, 401, "账号或密码不正确")
		return
	}
	select {
	case a.loginSlots <- struct{}{}:
		defer func() { <-a.loginSlots }()
	default:
		fail(w, 429, "请稍后再试")
		return
	}
	hash, err := a.store.password()
	if err != nil {
		fail(w, 503, "登录暂不可用")
		return
	}
	passwordOK := bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password)) == nil
	if !passwordOK || subtle.ConstantTimeCompare([]byte(input.Username), []byte("admin")) != 1 {
		fail(w, 401, "账号或密码不正确")
		return
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if (net.ParseIP(ip).IsLoopback() || a.trustProxy) && !a.dev && net.ParseIP(r.Header.Get("X-Real-IP")) != nil {
		ip = r.Header.Get("X-Real-IP")
	}
	a.mu.Lock()
	delete(a.attempts, ip)
	a.mu.Unlock()
	token := randomToken()
	expires := a.now().Add(30 * 24 * time.Hour)
	if err := a.store.addSession(token, expires.Unix()); err != nil {
		fail(w, 503, "登录暂不可用")
		return
	}
	// Successful re-login replaces and revokes the previous session.
	if old, err := r.Cookie(a.cookieName()); err == nil {
		_ = a.store.removeSession(old.Value)
	}
	c := &http.Cookie{Name: a.cookieName(), Value: token, Path: "/", HttpOnly: true, Secure: !a.dev, SameSite: http.SameSiteLaxMode}
	if input.Remember {
		c.MaxAge = 30 * 86400
		c.Expires = expires
	}
	http.SetCookie(w, c)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if !a.mutation(w, r) {
		return
	}
	if c, err := r.Cookie(a.cookieName()); err == nil {
		_ = a.store.removeSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: a.cookieName(), Path: "/", MaxAge: -1, HttpOnly: true, Secure: !a.dev, SameSite: http.SameSiteLaxMode})
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func validSlug(slug string) bool {
	if slug == "" || len(slug) > 1500 || strings.ContainsAny(slug, "\\?#%\x00") || path.Clean(slug) != slug || strings.HasPrefix(slug, "/") {
		return false
	}
	for _, part := range strings.Split(slug, "/") {
		if strings.HasPrefix(part, ".") || part == "private" || part == "templates" {
			return false
		}
	}
	return slug != "index" && slug != "404" && !strings.HasPrefix(slug, "tags/") && !strings.HasSuffix(slug, "/index")
}
func (a *App) shareInfo(x Share) map[string]any {
	expired := x.Expires != 0 && x.Expires <= a.now().Unix()
	return map[string]any{"enabled": true, "expired": expired, "days": x.Days, "expiresAt": x.Expires, "url": a.origin + "/s/" + a.store.token(x)}
}
func (a *App) manageShare(w http.ResponseWriter, r *http.Request) {
	if !a.authenticated(r) {
		fail(w, 401, "请先登录")
		return
	}
	if r.Method == "GET" {
		slug := r.URL.Query().Get("slug")
		if !validSlug(slug) {
			fail(w, 400, "此页面不支持分享")
			return
		}
		x, err := a.store.share(slug)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, 200, map[string]bool{"enabled": false})
			return
		}
		if err != nil {
			fail(w, 503, "分享暂不可用")
			return
		}
		writeJSON(w, 200, a.shareInfo(x))
		return
	}
	if r.Method != "POST" && r.Method != "DELETE" {
		w.Header().Set("Allow", "GET, POST, DELETE")
		fail(w, 405, "请求方式无效")
		return
	}
	if !a.mutation(w, r) {
		return
	}
	var input struct {
		Slug  string `json:"slug"`
		Days  int    `json:"days"`
		Reset bool   `json:"reset"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !validSlug(input.Slug) {
		fail(w, 400, "此页面不支持分享")
		return
	}
	if r.Method == "DELETE" {
		if a.store.deleteShare(input.Slug) != nil {
			fail(w, 503, "删除失败")
			return
		}
		writeJSON(w, 200, map[string]bool{"enabled": false})
		return
	}
	if input.Days != 0 && input.Days != 7 && input.Days != 15 && input.Days != 30 {
		fail(w, 400, "有效期无效")
		return
	}
	if _, _, err := a.document(input.Slug, "preview"); err != nil {
		fail(w, 404, "笔记不存在")
		return
	}
	x, err := a.store.putShare(input.Slug, input.Days, a.now().Unix(), input.Reset)
	if err != nil {
		fail(w, 503, "分享暂不可用")
		return
	}
	writeJSON(w, 200, a.shareInfo(x))
}
func (a *App) safeFile(relative string) (string, error) {
	if relative == "" || path.Clean(relative) != relative || strings.HasPrefix(relative, "/") || strings.ContainsAny(relative, "\\\x00") {
		return "", sql.ErrNoRows
	}
	for _, part := range strings.Split(relative, "/") {
		if strings.HasPrefix(part, ".") {
			return "", sql.ErrNoRows
		}
	}
	root, err := filepath.EvalSymlinks(a.site)
	if err != nil {
		return "", err
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", sql.ErrNoRows
	}
	return target, nil
}
