//! Bookmarks and annotations (Go `bookmarks.go`, `annotations.go`).

use std::collections::BTreeMap;

use rusqlite::params;

use super::*;
use crate::model::{Annotation, Bookmark, Locator};

fn parse_locator(raw: String) -> rusqlite::Result<Locator> {
    serde_json::from_str(&raw).map_err(|e| {
        rusqlite::Error::FromSqlConversionFailure(0, rusqlite::types::Type::Text, Box::new(e))
    })
}

pub(crate) fn bookmark_row(r: &rusqlite::Row) -> rusqlite::Result<Bookmark> {
    Ok(Bookmark {
        id: r.get(0)?,
        book_id: r.get(1)?,
        locator: parse_locator(r.get(2)?)?,
        label: r.get(3)?,
        created_at: r.get(4)?,
    })
}

pub(crate) fn annotation_row(r: &rusqlite::Row) -> rusqlite::Result<Annotation> {
    Ok(Annotation {
        id: r.get(0)?,
        book_id: r.get(1)?,
        locator: parse_locator(r.get(2)?)?,
        color: r.get(3)?,
        text: r.get(4)?,
        note: r.get(5)?,
        source: r.get(6)?,
        created_at: r.get(7)?,
        updated_at: r.get(8)?,
    })
}

pub(crate) const BOOKMARK_COLUMNS: &str = "id, book_id, locator, label, created_at";
pub(crate) const ANNOTATION_COLUMNS: &str =
    "id, book_id, locator, color, text, note, source, created_at, updated_at";

const UPSERT_ANNOTATION: &str = "INSERT INTO annotations (id, book_id, locator, color, text, note, source, hlc, created_at, updated_at) \
     VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10) \
     ON CONFLICT(id) DO UPDATE SET locator = excluded.locator, color = excluded.color, \
       text = excluded.text, note = excluded.note, source = excluded.source, hlc = excluded.hlc, updated_at = excluded.updated_at, deleted = 0";

impl Store {
    pub fn add_bookmark(&mut self, book_id: &str, loc: &Locator, label: &str) -> Result<Bookmark> {
        let mark = Bookmark {
            id: new_id(),
            book_id: book_id.into(),
            locator: loc.clone(),
            label: label.into(),
            created_at: now_ms(),
        };
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute(
            "INSERT INTO bookmarks (id, book_id, locator, label, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6)",
            params![mark.id, book_id, serde_json::to_string(loc)?, label, hlc, mark.created_at],
        )?;
        record_upsert(&tx, "bookmark", &mark.id, &hlc, &mark)?;
        tx.commit()?;
        Ok(mark)
    }

    /// Updates a bookmark label and replicates the change.
    pub fn rename_bookmark(&mut self, id: &str, label: &str) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        expect_changed(tx.execute(
            "UPDATE bookmarks SET label = ?1, hlc = ?2 WHERE id = ?3 AND deleted = 0",
            params![label, hlc, id],
        )?)?;
        let mark = tx.query_row(
            &format!("SELECT {BOOKMARK_COLUMNS} FROM bookmarks WHERE id = ?1"),
            [id],
            bookmark_row,
        )?;
        record_upsert(&tx, "bookmark", id, &hlc, &mark)?;
        tx.commit()?;
        Ok(())
    }

    pub fn bookmarks(&self, book_id: &str) -> Result<Vec<Bookmark>> {
        let mut stmt = self.db.prepare(&format!(
            "SELECT {BOOKMARK_COLUMNS} FROM bookmarks WHERE book_id = ?1 AND deleted = 0 ORDER BY created_at, id"
        ))?;
        let rows = stmt.query_map([book_id], bookmark_row)?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    pub fn delete_bookmark(&mut self, id: &str) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        expect_changed(tx.execute(
            "UPDATE bookmarks SET deleted = 1, hlc = ?1 WHERE id = ?2 AND deleted = 0",
            params![hlc, id],
        )?)?;
        record_delete(&tx, "bookmark", id, &hlc, &serde_json::json!({ "id": id }))?;
        tx.commit()?;
        Ok(())
    }

    /// `book_id → [bookmarks, annotations]` live counts for the shelf.
    pub fn mark_counts(&self) -> Result<BTreeMap<String, [i64; 2]>> {
        let mut counts: BTreeMap<String, [i64; 2]> = BTreeMap::new();
        for (slot, table) in ["bookmarks", "annotations"].into_iter().enumerate() {
            let mut stmt = self.db.prepare(&format!(
                "SELECT book_id, COUNT(*) FROM {table} WHERE deleted = 0 GROUP BY book_id"
            ))?;
            let rows = stmt.query_map([], |r| Ok((r.get::<_, String>(0)?, r.get::<_, i64>(1)?)))?;
            for row in rows {
                let (book_id, n) = row?;
                counts.entry(book_id).or_default()[slot] = n;
            }
        }
        Ok(counts)
    }

    /// Inserts or updates a highlight/note, recording the entity revision and
    /// outbox op in the same transaction. An empty id gets a fresh ULID.
    pub fn upsert_annotation(&mut self, mut ann: Annotation) -> Result<Annotation> {
        let now = now_ms();
        if ann.id.is_empty() {
            ann.id = new_id();
        }
        if ann.created_at <= 0 {
            ann.created_at = now;
        }
        ann.updated_at = now;
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute(
            UPSERT_ANNOTATION,
            params![
                ann.id,
                ann.book_id,
                serde_json::to_string(&ann.locator)?,
                ann.color,
                ann.text,
                ann.note,
                ann.source,
                hlc,
                ann.created_at,
                ann.updated_at
            ],
        )?;
        record_upsert(&tx, "annotation", &ann.id, &hlc, &ann)?;
        tx.commit()?;
        Ok(ann)
    }

    pub fn annotations(&self, book_id: &str) -> Result<Vec<Annotation>> {
        let mut stmt = self.db.prepare(&format!(
            "SELECT {ANNOTATION_COLUMNS} FROM annotations WHERE book_id = ?1 AND deleted = 0 ORDER BY created_at, id"
        ))?;
        let rows = stmt.query_map([book_id], annotation_row)?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    pub fn delete_annotation(&mut self, id: &str) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        expect_changed(tx.execute(
            "UPDATE annotations SET deleted = 1, hlc = ?1, updated_at = ?2 WHERE id = ?3 AND deleted = 0",
            params![hlc, now_ms(), id],
        )?)?;
        record_delete(
            &tx,
            "annotation",
            id,
            &hlc,
            &serde_json::json!({ "id": id }),
        )?;
        tx.commit()?;
        Ok(())
    }
}

/// Merges a remote annotation op (called from `remote.rs`).
pub(crate) fn apply_annotation(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute(
            "UPDATE annotations SET deleted = 1, hlc = ?1 WHERE id = ?2",
            params![op.hlc, op.entity_id],
        )?;
        return Ok(());
    }
    let mut ann: Annotation = serde_json::from_str(&op.payload)?;
    if ann.id.is_empty() {
        ann.id = op.entity_id.clone();
    }
    remote::stub_book(tx, &ann.book_id, &op.hlc)?;
    let now = now_ms();
    let created = if ann.created_at <= 0 {
        now
    } else {
        ann.created_at
    };
    let updated = if ann.updated_at <= 0 {
        now
    } else {
        ann.updated_at
    };
    tx.execute(
        UPSERT_ANNOTATION,
        params![
            ann.id,
            ann.book_id,
            serde_json::to_string(&ann.locator)?,
            ann.color,
            ann.text,
            ann.note,
            ann.source,
            op.hlc,
            created,
            updated
        ],
    )?;
    Ok(())
}

/// Merges a remote bookmark op.
pub(crate) fn apply_bookmark(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute(
            "UPDATE bookmarks SET deleted = 1, hlc = ?1 WHERE id = ?2",
            params![op.hlc, op.entity_id],
        )?;
        return Ok(());
    }
    let mut mark: Bookmark = serde_json::from_str(&op.payload)?;
    if mark.id.is_empty() {
        mark.id = op.entity_id.clone();
    }
    remote::stub_book(tx, &mark.book_id, &op.hlc)?;
    let created = if mark.created_at <= 0 {
        now_ms()
    } else {
        mark.created_at
    };
    tx.execute(
        "INSERT INTO bookmarks (id, book_id, locator, label, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6) \
         ON CONFLICT(id) DO UPDATE SET locator = excluded.locator, label = excluded.label, hlc = excluded.hlc, deleted = 0",
        params![mark.id, mark.book_id, serde_json::to_string(&mark.locator)?, mark.label, op.hlc, created],
    )?;
    Ok(())
}
