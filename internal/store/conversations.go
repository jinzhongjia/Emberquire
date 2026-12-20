package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"emberquire/internal/core"
	"github.com/oklog/ulid/v2"
)

func (s *Store) CreateConversation(ctx context.Context, bookID, title string) (core.Conversation, error) {
	conv := core.Conversation{ID: ulid.Make().String(), BookID: bookID, Title: title, CreatedAt: time.Now().UTC()}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return conv, err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return conv, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO conversations (id, book_id, title, hlc, created_at) VALUES (?, ?, ?, ?, ?)", conv.ID, bookID, title, hlc, conv.CreatedAt.UnixMilli()); err != nil {
		return conv, err
	}
	if err := markEntity(ctx, tx, "conversation", conv.ID, hlc); err != nil {
		return conv, err
	}
	if err := enqueue(ctx, tx, "conversation", conv.ID, hlc, "upsert", conv); err != nil {
		return conv, err
	}
	return conv, tx.Commit()
}

func (s *Store) Conversations(ctx context.Context, bookID string) ([]core.Conversation, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, COALESCE(book_id,''), title, created_at FROM conversations WHERE book_id = ? AND deleted = 0 ORDER BY created_at, id", bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	convs := []core.Conversation{}
	for rows.Next() {
		var conv core.Conversation
		var created int64
		if err := rows.Scan(&conv.ID, &conv.BookID, &conv.Title, &created); err != nil {
			return nil, err
		}
		conv.CreatedAt = time.UnixMilli(created).UTC()
		convs = append(convs, conv)
	}
	return convs, rows.Err()
}

func (s *Store) AddMessage(ctx context.Context, msg core.Message) (core.Message, error) {
	if msg.ID == "" {
		msg.ID = ulid.Make().String()
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now().UTC()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return msg, err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return msg, err
	}
	citations, err := encodeCitations(msg.Citations)
	if err != nil {
		return msg, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO messages (id, conversation_id, role, content, citations, hlc, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)", msg.ID, msg.ConversationID, msg.Role, msg.Content, citations, hlc, msg.CreatedAt.UnixMilli()); err != nil {
		return msg, err
	}
	if err := markEntity(ctx, tx, "message", msg.ID, hlc); err != nil {
		return msg, err
	}
	if err := enqueue(ctx, tx, "message", msg.ID, hlc, "upsert", msg); err != nil {
		return msg, err
	}
	return msg, tx.Commit()
}

func (s *Store) Messages(ctx context.Context, conversationID string) ([]core.Message, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, conversation_id, role, content, citations, created_at FROM messages WHERE conversation_id = ? AND deleted = 0 ORDER BY created_at, id", conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	msgs := []core.Message{}
	for rows.Next() {
		var msg core.Message
		var raw string
		var created int64
		if err := rows.Scan(&msg.ID, &msg.ConversationID, &msg.Role, &msg.Content, &raw, &created); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &msg.Citations); err != nil {
			msg.Citations = nil
		}
		msg.CreatedAt = time.UnixMilli(created).UTC()
		msgs = append(msgs, msg)
	}
	return msgs, rows.Err()
}

func encodeCitations(citations []core.Citation) (string, error) {
	if len(citations) == 0 {
		return "[]", nil
	}
	data, err := json.Marshal(citations)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// EnsureConversation returns the first conversation for a book, creating
// one when none exists (AI panel uses a single thread per book).
func (s *Store) EnsureConversation(ctx context.Context, bookID, title string) (core.Conversation, error) {
	convs, err := s.Conversations(ctx, bookID)
	if err != nil {
		return core.Conversation{}, err
	}
	if len(convs) > 0 {
		return convs[0], nil
	}
	return s.CreateConversation(ctx, bookID, title)
}

func applyConversation(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	if op.Kind == "delete" {
		_, err := tx.ExecContext(ctx, "UPDATE conversations SET deleted = 1, hlc = ? WHERE id = ?", op.HLC, op.EntityID)
		return err
	}
	var conv core.Conversation
	if err := json.Unmarshal(op.Payload, &conv); err != nil {
		return err
	}
	if conv.ID == "" {
		conv.ID = op.EntityID
	}
	if conv.BookID != "" {
		if err := stubBook(ctx, tx, conv.BookID, op.HLC); err != nil {
			return err
		}
	}
	created := conv.CreatedAt.UnixMilli()
	if created == 0 {
		created = time.Now().UnixMilli()
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO conversations (id, book_id, title, hlc, created_at) VALUES (?, NULLIF(?, ''), ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET title = excluded.title, book_id = excluded.book_id, hlc = excluded.hlc, deleted = 0`,
		conv.ID, conv.BookID, conv.Title, op.HLC, created)
	return err
}

func applyMessage(ctx context.Context, tx *sql.Tx, op RemoteOp) error {
	if op.Kind == "delete" {
		_, err := tx.ExecContext(ctx, "UPDATE messages SET deleted = 1, hlc = ? WHERE id = ?", op.HLC, op.EntityID)
		return err
	}
	var msg core.Message
	if err := json.Unmarshal(op.Payload, &msg); err != nil {
		return err
	}
	if msg.ID == "" {
		msg.ID = op.EntityID
	}
	if msg.ConversationID == "" {
		return nil
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO conversations (id, book_id, title, hlc, created_at) SELECT ?, NULL, '', ?, ? WHERE NOT EXISTS (SELECT 1 FROM conversations WHERE id = ?)",
		msg.ConversationID, op.HLC, time.Now().UnixMilli(), msg.ConversationID); err != nil {
		return err
	}
	created := msg.CreatedAt.UnixMilli()
	if created == 0 {
		created = time.Now().UnixMilli()
	}
	role := msg.Role
	if role != "user" && role != "assistant" && role != "system" {
		role = "assistant"
	}
	citations, err := encodeCitations(msg.Citations)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO messages (id, conversation_id, role, content, citations, hlc, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET role = excluded.role, content = excluded.content, citations = excluded.citations, hlc = excluded.hlc, deleted = 0`,
		msg.ID, msg.ConversationID, role, msg.Content, citations, op.HLC, created)
	return err
}

// DeleteConversation tombstones a conversation and every live message in
// it so the removal propagates to other devices.
func (s *Store) DeleteConversation(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	hlc, err := revision(ctx, tx)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE conversations SET deleted = 1, hlc = ? WHERE id = ? AND deleted = 0", hlc, id)
	if err != nil {
		return err
	}
	if count, err := result.RowsAffected(); err != nil || count == 0 {
		if err == nil {
			err = sql.ErrNoRows
		}
		return err
	}
	msgRows, err := tx.QueryContext(ctx, "SELECT id FROM messages WHERE conversation_id = ? AND deleted = 0", id)
	if err != nil {
		return err
	}
	var msgIDs []string
	for msgRows.Next() {
		var mid string
		if err := msgRows.Scan(&mid); err != nil {
			msgRows.Close()
			return err
		}
		msgIDs = append(msgIDs, mid)
	}
	msgRows.Close()
	for _, mid := range msgIDs {
		if _, err := tx.ExecContext(ctx, "UPDATE messages SET deleted = 1, hlc = ? WHERE id = ?", hlc, mid); err != nil {
			return err
		}
		if err := markEntity(ctx, tx, "message", mid, hlc); err != nil {
			return err
		}
		if err := enqueue(ctx, tx, "message", mid, hlc, "delete", struct {
			ID string `json:"id"`
		}{mid}); err != nil {
			return err
		}
	}
	if err := markEntity(ctx, tx, "conversation", id, hlc); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, "conversation", id, hlc, "delete", struct {
		ID string `json:"id"`
	}{id}); err != nil {
		return err
	}
	return tx.Commit()
}
