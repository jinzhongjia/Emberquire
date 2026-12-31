CREATE TABLE sync_skips (
  op_id TEXT PRIMARY KEY,
  entity TEXT NOT NULL DEFAULT '',
  entity_id TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
