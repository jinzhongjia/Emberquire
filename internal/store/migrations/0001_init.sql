CREATE TABLE books (
  id TEXT PRIMARY KEY,
  hash TEXT NOT NULL UNIQUE,
  format TEXT NOT NULL,
  path TEXT NOT NULL,
  size INTEGER NOT NULL CHECK (size >= 0),
  title TEXT NOT NULL,
  author TEXT NOT NULL DEFAULT '',
  lang TEXT,
  meta_json TEXT,
  cover_path TEXT,
  added_at INTEGER NOT NULL,
  hlc TEXT NOT NULL,
  deleted INTEGER NOT NULL DEFAULT 0 CHECK (deleted IN (0, 1))
);
CREATE TABLE reading_state (
  book_id TEXT PRIMARY KEY REFERENCES books(id),
  locator TEXT NOT NULL,
  percent REAL NOT NULL CHECK (percent BETWEEN 0 AND 1),
  hlc TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE outbox (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  op_id TEXT NOT NULL UNIQUE,
  entity TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  hlc TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('upsert', 'delete')),
  payload TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE TABLE sync_state (k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE VIRTUAL TABLE book_fts USING fts5(
  book_id UNINDEXED, chunk_id UNINDEXED, text, title_path,
  tokenize = 'unicode61'
);
