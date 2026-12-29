package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type Store struct {
	db     *sql.DB
	key    []byte
	mfaKey []byte
	mu     sync.Mutex
}
type Share struct {
	ID      string
	Slug    string
	Days    int
	Expires int64
	Created int64
}

func openStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	keyPath := filepath.Join(dir, "share.key")
	key, err := os.ReadFile(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, err
		}
		if err = os.WriteFile(keyPath, key, 0600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("Invalid persistent share key")
	}
	dbPath := filepath.Join(dir, "quartz.sqlite")
	db, err := sql.Open("sqlite", filepath.ToSlash(dbPath))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON;
 CREATE TABLE IF NOT EXISTS settings (name TEXT PRIMARY KEY, value TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS sessions (digest TEXT PRIMARY KEY, expires INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS shares (id TEXT PRIMARY KEY, slug TEXT NOT NULL UNIQUE, days INTEGER NOT NULL, expires INTEGER NOT NULL, created INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS ip_security(ip TEXT PRIMARY KEY, failure_start INTEGER NOT NULL DEFAULT 0, failures INTEGER NOT NULL DEFAULT 0, totp_start INTEGER NOT NULL DEFAULT 0, totp_errors INTEGER NOT NULL DEFAULT 0, banned_until INTEGER NOT NULL DEFAULT 0, permanent INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE IF NOT EXISTS ban_events(ip TEXT NOT NULL,happened_at INTEGER NOT NULL);
 CREATE INDEX IF NOT EXISTS ban_ip_time ON ban_events(ip,happened_at);
 CREATE TABLE IF NOT EXISTS request_events(ip TEXT NOT NULL,kind TEXT NOT NULL,happened_at INTEGER NOT NULL);
 CREATE INDEX IF NOT EXISTS request_ip_kind_time ON request_events(ip,kind,happened_at);
 CREATE TABLE IF NOT EXISTS mfa_challenges(digest TEXT PRIMARY KEY,ip TEXT NOT NULL,remember INTEGER NOT NULL,enrollment INTEGER NOT NULL,secret TEXT NOT NULL,expires INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS totp_recovery(digest TEXT PRIMARY KEY);
 CREATE TABLE IF NOT EXISTS share_views(id TEXT PRIMARY KEY,views INTEGER NOT NULL DEFAULT 0);
 PRAGMA user_version=2;`)
	if err != nil {
		db.Close()
		return nil, err
	}
	if err = os.Chmod(dbPath, 0600); err != nil {
		db.Close()
		return nil, err
	}
	mfaKey, err := loadMFAKey(dir)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, key: key, mfaKey: mfaKey}, nil
}
func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func digest(token string) string { d := sha256.Sum256([]byte(token)); return hex.EncodeToString(d[:]) }
func (s *Store) password() (string, error) {
	var value string
	err := s.db.QueryRow("SELECT value FROM settings WHERE name='password'").Scan(&value)
	return value, err
}
func (s *Store) setPassword(hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO settings(name,value) VALUES('password',?) ON CONFLICT(name) DO UPDATE SET value=excluded.value", hash); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM sessions"); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM mfa_challenges"); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) session(token string, now int64) bool {
	var n int
	return s.db.QueryRow("SELECT 1 FROM sessions WHERE digest=? AND expires>?", digest(token), now).Scan(&n) == nil
}
func (s *Store) addSession(token string, expires int64) error {
	_, err := s.db.Exec("INSERT INTO sessions(digest,expires) VALUES(?,?)", digest(token), expires)
	return err
}
func (s *Store) removeSession(token string) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE digest=?", digest(token))
	return err
}
func (s *Store) cleanup(now int64) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE expires<=?;DELETE FROM mfa_challenges WHERE expires<=?;DELETE FROM request_events WHERE happened_at<=?;DELETE FROM ban_events WHERE happened_at<=?;DELETE FROM ip_security WHERE permanent=0 AND banned_until<=? AND failure_start<=? AND totp_start<=? AND ip NOT IN (SELECT ip FROM ban_events);DELETE FROM share_views WHERE id NOT IN (SELECT id FROM shares);", now, now, now-60, now-strikeWindow, now, now-failureWindow, now-failureWindow)
	return err
}
func scanShare(row *sql.Row) (Share, error) {
	var x Share
	err := row.Scan(&x.ID, &x.Slug, &x.Days, &x.Expires, &x.Created)
	return x, err
}
func (s *Store) share(slug string) (Share, error) {
	return scanShare(s.db.QueryRow("SELECT id,slug,days,expires,created FROM shares WHERE slug=?", slug))
}
func (s *Store) token(x Share) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte("quartz-share-v1:" + x.ID))
	return x.ID + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
func (s *Store) byToken(token string, now int64) (Share, error) {
	id, _, found := strings.Cut(token, ".")
	if !found || len(id) != 43 || len(token) != 87 {
		return Share{}, sql.ErrNoRows
	}
	x, err := scanShare(s.db.QueryRow("SELECT id,slug,days,expires,created FROM shares WHERE id=?", id))
	if err != nil || !hmac.Equal([]byte(token), []byte(s.token(x))) || (x.Expires != 0 && x.Expires <= now) {
		return Share{}, sql.ErrNoRows
	}
	return x, nil
}
func (s *Store) putShare(slug string, days int, now int64, reset bool) (Share, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.share(slug)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Share{}, err
	}
	if x.ID == "" || reset || (x.Expires != 0 && x.Expires <= now) {
		x = Share{ID: randomToken(), Slug: slug, Created: now}
	}
	x.Days = days
	x.Expires = 0
	if days > 0 {
		x.Expires = now + int64(days)*86400
	}
	_, err = s.db.Exec("INSERT INTO shares(id,slug,days,expires,created) VALUES(?,?,?,?,?) ON CONFLICT(slug) DO UPDATE SET id=excluded.id,days=excluded.days,expires=excluded.expires,created=excluded.created", x.ID, x.Slug, x.Days, x.Expires, x.Created)
	return x, err
}
func (s *Store) deleteShare(slug string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec("DELETE FROM shares WHERE slug=?", slug)
	return err
}
