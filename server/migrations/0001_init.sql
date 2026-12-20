-- Emberquire sync schema (D1). Mirrors docs/design.md section 12.2.

CREATE TABLE users (
  id              TEXT PRIMARY KEY,
  email           TEXT NOT NULL UNIQUE,
  created_at      INTEGER NOT NULL,
  quota_bytes     INTEGER NOT NULL DEFAULT 5368709120,
  e2ee            INTEGER NOT NULL DEFAULT 0,
  kdf_salt        TEXT,
  wrapped_key     TEXT,
  key_check       TEXT
);

CREATE TABLE devices (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL REFERENCES users(id),
  name         TEXT NOT NULL,
  platform     TEXT NOT NULL,
  last_seq     INTEGER NOT NULL DEFAULT 0,
  last_seen_at INTEGER NOT NULL,
  revoked      INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_devices_user ON devices(user_id);

CREATE TABLE auth_codes (
  email      TEXT NOT NULL,
  code_hash  TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  attempts   INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (email, code_hash)
);

CREATE TABLE sessions (
  id                 TEXT PRIMARY KEY,   -- SHA-256(access token)
  user_id            TEXT NOT NULL,
  device_id          TEXT NOT NULL,
  refresh_hash       TEXT NOT NULL,      -- SHA-256(refresh token)
  prev_refresh_hash  TEXT,               -- previous refresh hash for reuse detection
  access_expires_at  INTEGER NOT NULL,
  expires_at         INTEGER NOT NULL,
  created_at         INTEGER NOT NULL,
  revoked            INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_sessions_refresh ON sessions(refresh_hash);
CREATE INDEX idx_sessions_prev_refresh ON sessions(prev_refresh_hash);

CREATE TABLE sync_seqs (
  user_id TEXT PRIMARY KEY,
  seq     INTEGER NOT NULL
);

CREATE TABLE ops (
  user_id     TEXT NOT NULL,
  seq         INTEGER NOT NULL,
  op_id       TEXT NOT NULL,
  device_id   TEXT NOT NULL,
  entity_type TEXT NOT NULL,
  entity_id   TEXT NOT NULL,
  hlc         TEXT NOT NULL,
  kind        TEXT NOT NULL,
  payload     TEXT NOT NULL,
  created_at  INTEGER NOT NULL,
  PRIMARY KEY (user_id, seq),
  UNIQUE (user_id, op_id)
);

CREATE TABLE entities (
  user_id     TEXT NOT NULL,
  entity_type TEXT NOT NULL,
  entity_id   TEXT NOT NULL,
  hlc         TEXT NOT NULL,
  deleted     INTEGER NOT NULL,
  payload     TEXT NOT NULL,
  updated_at  INTEGER NOT NULL,
  PRIMARY KEY (user_id, entity_type, entity_id)
);

CREATE TABLE books (
  user_id    TEXT NOT NULL,
  hash       TEXT NOT NULL,
  size       INTEGER NOT NULL,
  format     TEXT NOT NULL,
  r2_key     TEXT NOT NULL,
  payload    TEXT,
  deleted    INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (user_id, hash)
);
