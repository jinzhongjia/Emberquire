CREATE TABLE embeddings (
  book_id TEXT NOT NULL REFERENCES books(id),
  chunk_id TEXT NOT NULL,
  model TEXT NOT NULL,
  vec BLOB NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (book_id, chunk_id, model)
);
