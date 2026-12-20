CREATE TABLE entities (
  entity    TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  hlc       TEXT NOT NULL,
  PRIMARY KEY (entity, entity_id)
);
INSERT INTO entities (entity, entity_id, hlc) SELECT 'book', id, hlc FROM books;
INSERT INTO entities (entity, entity_id, hlc) SELECT 'progress', book_id, hlc FROM reading_state;
INSERT INTO entities (entity, entity_id, hlc) SELECT 'bookmark', id, hlc FROM bookmarks;
