package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

type releaseRootKey struct{}

func (a *App) forRequest(r *http.Request) *App {
	copy := *a
	if root, ok := r.Context().Value(releaseRootKey{}).(string); ok {
		copy.site = root
	}
	return &copy
}

func (a *App) pinRelease(r *http.Request) *http.Request {
	root, err := filepath.EvalSymlinks(a.site)
	if err != nil {
		root = filepath.Join(a.site, ".unavailable")
	}
	return r.WithContext(context.WithValue(r.Context(), releaseRootKey{}, root))
}

func (a *App) releaseVersion() map[string]string {
	result := map[string]string{"version": version, "commit": commit}
	f, err := os.Open(filepath.Join(a.site, "release.json"))
	if err != nil {
		return result
	}
	defer f.Close()
	var release struct {
		NotesCommit string `json:"notesCommit"`
		PublishedAt string `json:"publishedAt"`
	}
	if json.NewDecoder(io.LimitReader(f, 65536)).Decode(&release) == nil {
		result["notesCommit"] = release.NotesCommit
		result["notesPublishedAt"] = release.PublishedAt
	}
	return result
}
