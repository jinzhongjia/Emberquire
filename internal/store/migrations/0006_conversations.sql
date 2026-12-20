CREATE TABLE conversations (
  id TEXT PRIMARY KEY,
  book_id TEXT REFERENCES books(id),
  title TEXT NOT NULL DEFAULT '',
  hlc TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  deleted INTEGER NOT NULL DEFAULT 0 CHECK (deleted IN (0, 1))
);
CREATE INDEX conversations_book ON conversations(book_id, deleted, created_at);
CREATE TABLE messages (
  id TEXT PRIMARY KEY,
  conversation_id TEXT NOT NULL REFERENCES conversations(id),
  role TEXT NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
  content TEXT NOT NULL,
  hlc TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  deleted INTEGER NOT NULL DEFAULT 0 CHECK (deleted IN (0, 1))
);
CREATE INDEX messages_conversation ON messages(conversation_id, deleted, created_at);
