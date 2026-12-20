CREATE TABLE annotations (
  id TEXT PRIMARY KEY,
  book_id TEXT NOT NULL REFERENCES books(id),
  locator TEXT NOT NULL,
  color TEXT NOT NULL DEFAULT 'yellow',
  text TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  hlc TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  deleted INTEGER NOT NULL DEFAULT 0 CHECK (deleted IN (0, 1))
);
CREATE INDEX annotations_book ON annotations(book_id, deleted, created_at);
