use rusqlite::{OptionalExtension, params};

use super::*;

impl Store {
    /// A setting, or `None` when unset (Go returns `sql.ErrNoRows`).
    pub fn setting(&self, key: &str) -> Result<Option<String>> {
        Ok(self
            .db
            .query_row("SELECT v FROM sync_state WHERE k = ?1", [key], |r| r.get(0))
            .optional()?)
    }

    /// A device-local setting (not synced).
    pub fn set_setting(&mut self, key: &str, value: &str) -> Result<()> {
        self.db.execute(
            "INSERT INTO sync_state VALUES (?1, ?2) ON CONFLICT(k) DO UPDATE SET v = excluded.v",
            params![key, value],
        )?;
        Ok(())
    }

    /// Stores a user-facing preference and records it for sync.
    pub fn set_synced_setting(&mut self, key: &str, value: &str) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute(
            "INSERT INTO sync_state VALUES (?1, ?2) ON CONFLICT(k) DO UPDATE SET v = excluded.v",
            params![key, value],
        )?;
        record_upsert(
            &tx,
            "setting",
            key,
            &hlc,
            &serde_json::json!({ "key": key, "value": value }),
        )?;
        tx.commit()?;
        Ok(())
    }
}

/// Merges a remote setting op.
pub(crate) fn apply_setting(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    #[derive(serde::Deserialize)]
    struct Payload {
        #[serde(default)]
        key: String,
        #[serde(default)]
        value: String,
    }
    let mut payload: Payload = serde_json::from_str(&op.payload)?;
    if payload.key.is_empty() {
        payload.key = op.entity_id.clone();
    }
    if op.kind == "delete" {
        tx.execute("DELETE FROM sync_state WHERE k = ?1", [&payload.key])?;
    } else {
        tx.execute(
            "INSERT INTO sync_state VALUES (?1, ?2) ON CONFLICT(k) DO UPDATE SET v = excluded.v",
            params![payload.key, payload.value],
        )?;
    }
    Ok(())
}
