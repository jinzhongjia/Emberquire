//! The local SQLite store (Go `internal/store`). Every business write, its
//! HLC revision, the `entities` mirror and the outbox op commit in one
//! transaction, exactly as the Go store does.

use std::path::Path;

use rusqlite::{Connection, OptionalExtension, Transaction, params};
use serde::Serialize;

use crate::model::Book;

mod annotations;
mod books;
mod chat;
mod reading;
mod remote;
mod search;
mod settings;
mod shelf_view;
mod shelves;
mod snapshot;
mod tags;
#[cfg(test)]
mod tests;

pub use remote::{OutboxOp, RemoteOp};
pub use shelf_view::ShelfData;

const MIGRATIONS: [&str; 12] = [
    include_str!("../../migrations/0001_init.sql"),
    include_str!("../../migrations/0002_bookmarks.sql"),
    include_str!("../../migrations/0003_sync.sql"),
    include_str!("../../migrations/0004_annotations.sql"),
    include_str!("../../migrations/0005_shelves.sql"),
    include_str!("../../migrations/0006_conversations.sql"),
    include_str!("../../migrations/0007_tags.sql"),
    include_str!("../../migrations/0008_embeddings.sql"),
    include_str!("../../migrations/0009_reading_time.sql"),
    include_str!("../../migrations/0010_message_citations.sql"),
    include_str!("../../migrations/0011_annotation_source.sql"),
    include_str!("../../migrations/0012_sync_skips.sql"),
];

#[derive(Debug, thiserror::Error)]
pub enum Error {
    #[error("sqlite: {0}")]
    Sqlite(#[from] rusqlite::Error),
    #[error("json: {0}")]
    Json(#[from] serde_json::Error),
    #[error("unsupported database version: {0}")]
    UnsupportedVersion(usize),
    /// Go's `sql.ErrNoRows`: the row does not exist (or is soft-deleted).
    #[error("not found")]
    NotFound,
    #[error("{0}")]
    Invalid(String),
}

pub type Result<T> = std::result::Result<T, Error>;

pub struct Store {
    db: Connection,
}

impl Store {
    pub fn open(path: impl AsRef<Path>) -> Result<Self> {
        let db = Connection::open(path.as_ref())?;
        db.execute_batch(
            "PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000; PRAGMA journal_mode = WAL;",
        )?;
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let _ = std::fs::set_permissions(path.as_ref(), std::fs::Permissions::from_mode(0o600));
        }
        Self::init(db)
    }

    pub fn open_in_memory() -> Result<Self> {
        let db = Connection::open_in_memory()?;
        db.execute_batch("PRAGMA foreign_keys = ON;")?;
        Self::init(db)
    }

    fn init(mut db: Connection) -> Result<Self> {
        let tx = db.transaction()?;
        let version: usize = tx.query_row("PRAGMA user_version", [], |r| r.get(0))?;
        if version > MIGRATIONS.len() {
            return Err(Error::UnsupportedVersion(version));
        }
        for sql in &MIGRATIONS[version..] {
            tx.execute_batch(sql)?;
        }
        if version != MIGRATIONS.len() {
            tx.execute_batch(&format!("PRAGMA user_version = {}", MIGRATIONS.len()))?;
        }
        tx.commit()?;
        Ok(Store { db })
    }
}

/// `UPDATE … WHERE …` that must hit a row (Go checks `RowsAffected`).
pub(crate) fn expect_changed(n: usize) -> Result<()> {
    if n == 0 { Err(Error::NotFound) } else { Ok(()) }
}

pub(crate) const BOOK_COLUMNS: &str =
    "id, hash, format, path, size, title, author, COALESCE(cover_path, ''), added_at";

pub(crate) fn book_row(r: &rusqlite::Row) -> rusqlite::Result<Book> {
    book_row_at(r, 0)
}

/// A book starting at column `o` (joins put other columns first).
pub(crate) fn book_row_at(r: &rusqlite::Row, o: usize) -> rusqlite::Result<Book> {
    Ok(Book {
        id: r.get(o)?,
        hash: r.get(o + 1)?,
        format: r.get(o + 2)?,
        path: r.get(o + 3)?,
        size: r.get(o + 4)?,
        title: r.get(o + 5)?,
        author: r.get(o + 6)?,
        cover: r.get(o + 7)?,
        added_at: r.get(o + 8)?,
    })
}

/// Hybrid logical clock, stored in `sync_state`; returns `"<hlc>@<device>"`
/// (same format as the Go store, `%016x-%08x`).
pub(crate) fn revision(tx: &Transaction) -> Result<String> {
    tx.execute(
        "INSERT OR IGNORE INTO sync_state VALUES ('device_id', ?1)",
        [new_id()],
    )?;
    let device: String =
        tx.query_row("SELECT v FROM sync_state WHERE k = 'device_id'", [], |r| {
            r.get(0)
        })?;
    let previous: Option<String> = tx
        .query_row("SELECT v FROM sync_state WHERE k = 'hlc'", [], |r| r.get(0))
        .optional()?;
    let (mut physical, mut logical) = (0i64, 0u32);
    if let Some(p) = previous {
        let parsed = p.split_once('-').and_then(|(a, b)| {
            Some((
                i64::from_str_radix(a, 16).ok()?,
                u32::from_str_radix(b, 16).ok()?,
            ))
        });
        match parsed {
            Some((a, b)) => (physical, logical) = (a, b),
            None => return Err(Error::Invalid(format!("corrupt hlc state: {p}"))),
        }
    }
    let now = now_ms();
    if now > physical {
        (physical, logical) = (now, 0);
    } else if logical == u32::MAX {
        physical += 1;
        logical = 0;
    } else {
        logical += 1;
    }
    let hlc = format!("{physical:016x}-{logical:08x}");
    tx.execute(
        "INSERT INTO sync_state VALUES ('hlc', ?1) ON CONFLICT(k) DO UPDATE SET v = excluded.v",
        [&hlc],
    )?;
    Ok(format!("{hlc}@{device}"))
}

pub(crate) fn mark_entity(tx: &Transaction, entity: &str, id: &str, hlc: &str) -> Result<()> {
    tx.execute(
        "INSERT INTO entities VALUES (?1, ?2, ?3) ON CONFLICT(entity, entity_id) DO UPDATE SET hlc = excluded.hlc",
        params![entity, id, hlc],
    )?;
    Ok(())
}

pub(crate) fn enqueue_raw(
    tx: &Transaction,
    entity: &str,
    id: &str,
    hlc: &str,
    kind: &str,
    payload: &str,
) -> Result<()> {
    tx.execute(
        "INSERT INTO outbox (op_id, entity, entity_id, hlc, kind, payload, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)",
        params![new_id(), entity, id, hlc, kind, payload, now_ms()],
    )?;
    Ok(())
}

pub(crate) fn enqueue(
    tx: &Transaction,
    entity: &str,
    id: &str,
    hlc: &str,
    kind: &str,
    payload: &impl Serialize,
) -> Result<()> {
    enqueue_raw(tx, entity, id, hlc, kind, &serde_json::to_string(payload)?)
}

/// `mark_entity` + `enqueue` of an upsert, the tail of nearly every write.
pub(crate) fn record_upsert(
    tx: &Transaction,
    entity: &str,
    id: &str,
    hlc: &str,
    payload: &impl Serialize,
) -> Result<()> {
    mark_entity(tx, entity, id, hlc)?;
    enqueue(tx, entity, id, hlc, "upsert", payload)
}

/// `mark_entity` + `enqueue` of a delete op carrying `payload`.
pub(crate) fn record_delete(
    tx: &Transaction,
    entity: &str,
    id: &str,
    hlc: &str,
    payload: &impl Serialize,
) -> Result<()> {
    mark_entity(tx, entity, id, hlc)?;
    enqueue(tx, entity, id, hlc, "delete", payload)
}

pub(crate) fn now_ms() -> i64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_millis() as i64)
        .unwrap_or(0)
}

/// A ULID that sorts after every earlier one from this process, even within the
/// same millisecond (Go `ulid.Make()` is monotonic too; `ORDER BY created_at, id`
/// relies on it to keep rows created back to back in creation order).
pub(crate) fn new_id() -> String {
    use std::sync::{Mutex, OnceLock};
    static GEN: OnceLock<Mutex<ulid::Generator>> = OnceLock::new();
    let mut generator = GEN
        .get_or_init(|| Mutex::new(ulid::Generator::new()))
        .lock()
        .unwrap_or_else(|e| e.into_inner());
    generator
        .generate()
        .unwrap_or_else(|_| ulid::Ulid::new())
        .to_string()
}
