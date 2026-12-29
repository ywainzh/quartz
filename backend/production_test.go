package main

import (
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
