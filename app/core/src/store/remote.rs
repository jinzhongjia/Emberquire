//! The sync-facing half of the store (Go `sync.go`): reading the outbox and
//! merging pulled ops by HLC last-writer-wins. The network client is a later
//! stage; this is everything it needs from the database.

use rusqlite::{OptionalExtension, params};
use serde::{Deserialize, Serialize};

use super::*;
use crate::model::Book;

/// One pending local change waiting to be pushed. `payload` is the raw JSON.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct OutboxOp {
    pub seq: i64,
    pub op_id: String,
    pub entity: String,
    pub entity_id: String,
    pub hlc: String,
    pub kind: String,
    pub payload: String,
}

/// An op pulled from the server (or returned as a conflict winner), with the
/// payload already decrypted to plaintext JSON.
#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
pub struct RemoteOp {
    #[serde(default)]
    pub seq: i64,
    pub op_id: String,
    #[serde(default)]
    pub device_id: String,
    pub entity: String,
    pub entity_id: String,
    pub hlc: String,
    pub kind: String,
    #[serde(default)]
    pub payload: String,
}

impl Store {
    pub fn outbox(&self, limit: i64) -> Result<Vec<OutboxOp>> {
        let mut stmt = self.db.prepare("SELECT seq, op_id, entity, entity_id, hlc, kind, payload FROM outbox ORDER BY seq LIMIT ?1")?;
        let rows = stmt.query_map([limit], |r| {
            Ok(OutboxOp {
                seq: r.get(0)?,
                op_id: r.get(1)?,
                entity: r.get(2)?,
                entity_id: r.get(3)?,
                hlc: r.get(4)?,
                kind: r.get(5)?,
                payload: r.get(6)?,
            })
        })?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// The stable local device ULID, created on first use.
    pub fn device_id(&mut self) -> Result<String> {
        let tx = self.db.transaction()?;
        tx.execute(
            "INSERT OR IGNORE INTO sync_state VALUES ('device_id', ?1)",
            [new_id()],
        )?;
        let device = tx.query_row("SELECT v FROM sync_state WHERE k = 'device_id'", [], |r| {
            r.get(0)
        })?;
        tx.commit()?;
        Ok(device)
    }

    /// The highest server seq applied locally (0 before the first pull).
    pub fn cursor(&self) -> Result<i64> {
        let raw: Option<String> = self
            .db
            .query_row("SELECT v FROM sync_state WHERE k = 'last_seq'", [], |r| {
                r.get(0)
            })
            .optional()?;
        match raw {
            None => Ok(0),
            Some(v) => scan_decimal_like_go(&v),
        }
    }

    /// Acknowledges pushed ops, stores the batch-start cursor and applies the
    /// conflict winners the server returned, in one transaction.
    pub fn finish_push(&mut self, max_seq: i64, cursor: i64, conflicts: &[RemoteOp]) -> Result<()> {
        let tx = self.db.transaction()?;
        tx.execute("DELETE FROM outbox WHERE seq <= ?1", [max_seq])?;
        set_cursor(&tx, cursor)?;
        for op in conflicts {
            apply_op_isolated(&tx, op)?;
        }
        tx.commit()?;
        Ok(())
    }

    /// Merges one pulled batch and advances the cursor atomically.
    pub fn apply_remote(&mut self, ops: &[RemoteOp], next_seq: i64) -> Result<()> {
        let tx = self.db.transaction()?;
        for op in ops {
            apply_op_isolated(&tx, op)?;
        }
        set_cursor(&tx, next_seq)?;
        tx.commit()?;
        Ok(())
    }

    /// Logs a remote op that could not even be opened (a corrupt E2EE
    /// envelope) without blocking the batch. Best effort, like Go.
    pub fn record_skip(&mut self, op_id: &str, entity: &str, entity_id: &str, message: &str) {
        let _ = self.db.execute(
            "INSERT INTO sync_skips (op_id, entity, entity_id, error, created_at) VALUES (?1, ?2, ?3, ?4, ?5) ON CONFLICT(op_id) DO NOTHING",
            params![op_id, entity, entity_id, message, now_ms()],
        );
    }
}

/// Runs `apply_op` under a savepoint. A malformed payload rolls back only
/// that op, is recorded in `sync_skips`, and lets the batch and cursor
/// advance so one bad op cannot wedge sync forever.
fn apply_op_isolated(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    tx.execute_batch("SAVEPOINT apply_op")?;
    match apply_op(tx, op) {
        Ok(()) => {
            tx.execute_batch("RELEASE apply_op")?;
        }
        Err(err) => {
            tx.execute_batch("ROLLBACK TO apply_op; RELEASE apply_op")?;
            let _ = tx.execute(
                "INSERT INTO sync_skips (op_id, entity, entity_id, error, created_at) VALUES (?1, ?2, ?3, ?4, ?5) ON CONFLICT(op_id) DO NOTHING",
                params![op.op_id, op.entity, op.entity_id, err.to_string(), now_ms()],
            );
        }
    }
    Ok(())
}

/// Parses the leading decimal integer like Go's `fmt.Sscanf(raw, "%d")`:
/// leading space and a sign are fine, trailing junk is ignored, and no digits
/// is an error.
fn scan_decimal_like_go(raw: &str) -> Result<i64> {
    let s = raw.trim_start();
    let bytes = s.as_bytes();
    let mut end = usize::from(matches!(bytes.first(), Some(b'+') | Some(b'-')));
    let digits = end;
    while matches!(bytes.get(end), Some(b'0'..=b'9')) {
        end += 1;
    }
    if end == digits {
        return Err(Error::Invalid(format!("corrupt cursor: {raw}")));
    }
    s[..end]
        .parse()
        .map_err(|_| Error::Invalid(format!("corrupt cursor: {raw}")))
}

fn set_cursor(tx: &Transaction, seq: i64) -> Result<()> {
    tx.execute("INSERT INTO sync_state VALUES ('last_seq', ?1) ON CONFLICT(k) DO UPDATE SET v = excluded.v", [seq.to_string()])?;
    Ok(())
}

/// Folds a remote HLC into the local clock so later local writes sort after
/// everything already seen.
fn observe(tx: &Transaction, hlc: &str) -> Result<()> {
    let prefix = hlc.split('@').next().unwrap_or("");
    if prefix.len() != 25 {
        return Ok(());
    }
    tx.execute("INSERT INTO sync_state VALUES ('hlc', ?1) ON CONFLICT(k) DO UPDATE SET v = MAX(v, excluded.v)", [prefix])?;
    Ok(())
}

fn apply_op(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    observe(tx, &op.hlc)?;
    let current: Option<String> = tx
        .query_row(
            "SELECT hlc FROM entities WHERE entity = ?1 AND entity_id = ?2",
            params![op.entity, op.entity_id],
            |r| r.get(0),
        )
        .optional()?;
    if current.is_some_and(|c| c >= op.hlc) {
        return Ok(()); // local state is already at least as new
    }
    match op.entity.as_str() {
        "book" => apply_book(tx, op)?,
        "progress" => reading::apply_progress(tx, op)?,
        "annotation" => annotations::apply_annotation(tx, op)?,
        "bookmark" => annotations::apply_bookmark(tx, op)?,
        "conversation" => chat::apply_conversation(tx, op)?,
        "message" => chat::apply_message(tx, op)?,
        "shelf" => shelves::apply_shelf(tx, op)?,
        "shelf_item" => shelves::apply_shelf_item(tx, op)?,
        "tag" => tags::apply_tag(tx, op)?,
        "setting" => settings::apply_setting(tx, op)?,
        _ => {}
    }
    mark_entity(tx, &op.entity, &op.entity_id, &op.hlc)
}

/// A placeholder row so an op that references a book not yet synced still
/// satisfies the foreign key; the real `book` op later fills it in.
pub(crate) fn stub_book(tx: &Transaction, id: &str, hlc: &str) -> Result<()> {
    tx.execute(
        "INSERT INTO books (id, hash, format, path, size, title, author, added_at, hlc) \
         SELECT ?1, 'pending:' || ?1, '', '', 0, '', '', ?2, ?3 WHERE NOT EXISTS (SELECT 1 FROM books WHERE id = ?1)",
        params![id, now_ms(), hlc],
    )?;
    Ok(())
}

fn apply_book(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute(
            "UPDATE books SET deleted = 1, hlc = ?1 WHERE id = ?2",
            params![op.hlc, op.entity_id],
        )?;
        return Ok(());
    }
    let mut book: Book = serde_json::from_str(&op.payload)?;
    if book.id.is_empty() {
        book.id = op.entity_id.clone();
    }
    // The file itself is synced separately; a book arriving from another
    // device has no local path until downloaded.
    tx.execute(
        "INSERT INTO books (id, hash, format, path, size, title, author, cover_path, added_at, hlc) \
         VALUES (?1, ?2, ?3, '', ?4, ?5, ?6, NULL, ?7, ?8) \
         ON CONFLICT(hash) DO UPDATE SET title = excluded.title, author = excluded.author, format = excluded.format, size = excluded.size, hlc = excluded.hlc",
        params![book.id, book.hash, book.format, book.size, book.title, book.author, book.added_at, op.hlc],
    )?;
    Ok(())
}
