package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"emberquire/internal/core"
	"github.com/oklog/ulid/v2"
)

// UpsertAnnotation inserts or updates a highlight/note, recording the
// entity revision and outbox op in the same transaction.
func (s *Store) UpsertAnnotation(ctx context.Context, ann core.Annotation) (core.Annotation, error) {
	data, err := json.Marshal(ann.Locator)
	if err != nil {
		return ann, err
	}
	now := time.Now().UTC()
	if ann.ID == "" {
		ann.ID = ulid.Make().String()
	}
	if ann.CreatedAt.IsZero() {
		ann.CreatedAt = now
	}
	ann.UpdatedAt = now
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ann, err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return ann, err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO annotations (id, book_id, locator, color, text, note, source, hlc, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET locator = excluded.locator, color = excluded.color,
		   text = excluded.text, note = excluded.note, source = excluded.source, hlc = excluded.hlc, updated_at = excluded.updated_at, deleted = 0`,
		ann.ID, ann.BookID, string(data), ann.Color, ann.Text, ann.Note, ann.Source, hlc,
		ann.CreatedAt.UnixMilli(), ann.UpdatedAt.UnixMilli())
	if err != nil {
		return ann, err
	}
	if err := markEntity(ctx, tx, "annotation", ann.ID, hlc); err != nil {
		return ann, err
	}
	if err := enqueue(ctx, tx, "annotation", ann.ID, hlc, "upsert", ann); err != nil {
		return ann, err
	}
	return ann, tx.Commit()
}

func (s *Store) Annotations(ctx context.Context, bookID string) ([]core.Annotation, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, book_id, locator, color, text, note, source, created_at, updated_at FROM annotations WHERE book_id = ? AND deleted = 0 ORDER BY created_at, id",
		bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	anns := []core.Annotation{}
	for rows.Next() {
		var ann core.Annotation
		var data string
		var created, updated int64
		if err := rows.Scan(&ann.ID, &ann.BookID, &data, &ann.Color, &ann.Text, &ann.Note, &ann.Source, &created, &updated); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &ann.Locator); err != nil {
			return nil, err
		}
		ann.CreatedAt = time.UnixMilli(created).UTC()
		ann.UpdatedAt = time.UnixMilli(updated).UTC()
		anns = append(anns, ann)
	}
	return anns, rows.Err()
}

func (s *Store) DeleteAnnotation(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE annotations SET deleted = 1, hlc = ?, updated_at = ? WHERE id = ? AND deleted = 0", hlc, time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		if err == nil {
			err = sql.ErrNoRows
		}
		return err
	}
	if err := markEntity(ctx, tx, "annotation", id, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "annotation", id, hlc, "delete", struct {
		ID string `json:"id"`
	}{id}); err != nil {
		return err
	}
	return tx.Commit()
}

func applyAnnotation(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	if op.Kind == "delete" {
		_, err := tx.ExecContext(ctx, "UPDATE annotations SET deleted = 1, hlc = ? WHERE id = ?", op.HLC, op.EntityID)
		return err
	}
	var ann core.Annotation
	if err := json.Unmarshal(op.Payload, &ann); err != nil {
		return err
	}
	if ann.ID == "" {
		ann.ID = op.EntityID
	}
	if err := stubBook(ctx, tx, ann.BookID, op.HLC); err != nil {
		return err
	}
	data, err := json.Marshal(ann.Locator)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	created, updated := ann.CreatedAt.UnixMilli(), ann.UpdatedAt.UnixMilli()
	if created == 0 {
		created = now
	}
	if updated == 0 {
		updated = now
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO annotations (id, book_id, locator, color, text, note, source, hlc, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET locator = excluded.locator, color = excluded.color,
		   text = excluded.text, note = excluded.note, source = excluded.source, hlc = excluded.hlc, updated_at = excluded.updated_at, deleted = 0`,
		ann.ID, ann.BookID, string(data), ann.Color, ann.Text, ann.Note, ann.Source, op.HLC, created, updated)
	return err
}
