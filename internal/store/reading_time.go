package store

import (
	"context"
	"time"

	"emberquire/internal/core"
)

// RecordReading adds reading seconds for a book under today's date. Local-only
// statistics; not part of sync.
func (s *Store) RecordReading(ctx context.Context, bookID string, seconds int64) error {
	if seconds <= 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO reading_time (book_id, day, seconds) VALUES (?,?,?)
		 ON CONFLICT (book_id, day) DO UPDATE SET seconds = seconds + excluded.seconds`,
		bookID, time.Now().Format("2006-01-02"), seconds); err != nil {
		return err
	}
	return tx.Commit()
}

// ReadingStats returns per-book totals ordered by most time read.
func (s *Store) ReadingStats(ctx context.Context) ([]core.ReadingStat, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT book_id, SUM(seconds), COUNT(*) FROM reading_time GROUP BY book_id ORDER BY 2 DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var stats []core.ReadingStat
	for rows.Next() {
		var stat core.ReadingStat
		if err := rows.Scan(&stat.BookID, &stat.Seconds, &stat.Days); err != nil {
			return nil, err
		}
		stats = append(stats, stat)
	}
	return stats, rows.Err()
}

// ReadingTotal returns total reading seconds across all books.
func (s *Store) ReadingTotal(ctx context.Context) (int64, error) {
	var total int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(seconds),0) FROM reading_time`).Scan(&total)
	return total, err
}

// ReadingSince returns total seconds read in the last `days` days
// inclusive of today (local-only statistics).
func (s *Store) ReadingSince(ctx context.Context, days int) (int64, error) {
	cutoff := time.Now().AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	var total int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(seconds),0) FROM reading_time WHERE day >= ?`, cutoff).Scan(&total)
	return total, err
}
