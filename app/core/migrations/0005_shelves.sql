CREATE TABLE shelves (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  position INTEGER NOT NULL DEFAULT 0,
  hlc TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  deleted INTEGER NOT NULL DEFAULT 0 CHECK (deleted IN (0, 1))
);
CREATE TABLE shelf_items (
  shelf_id TEXT NOT NULL REFERENCES shelves(id),
  book_id TEXT NOT NULL REFERENCES books(id),
  position INTEGER NOT NULL DEFAULT 0,
  hlc TEXT NOT NULL,
  added_at INTEGER NOT NULL,
  deleted INTEGER NOT NULL DEFAULT 0 CHECK (deleted IN (0, 1)),
  PRIMARY KEY (shelf_id, book_id)
);
CREATE INDEX shelf_items_book ON shelf_items(book_id, deleted);
