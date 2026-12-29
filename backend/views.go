package main

import "database/sql"

// A view belongs to the current share ID. Resetting a link starts a new counter.
// HEAD, failed authentication and attachment requests never increment it.
func (s *Store) shareViews(id string, now int64, increment bool) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var present int
	if err = tx.QueryRow("SELECT 1 FROM shares WHERE id=? AND (expires=0 OR expires>?)", id, now).Scan(&present); err != nil {
		return 0, err
	}
	if increment {
		if _, err = tx.Exec("INSERT INTO share_views(id,views) VALUES(?,1) ON CONFLICT(id) DO UPDATE SET views=views+1", id); err != nil {
			return 0, err
		}
	}
	var count int64
	err = tx.QueryRow("SELECT views FROM share_views WHERE id=?", id).Scan(&count)
	if err != nil && err != sql.ErrNoRows {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return count, nil
}
