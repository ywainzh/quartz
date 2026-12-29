package main

import (
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
)

const failureWindow = int64(15 * 60)
const banDuration = int64(2 * 60 * 60)
const strikeWindow = int64(30 * 24 * 60 * 60)

type IPStatus struct {
	IP          string `json:"ip"`
	BannedUntil int64  `json:"bannedUntil"`
	Permanent   bool   `json:"permanent"`
	Strikes     int    `json:"strikes"`
	Failures    int    `json:"failures"`
	TOTPErrors  int    `json:"totpErrors"`
}

func normalizeIP(raw string) (string, bool) {
	ip, err := netip.ParseAddr(raw)
	if err != nil || ip.Zone() != "" {
		return "", false
	}
	return ip.Unmap().String(), true
}

func (a *App) clientIP(r *http.Request) string {
	raw, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		raw = r.RemoteAddr
	}
	ip, ok := normalizeIP(raw)
	if !ok {
		return "invalid-peer"
	}
	if !a.dev && a.isTrustedProxy(ip) {
		if forwarded, valid := normalizeIP(r.Header.Get("X-Real-IP")); valid {
			return forwarded
		}
	}
	return ip
}

func (a *App) isTrustedProxy(raw string) bool {
	ip, err := netip.ParseAddr(raw)
	if err != nil {
		return false
	}
	for _, prefix := range a.trustedProxies {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Store) ipStatus(ip string, now int64) (IPStatus, error) {
	var result IPStatus
	result.IP = ip
	err := s.db.QueryRow("SELECT banned_until,permanent,failures,totp_errors FROM ip_security WHERE ip=?", ip).
		Scan(&result.BannedUntil, &result.Permanent, &result.Failures, &result.TOTPErrors)
	if err != nil && err != sql.ErrNoRows {
		return result, err
	}
	err = s.db.QueryRow("SELECT count(*) FROM ban_events WHERE ip=? AND happened_at>?", ip, now-strikeWindow).Scan(&result.Strikes)
	return result, err
}

func recordStrike(tx *sql.Tx, ip string, now int64) error {
	var until int64
	var permanent bool
	if err := tx.QueryRow("SELECT banned_until,permanent FROM ip_security WHERE ip=?", ip).Scan(&until, &permanent); err != nil {
		return err
	}
	if permanent || until > now {
		return nil
	}
	if _, err := tx.Exec("DELETE FROM ban_events WHERE ip=? AND happened_at<=?", ip, now-strikeWindow); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO ban_events(ip,happened_at) VALUES(?,?)", ip, now); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM ban_events WHERE ip=?", ip).Scan(&count); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE ip_security SET banned_until=?,permanent=?,failures=0,totp_errors=0,failure_start=0,totp_start=0 WHERE ip=?", now+banDuration, count >= 4, ip)
	return err
}

func (s *Store) loginFailure(ip string, now int64, totpError bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT OR IGNORE INTO ip_security(ip) VALUES(?)", ip); err != nil {
		return err
	}
	var start, totpStart, until int64
	var failures, totpErrors int
	var permanent bool
	if err = tx.QueryRow("SELECT failure_start,failures,totp_start,totp_errors,banned_until,permanent FROM ip_security WHERE ip=?", ip).
		Scan(&start, &failures, &totpStart, &totpErrors, &until, &permanent); err != nil {
		return err
	}
	if permanent || until > now {
		return tx.Commit()
	}
	if now-start >= failureWindow {
		start = now
		failures = 0
	}
	if now-totpStart >= failureWindow {
		totpStart = now
		totpErrors = 0
	}
	if totpError {
		totpErrors++
		if totpErrors >= 6 {
			failures++
			totpErrors = 0
			totpStart = now
		}
	} else {
		failures++
	}
	_, err = tx.Exec("UPDATE ip_security SET failure_start=?,failures=?,totp_start=?,totp_errors=? WHERE ip=?", start, failures, totpStart, totpErrors, ip)
	if err != nil {
		return err
	}
	if failures >= 4 {
		if err = recordStrike(tx, ip, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) clearLoginFailures(ip string) error {
	_, err := s.db.Exec("UPDATE ip_security SET failure_start=0,failures=0,totp_start=0,totp_errors=0 WHERE ip=?", ip)
	return err
}

func (s *Store) clearIP(ip string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"ip_security", "ban_events", "request_events"} {
		if _, err = tx.Exec("DELETE FROM "+table+" WHERE ip=?", ip); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Rate windows are exact rolling windows. Requests during an active ban never
// add events. Resource throttles do not count as ban strikes.
func (s *Store) requestAllowed(ip, kind string, now int64, limit int, strike bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT OR IGNORE INTO ip_security(ip) VALUES(?)", ip); err != nil {
		return false, err
	}
	var until int64
	var permanent bool
	if err = tx.QueryRow("SELECT banned_until,permanent FROM ip_security WHERE ip=?", ip).Scan(&until, &permanent); err != nil {
		return false, err
	}
	if permanent || until > now {
		return false, tx.Commit()
	}
	if _, err = tx.Exec("DELETE FROM request_events WHERE ip=? AND kind=? AND happened_at<=?", ip, kind, now-60); err != nil {
		return false, err
	}
	var count int
	if err = tx.QueryRow("SELECT count(*) FROM request_events WHERE ip=? AND kind=?", ip, kind).Scan(&count); err != nil {
		return false, err
	}
	if count >= limit {
		if strike {
			if err = recordStrike(tx, ip, now); err != nil {
				return false, err
			}
		}
		return false, tx.Commit()
	}
	if _, err = tx.Exec("INSERT INTO request_events(ip,kind,happened_at) VALUES(?,?,?)", ip, kind, now); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (a *App) blockIP(w http.ResponseWriter, r *http.Request) bool {
	status, err := a.store.ipStatus(a.clientIP(r), a.now().Unix())
	if err != nil {
		fail(w, 503, "服务暂不可用")
		return true
	}
	if status.Permanent {
		fail(w, 403, "此 IP 已禁止访问")
		return true
	}
	if status.BannedUntil > a.now().Unix() {
		w.Header().Set("Retry-After", strconv.FormatInt(status.BannedUntil-a.now().Unix(), 10))
		fail(w, 429, "此 IP 暂时禁止访问，请稍后重试")
		return true
	}
	return false
}

func (a *App) securityCheck(w http.ResponseWriter, r *http.Request) bool {
	peer, _, _ := net.SplitHostPort(r.RemoteAddr)
	if r.URL.Path == "/healthz" && net.ParseIP(peer).IsLoopback() && r.Header.Get("X-Real-IP") == "" {
		return true
	}
	if a.blockIP(w, r) {
		return false
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		return true
	}
	kind := ""
	limit := 0
	strike := false
	if strings.HasPrefix(r.URL.Path, "/s/") {
		segments := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		kind = "share"
		limit = 60
		strike = true
		if len(segments) >= 4 && segments[2] == "a" {
			kind = "resource"
			limit = 300
			strike = false
		}
	} else if strings.HasPrefix(r.URL.Path, "/_quartz/") {
		kind = "resource"
		limit = 300
	} else if strings.HasPrefix(r.URL.Path, "/static/") || strings.HasSuffix(r.URL.Path, ".css") || strings.HasSuffix(r.URL.Path, ".js") {
		kind = "resource"
		limit = 300
	}
	if kind == "" {
		return true
	}
	allowed, err := a.store.requestAllowed(a.clientIP(r), kind, a.now().Unix(), limit, strike)
	if err != nil {
		fail(w, 503, "服务暂不可用")
		return false
	}
	if allowed {
		return true
	}
	if strike {
		if !a.blockIP(w, r) {
			w.Header().Set("Retry-After", "60")
			fail(w, 429, "请求过于频繁，请稍后重试")
		}
	} else {
		w.Header().Set("Retry-After", "60")
		fail(w, 429, "请求过于频繁，请稍后重试")
	}
	return false
}

func (a *App) failedLogin(w http.ResponseWriter, r *http.Request, isTOTP bool) {
	if err := a.store.loginFailure(a.clientIP(r), a.now().Unix(), isTOTP); err != nil {
		fail(w, 503, "服务暂不可用")
		return
	}
	if a.blockIP(w, r) {
		return
	}
	text := "账号或密码不正确"
	if isTOTP {
		text = "验证码或恢复码不正确"
	}
	fail(w, 401, text)
}

func parseProxyPrefixes(raw string) ([]netip.Prefix, error) {
	result := []netip.Prefix{}
	for _, part := range strings.Split(raw, ",") {
		p, err := netip.ParsePrefix(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy prefix")
		}
		result = append(result, p)
	}
	return result, nil
}
