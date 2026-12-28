package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProductionStaticRoutesStayPrivate(t *testing.T) {
	a, h := fixture(t)
	for _, uri := range []string{"/", "/notes/page", "/static/contentIndex.json", "/images/photo.png"} {
		w := call(h, "GET", uri, "", "", "")
		if w.Code != 302 || strings.Contains(w.Body.String(), "PRIVATE") {
			t.Fatalf("Anonymous static response: %s %d", uri, w.Code)
		}
	}
	w := call(h, "GET", "/notes/page", "", owner(t, a), "")
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self' 'unsafe-inline'") {
		t.Fatal("production note rendering unavailable")
	}
	for _, uri := range []string{"/api/unknown", "/s/invalid/other", "/internal/unknown"} {
		if call(h, "GET", uri, "", owner(t, a), "").Code != 404 {
			t.Fatal("unknown API route rendered private content")
		}
	}
}
func TestProxyRateLimitIdentity(t *testing.T) {
	a, _ := fixture(t)
	a.trustProxy = true
	for i := 0; i < 5; i++ {
		r := httptest.NewRequest("POST", "/api/auth/login", nil)
		r.RemoteAddr = "172.20.0.1:123"
		r.Header.Set("X-Real-IP", "203.0.113.1")
		if !a.rateAllowed(r) {
			t.Fatal("early rate limit")
		}
	}
	r := httptest.NewRequest("POST", "/api/auth/login", nil)
	r.RemoteAddr = "172.20.0.1:123"
	r.Header.Set("X-Real-IP", "203.0.113.2")
	if !a.rateAllowed(r) {
		t.Fatal("different client incorrectly rate limited")
	}
}
func TestGzipNegotiation(t *testing.T) {
	for _, test := range []struct {
		header string
		want   bool
	}{{"gzip", true}, {"br, gzip", true}, {"gzip;q=0", false}, {"gzip; q=0.0", false}, {"br", false}} {
		if acceptsGzip(test.header) != test.want {
			t.Fatal(test.header)
		}
	}
}
