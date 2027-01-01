package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRequestPinsReleaseAndVersion(t *testing.T) {
	base := t.TempDir()
	for _, n := range []string{"first", "second"} {
		if err := os.Mkdir(filepath.Join(base, n), 0700); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(base, n, "note.html"), []byte(n), 0600)
		os.WriteFile(filepath.Join(base, n, "release.json"), []byte(`{"notesCommit":"`+n+`","publishedAt":"2027-01-01T00:00:00Z"}`), 0600)
	}
	current := filepath.Join(base, "current")
	if err := os.Symlink(filepath.Join(base, "first"), current); err != nil {
		t.Skip("symlinks unavailable", err)
	}
	a := newApp(nil, current, "https://example.com", false)
	r := a.pinRelease(httptest.NewRequest("GET", "/note", nil))
	os.Remove(current)
	os.Symlink(filepath.Join(base, "second"), current)
	fixed := a.forRequest(r)
	p, err := fixed.safeFile("note.html")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "first" {
		t.Fatal("request changed release")
	}
	if fixed.releaseVersion()["notesCommit"] != "first" {
		t.Fatal("version changed during request")
	}
	next := a.forRequest(a.pinRelease(httptest.NewRequest("GET", "/note", nil)))
	if next.releaseVersion()["notesCommit"] != "second" {
		t.Fatal("new request did not use new release")
	}
	payload, _ := json.Marshal(next.releaseVersion())
	if len(payload) == 0 {
		t.Fatal("empty version")
	}
}
