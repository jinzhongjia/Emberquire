-- Scope devices per user so the same physical device can sign in to
-- multiple accounts without taking over another account's device row.
CREATE TABLE devices_new (
  id           TEXT NOT NULL,
  user_id      TEXT NOT NULL,
  name         TEXT NOT NULL,
  platform     TEXT NOT NULL,
  last_seq     INTEGER NOT NULL DEFAULT 0,
  last_seen_at INTEGER NOT NULL,
  revoked      INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id, id)
);
INSERT INTO devices_new (id, user_id, name, platform, last_seq, last_seen_at, revoked)
  SELECT id, user_id, name, platform, last_seq, last_seen_at, revoked FROM devices;
DROP TABLE devices;
ALTER TABLE devices_new RENAME TO devices;
CREATE INDEX idx_devices_user ON devices(user_id);

-- Fallback per-email login-code request counter for environments without
-- a Cloudflare Rate Limiting binding.
CREATE TABLE auth_requests (
  email        TEXT PRIMARY KEY,
  window_start INTEGER NOT NULL,
  count        INTEGER NOT NULL
);
