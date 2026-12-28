package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDevelopmentRouterIsAuthenticated(t *testing.T) {
	a, _ := fixture(t)
	a.dev = true
	a.origin = "http://localhost:8090"
	h := a.routes()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/notes/page", nil))
	if w.Code != 302 {
		t.Fatalf("expected login redirect, got %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/login", nil))
	if w.Code != 200 || w.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("login must render with CSP")
	}
}

func TestDevelopmentStaticPagesAndFolderIndexes(t *testing.T) {
	a, _ := fixture(t)
	a.dev = true
	a.origin = "http://localhost:8090"
	for name, content := range map[string]string{
		"论坛收藏/index.html":          "<h1>论坛收藏</h1>",
		"论坛收藏/linux-do/index.html": "<h1>LINUX DO</h1>",
		"notes/version-1.2.html":   "<h1>Version note</h1>",
		"empty/hidden.txt":         "Do not list this directory",
	} {
		filename := filepath.Join(a.site, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	h := a.routes()
	session := owner(t, a)
	for _, test := range []struct {
		uri, content string
		code         int
	}{
		{"/", "Home", 200},
		{"/论坛收藏/", "论坛收藏", 200},
		{"/论坛收藏", "论坛收藏", 200},
		{"/论坛收藏/linux-do/", "LINUX DO", 200},
		{"/论坛收藏/linux-do", "LINUX DO", 200},
		{"/notes/page", "Public content", 200},
		{"/notes/page.html", "Public content", 200},
		{"/notes/version-1.2", "Version note", 200},
		{"/images/photo.png", "photo", 200},
		{"/empty/", "", 404},
		{"/missing/", "", 404},
	} {
		t.Run(test.uri, func(t *testing.T) {
			r := httptest.NewRequest("GET", test.uri, nil)
			r.AddCookie(&http.Cookie{Name: a.cookieName(), Value: session})
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != test.code || !strings.Contains(w.Body.String(), test.content) {
				t.Fatalf("%s: status %d, expected %d, body: %s", test.uri, w.Code, test.code, w.Body.String())
			}
		})
	}
}
