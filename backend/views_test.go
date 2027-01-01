package main

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestSharedViewCountAndFavicon(t *testing.T) {
	a, h := fixture(t)
	token := create(t, a, h, 7)
	for _, n := range []string{"1", "2", "3"} {
		w := call(h, "GET", "/s/"+token, "", "", "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), "<span>"+n+"</span>") {
			t.Fatal("view counter failed", w.Body.String())
		}
	}
	call(h, "HEAD", "/s/"+token, "", "", "")
	call(h, "GET", "/s/invalid", "", "", "")
	asset := base64.RawURLEncoding.EncodeToString([]byte("images/photo.png"))
	call(h, "GET", "/s/"+token+"/a/"+asset, "", "", "")
	x, _ := a.store.byToken(token, a.now().Unix())
	count, err := a.store.shareViews(x.ID, a.now().Unix(), false)
	if err != nil || count != 3 {
		t.Fatal(count, err)
	}
	for _, url := range []string{"/login", "/s/" + token, "/s/invalid"} {
		w := call(h, "GET", url, "", "", "")
		if !strings.Contains(w.Body.String(), "/_quartz/icon.png?v=0.0.3") {
			t.Fatal("missing favicon in page")
		}
	}
	icon := call(h, "GET", "/_quartz/icon.png?v=0.0.3", "", "", "")
	if icon.Code != 200 || icon.Header().Get("Content-Type") != "image/png" || !bytes.HasPrefix(icon.Body.Bytes(), []byte{137, 80, 78, 71}) {
		t.Fatal("favicon unavailable")
	}
	reset, _ := a.store.putShare("notes/page", 7, a.now().Unix(), true)
	count, err = a.store.shareViews(reset.ID, a.now().Unix(), false)
	if err != nil || count != 0 {
		t.Fatal("reset views should start fresh")
	}
	if _, err = a.store.shareViews(x.ID, a.now().Unix(), true); err == nil {
		t.Fatal("revoked share counted")
	}
}
