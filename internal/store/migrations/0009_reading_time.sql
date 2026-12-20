CREATE TABLE reading_time (
  book_id TEXT NOT NULL REFERENCES books(id) ON DELETE CASCADE,
  day TEXT NOT NULL,
  seconds INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (book_id, day)
);
