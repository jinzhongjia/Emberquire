CREATE TABLE bookmarks (
  id TEXT PRIMARY KEY,
  book_id TEXT NOT NULL REFERENCES books(id),
  locator TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  hlc TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  deleted INTEGER NOT NULL DEFAULT 0 CHECK (deleted IN (0, 1))
);
CREATE INDEX bookmarks_book ON bookmarks(book_id, deleted);
