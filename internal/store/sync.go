package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"emberquire/internal/core"
	"github.com/oklog/ulid/v2"
)

// OutboxOp is one pending local change waiting to be pushed.
type OutboxOp struct {
	Seq      int64
	OpID     string
	Entity   string
	EntityID string
	HLC      string
	Kind     string
	Payload  json.RawMessage
}

// RemoteOp is an op pulled from the server (or returned as a conflict),
// with the payload already decrypted to plaintext JSON.
type RemoteOp struct {
	Seq      int64
	OpID     string
	DeviceID string
	Entity   string
	EntityID string
	HLC      string
	Kind     string
	Payload  json.RawMessage
}

func (s *Store) Outbox(ctx context.Context, limit int) ([]OutboxOp, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT seq, op_id, entity, entity_id, hlc, kind, payload FROM outbox ORDER BY seq LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ops := []OutboxOp{}
	for rows.Next() {
		var op OutboxOp
		var payload string
		if err := rows.Scan(&op.Seq, &op.OpID, &op.Entity, &op.EntityID, &op.HLC, &op.Kind, &payload); err != nil {
			return nil, err
		}
		op.Payload = json.RawMessage(payload)
		ops = append(ops, op)
	}
	return ops, rows.Err()
}

// DeviceID returns the stable local device ULID, creating it on first use.
func (s *Store) DeviceID(ctx context.Context) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO sync_state VALUES ('device_id', ?)", ulid.Make().String()); err != nil {
		return "", err
	}
	var device string
	if err := tx.QueryRowContext(ctx, "SELECT v FROM sync_state WHERE k = 'device_id'").Scan(&device); err != nil {
		return "", err
	}
	return device, tx.Commit()
}

// MarkBookLocal records that a previously cloud-only book now has its
// file on this device. Device-local state only — nothing is enqueued.
func (s *Store) MarkBookLocal(ctx context.Context, id, path string, size int64) error {
	result, err := s.db.ExecContext(ctx, "UPDATE books SET path = ?, size = ? WHERE id = ?", path, size, id)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		if err == nil {
			err = sql.ErrNoRows
		}
		return err
	}
	return nil
}

// Cursor returns the highest server seq applied locally.
func (s *Store) Cursor(ctx context.Context) (int64, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT v FROM sync_state WHERE k = 'last_seq'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var seq int64
	_, err = fmt.Sscanf(raw, "%d", &seq)
	return seq, err
}

// FinishPush acknowledges pushed ops, stores the batch-start cursor, and
// applies conflict winners returned by the server — all in one transaction.
func (s *Store) FinishPush(ctx context.Context, maxSeq, cursor int64, conflicts []RemoteOp) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE seq <= ?", maxSeq); err != nil {
		return err
	}
	if err := setCursor(ctx, tx, cursor); err != nil {
		return err
	}
	for _, op := range conflicts {
		if err := applyOpIsolated(ctx, tx, op); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ApplyRemote merges one pulled batch and advances the cursor atomically.
func (s *Store) ApplyRemote(ctx context.Context, ops []RemoteOp, nextSeq int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, op := range ops {
		if err := applyOpIsolated(ctx, tx, op); err != nil {
			return err
		}
	}
	if err := setCursor(ctx, tx, nextSeq); err != nil {
		return err
	}
	return tx.Commit()
}

// RecordSkip logs a remote op that could not be opened before reaching the
// store (for example a corrupt E2EE envelope) without blocking the batch.
func (s *Store) RecordSkip(ctx context.Context, opID, entity, entityID, message string) {
	_, _ = s.db.ExecContext(ctx,
		"INSERT INTO sync_skips (op_id, entity, entity_id, error, created_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT(op_id) DO NOTHING",
		opID, entity, entityID, message, time.Now().UnixMilli())
}

// applyOpIsolated runs applyOp under a savepoint. Malformed remote payloads
// roll back only that op, are recorded in sync_skips, and let the rest of
// the batch and cursor advance so a bad op cannot wedge sync forever.
func applyOpIsolated(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	if _, err := tx.ExecContext(ctx, "SAVEPOINT apply_op"); err != nil {
		return err
	}
	err := applyOp(ctx, tx, op)
	if err != nil {
		if _, rerr := tx.ExecContext(ctx, "ROLLBACK TO apply_op"); rerr != nil {
			return rerr
		}
		if _, rerr := tx.ExecContext(ctx, "RELEASE apply_op"); rerr != nil {
			return rerr
		}
		_, _ = tx.ExecContext(ctx,
			"INSERT INTO sync_skips (op_id, entity, entity_id, error, created_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT(op_id) DO NOTHING",
			op.OpID, op.Entity, op.EntityID, err.Error(), time.Now().UnixMilli())
		return nil
	}
	_, err = tx.ExecContext(ctx, "RELEASE apply_op")
	return err
}

func setCursor(ctx context.Context, tx *sql.Tx, seq int64) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO sync_state VALUES ('last_seq', ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v", strconv.FormatInt(seq, 10))
	return err
}

// observe folds a remote HLC into the local clock so future local writes
// sort after everything already seen.
func observe(ctx context.Context, tx *sql.Tx, hlc string) error {
	prefix, _, _ := strings.Cut(hlc, "@")
	if len(prefix) != 25 {
		return nil
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO sync_state VALUES ('hlc', ?) ON CONFLICT(k) DO UPDATE SET v = MAX(v, excluded.v)", prefix)
	return err
}

func applyOp(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	if err := observe(ctx, tx, op.HLC); err != nil {
		return err
	}
	var current string
	err := tx.QueryRowContext(ctx, "SELECT hlc FROM entities WHERE entity = ? AND entity_id = ?", op.Entity, op.EntityID).Scan(&current)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && current >= op.HLC {
		return nil // local state is already at least as new
	}
	switch op.Entity {
	case "book":
		if err := applyBook(ctx, tx, op); err != nil {
			return err
		}
	case "progress":
		if err := applyProgress(ctx, tx, op); err != nil {
			return err
		}
	case "annotation":
		if err := applyAnnotation(ctx, tx, op); err != nil {
			return err
		}
	case "bookmark":
		if err := applyBookmark(ctx, tx, op); err != nil {
			return err
		}
	case "conversation":
		if err := applyConversation(ctx, tx, op); err != nil {
			return err
		}
	case "message":
		if err := applyMessage(ctx, tx, op); err != nil {
			return err
		}
	case "shelf":
		if err := applyShelf(ctx, tx, op); err != nil {
			return err
		}
	case "shelf_item":
		if err := applyShelfItem(ctx, tx, op); err != nil {
			return err
		}
	case "tag":
		if err := applyTag(ctx, tx, op); err != nil {
			return err
		}
	case "setting":
		if err := applySetting(ctx, tx, op); err != nil {
			return err
		}
	}
	return markEntity(ctx, tx, op.Entity, op.EntityID, op.HLC)
}

func stubBook(ctx context.Context, tx *sql.Tx, id, hlc string) error {
	_, err := tx.ExecContext(ctx,
		"INSERT INTO books (id, hash, format, path, size, title, author, added_at, hlc) SELECT ?, 'pending:' || ?, '', '', 0, '', '', ?, ? WHERE NOT EXISTS (SELECT 1 FROM books WHERE id = ?)",
		id, id, time.Now().UnixMilli(), hlc, id)
	return err
}

func applyBook(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	if op.Kind == "delete" {
		_, err := tx.ExecContext(ctx, "UPDATE books SET deleted = 1, hlc = ? WHERE id = ?", op.HLC, op.EntityID)
		return err
	}
	var book core.Book
	if err := json.Unmarshal(op.Payload, &book); err != nil {
		return err
	}
	if book.ID == "" {
		book.ID = op.EntityID
	}
	// The file itself is synced separately; a book arriving from another
	// device has no local path until downloaded.
	_, err := tx.ExecContext(ctx,
		`INSERT INTO books (id, hash, format, path, size, title, author, cover_path, added_at, hlc)
		 VALUES (?, ?, ?, '', ?, ?, ?, NULL, ?, ?)
		 ON CONFLICT(hash) DO UPDATE SET title = excluded.title, author = excluded.author, format = excluded.format, size = excluded.size, hlc = excluded.hlc`,
		book.ID, book.Hash, book.Format, book.Size, book.Title, book.Author, book.AddedAt.UnixMilli(), op.HLC)
	return err
}

func applyProgress(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	if op.Kind == "delete" {
		_, err := tx.ExecContext(ctx, "DELETE FROM reading_state WHERE book_id = ?", op.EntityID)
		return err
	}
	var payload struct {
		BookID  string       `json:"bookId"`
		Locator core.Locator `json:"locator"`
	}
	if err := json.Unmarshal(op.Payload, &payload); err != nil {
		return err
	}
	bookID := payload.BookID
	if bookID == "" {
		bookID = op.EntityID
	}
	if err := stubBook(ctx, tx, bookID, op.HLC); err != nil {
		return err
	}
	data, err := json.Marshal(payload.Locator)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		"INSERT INTO reading_state (book_id, locator, percent, hlc, updated_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT(book_id) DO UPDATE SET locator = excluded.locator, percent = excluded.percent, hlc = excluded.hlc, updated_at = excluded.updated_at",
		bookID, string(data), payload.Locator.Percent, op.HLC, time.Now().UnixMilli())
	return err
}

func applyBookmark(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	if op.Kind == "delete" {
		_, err := tx.ExecContext(ctx, "UPDATE bookmarks SET deleted = 1, hlc = ? WHERE id = ?", op.HLC, op.EntityID)
		return err
	}
	var mark core.Bookmark
	if err := json.Unmarshal(op.Payload, &mark); err != nil {
		return err
	}
	if mark.ID == "" {
		mark.ID = op.EntityID
	}
	if err := stubBook(ctx, tx, mark.BookID, op.HLC); err != nil {
		return err
	}
	data, err := json.Marshal(mark.Locator)
	if err != nil {
		return err
	}
	created := mark.CreatedAt.UnixMilli()
	if created == 0 {
		created = time.Now().UnixMilli()
	}
	_, err = tx.ExecContext(ctx,
		"INSERT INTO bookmarks (id, book_id, locator, label, hlc, created_at) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET locator = excluded.locator, label = excluded.label, hlc = excluded.hlc, deleted = 0",
		mark.ID, mark.BookID, string(data), mark.Label, op.HLC, created)
	return err
}

func applySetting(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	var payload struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal(op.Payload, &payload); err != nil {
		return err
	}
	if payload.Key == "" {
		payload.Key = op.EntityID
	}
	if op.Kind == "delete" {
		_, err := tx.ExecContext(ctx, "DELETE FROM sync_state WHERE k = ?", payload.Key)
		return err
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO sync_state VALUES (?, ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v", payload.Key, payload.Value)
	return err
}
