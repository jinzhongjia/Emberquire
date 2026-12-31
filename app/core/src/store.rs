use std::path::Path;

use rusqlite::{Connection, OptionalExtension, Transaction, params};

use crate::model::Book;

const MIGRATIONS: [&str; 12] = [
    include_str!("../migrations/0001_init.sql"),
    include_str!("../migrations/0002_bookmarks.sql"),
    include_str!("../migrations/0003_sync.sql"),
    include_str!("../migrations/0004_annotations.sql"),
    include_str!("../migrations/0005_shelves.sql"),
    include_str!("../migrations/0006_conversations.sql"),
    include_str!("../migrations/0007_tags.sql"),
    include_str!("../migrations/0008_embeddings.sql"),
    include_str!("../migrations/0009_reading_time.sql"),
    include_str!("../migrations/0010_message_citations.sql"),
    include_str!("../migrations/0011_annotation_source.sql"),
    include_str!("../migrations/0012_sync_skips.sql"),
];

#[derive(Debug, thiserror::Error)]
pub enum Error {
    #[error("sqlite: {0}")]
    Sqlite(#[from] rusqlite::Error),
    #[error("json: {0}")]
    Json(#[from] serde_json::Error),
    #[error("unsupported database version: {0}")]
    UnsupportedVersion(usize),
    #[error("invalid input: {0}")]
    Invalid(String),
    #[error("not found")]
    NotFound,
}

pub type Result<T> = std::result::Result<T, Error>;

pub struct Store {
    pub(crate) db: Connection,
}

impl Store {
    pub fn open(path: impl AsRef<Path>) -> Result<Self> {
        let db = Connection::open(path)?;
        db.execute_batch("PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000; PRAGMA journal_mode = WAL;")?;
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

    /// Adds a book; `false` when one with the same hash already exists.
    pub fn add_book(&mut self, book: &Book, chunks: &[(String, String, String)]) -> Result<bool> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        let cover = (!book.cover.is_empty()).then_some(book.cover.as_str());
        let n = tx.execute(
            "INSERT INTO books (id, hash, format, path, size, title, author, cover_path, added_at, hlc) \
             VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10) ON CONFLICT(hash) DO NOTHING",
            params![book.id, book.hash, book.format, book.path, book.size, book.title, book.author, cover, book.added_at, hlc],
        )?;
        if n == 0 {
            return Ok(false);
        }
        // chunks: (chunk_id, title_path, text)
        for (id, path, text) in chunks {
            tx.execute(
                "INSERT INTO book_fts (book_id, chunk_id, title_path, text) VALUES (?1, ?2, ?3, ?4)",
                params![book.id, id, path, text],
            )?;
        }
        enqueue(&tx, "book", &book.id, &hlc, "upsert", &serde_json::to_string(&crate::model::BookWire::from(book))?)?;
        tx.commit()?;
        Ok(true)
    }

    /// Live books, newest first.
    pub fn books(&self) -> Result<Vec<Book>> {
        let mut stmt = self.db.prepare(
            "SELECT id, hash, format, path, size, title, author, COALESCE(cover_path, ''), added_at \
             FROM books WHERE deleted = 0 ORDER BY added_at DESC, id DESC",
        )?;
        let rows = stmt.query_map([], book_row)?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    pub fn book(&self, id: &str) -> Result<Book> {
        self.db
            .query_row(
                "SELECT id, hash, format, path, size, title, author, COALESCE(cover_path, ''), added_at \
                 FROM books WHERE id = ?1 AND deleted = 0",
                [id],
                book_row,
            )
            .optional()?
            .ok_or(Error::NotFound)
    }

    /// Soft-deletes a book, drops its text index and queues a delete op.
    pub fn delete_book(&mut self, id: &str) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        let n = tx.execute("UPDATE books SET deleted = 1, hlc = ?1 WHERE id = ?2 AND deleted = 0", params![hlc, id])?;
        if n == 0 {
            return Err(Error::NotFound);
        }
        tx.execute("DELETE FROM book_fts WHERE book_id = ?1", [id])?;
        mark_entity(&tx, "book", id, &hlc)?;
        enqueue(&tx, "book", id, &hlc, "delete", &serde_json::json!({ "id": id }).to_string())?;
        tx.commit()?;
        Ok(())
    }
}

fn book_row(r: &rusqlite::Row) -> rusqlite::Result<Book> {
    Ok(Book {
        id: r.get(0)?,
        hash: r.get(1)?,
        format: r.get(2)?,
        path: r.get(3)?,
        size: r.get(4)?,
        title: r.get(5)?,
        author: r.get(6)?,
        cover: r.get(7)?,
        added_at: r.get(8)?,
    })
}

/// Hybrid logical clock, stored in `sync_state`; returns `"<hlc>@<device>"`
/// (same format as the Go store, `%016x-%08x`).
pub(crate) fn revision(tx: &Transaction) -> Result<String> {
    tx.execute("INSERT OR IGNORE INTO sync_state VALUES ('device_id', ?1)", [ulid::Ulid::new().to_string()])?;
    let device: String = tx.query_row("SELECT v FROM sync_state WHERE k = 'device_id'", [], |r| r.get(0))?;
    let previous: Option<String> = tx.query_row("SELECT v FROM sync_state WHERE k = 'hlc'", [], |r| r.get(0)).optional()?;
    let (mut physical, mut logical) = (0i64, 0u32);
    if let Some(p) = previous {
        if let Some((a, b)) = p.split_once('-') {
            physical = i64::from_str_radix(a, 16).unwrap_or(0);
            logical = u32::from_str_radix(b, 16).unwrap_or(0);
        }
    }
    let now = now_ms();
    if now > physical {
        (physical, logical) = (now, 0);
    } else if logical == u32::MAX {
        physical = physical.saturating_add(1);
        logical = 0;
    } else {
        logical += 1;
    }
    let hlc = format!("{physical:016x}-{logical:08x}");
    tx.execute("INSERT INTO sync_state VALUES ('hlc', ?1) ON CONFLICT(k) DO UPDATE SET v = excluded.v", [&hlc])?;
    Ok(format!("{hlc}@{device}"))
}

pub(crate) fn mark_entity(tx: &Transaction, entity: &str, id: &str, hlc: &str) -> Result<()> {
    tx.execute(
        "INSERT INTO entities VALUES (?1, ?2, ?3) ON CONFLICT(entity, entity_id) DO UPDATE SET hlc = excluded.hlc",
        params![entity, id, hlc],
    )?;
    Ok(())
}

pub(crate) fn enqueue(tx: &Transaction, entity: &str, id: &str, hlc: &str, kind: &str, payload: &str) -> Result<()> {
    tx.execute(
        "INSERT INTO outbox (op_id, entity, entity_id, hlc, kind, payload, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)",
        params![ulid::Ulid::new().to_string(), entity, id, hlc, kind, payload, now_ms()],
    )?;
    Ok(())
}

pub(crate) fn now_ms() -> i64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_millis() as i64)
        .unwrap_or(0)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn book(n: i64, hash: &str) -> Book {
        Book { id: format!("b{n}"), hash: hash.into(), format: "epub".into(), path: "/x.epub".into(), size: 10, title: format!("T{n}"), author: "A".into(), cover: String::new(), added_at: n }
    }

    #[test]
    fn add_list_dedupe_delete() {
        let mut s = Store::open_in_memory().unwrap();
        assert!(s.add_book(&book(1, "h1"), &[("0".into(), "Ch1".into(), "hello".into())]).unwrap());
        assert!(s.add_book(&book(2, "h2"), &[]).unwrap());
        assert!(!s.add_book(&book(3, "h1"), &[]).unwrap(), "same hash is a duplicate");
        let ids: Vec<_> = s.books().unwrap().into_iter().map(|b| b.id).collect();
        assert_eq!(ids, ["b2", "b1"], "newest first");
        s.delete_book("b1").unwrap();
        assert_eq!(s.books().unwrap().len(), 1);
        assert!(matches!(s.book("b1"), Err(Error::NotFound)));
        assert!(matches!(s.delete_book("b1"), Err(Error::NotFound)));
    }

    #[test]
    fn hlc_is_monotonic_and_outbox_filled() {
        let mut s = Store::open_in_memory().unwrap();
        s.add_book(&book(1, "h1"), &[]).unwrap();
        s.add_book(&book(2, "h2"), &[]).unwrap();
        let hlcs: Vec<String> = s.db.prepare("SELECT hlc FROM outbox ORDER BY seq").unwrap()
            .query_map([], |r| r.get(0)).unwrap().map(|r| r.unwrap()).collect();
        assert_eq!(hlcs.len(), 2);
        assert!(hlcs[0] < hlcs[1]);
        assert!(hlcs[0].contains('@'));
    }
}
