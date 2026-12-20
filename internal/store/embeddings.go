package store

import (
	"context"
	"encoding/binary"
	"math"
	"time"
)

// Embeddings are a local cache: vectors can be recomputed from book
// text, so they are never synced through the outbox.

func vecToBlob(vec []float32) []byte {
	blob := make([]byte, len(vec)*4)
	for i, v := range vec {
		binary.LittleEndian.PutUint32(blob[i*4:], math.Float32bits(v))
	}
	return blob
}

func blobToVec(blob []byte) []float32 {
	vec := make([]float32, len(blob)/4)
	for i := range vec {
		vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[i*4:]))
	}
	return vec
}

func (s *Store) SaveEmbedding(ctx context.Context, bookID, chunkID, model string, vec []float32) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO embeddings (book_id, chunk_id, model, vec, created_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(book_id, chunk_id, model) DO UPDATE SET vec = excluded.vec`,
		bookID, chunkID, model, vecToBlob(vec), time.Now().UnixMilli())
	return err
}

// EmbeddingsFor loads every stored vector of a book under a model.
func (s *Store) EmbeddingsFor(ctx context.Context, bookID, model string) (map[string][]float32, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT chunk_id, vec FROM embeddings WHERE book_id = ? AND model = ?", bookID, model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]float32{}
	for rows.Next() {
		var chunkID string
		var blob []byte
		if err := rows.Scan(&chunkID, &blob); err != nil {
			return nil, err
		}
		out[chunkID] = blobToVec(blob)
	}
	return out, rows.Err()
}

// ChunkIDs lists the indexed text chunk IDs of a book (ascending).
func (s *Store) ChunkIDs(ctx context.Context, bookID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT chunk_id FROM book_fts WHERE book_id = ? ORDER BY CAST(chunk_id AS INTEGER)", bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
