//! `enqueue_snapshot` (Go `snapshot.go`): replaces the outbox with a fresh
//! upsert for every live synced entity. Used when end-to-end encryption is
//! switched on, so the server can drop historical plaintext ops and take an
//! encrypted snapshot instead.

use super::annotations::{ANNOTATION_COLUMNS, BOOKMARK_COLUMNS, annotation_row, bookmark_row};
use super::shelves::shelf_item_id;
use super::*;
use crate::model::{Conversation, Locator, Message, Shelf};

impl Store {
    pub fn enqueue_snapshot(&mut self) -> Result<()> {
        let tx = self.db.transaction()?;
        // Capture synced setting keys before clearing the entity mirror.
        let setting_keys: Vec<String> = query_all(
            &tx,
            "SELECT entity_id FROM entities WHERE entity = 'setting'",
            |r| r.get(0),
        )?;
        tx.execute("DELETE FROM outbox", [])?;
        tx.execute("DELETE FROM entities", [])?;

        let emit = |entity: &str, id: &str, payload: &dyn erased::Payload| -> Result<()> {
            let hlc = revision(&tx)?;
            mark_entity(&tx, entity, id, &hlc)?;
            enqueue_raw(&tx, entity, id, &hlc, "upsert", &payload.json()?)
        };

        for book in query_all(
            &tx,
            &format!(
                "SELECT {BOOK_COLUMNS} FROM books WHERE deleted = 0 AND hash NOT LIKE 'pending:%' ORDER BY added_at, id"
            ),
            book_row,
        )? {
            emit("book", &book.id, &book)?;
        }
        for (book_id, raw) in query_all(
            &tx,
            "SELECT rs.book_id, rs.locator FROM reading_state rs JOIN books b ON b.id = rs.book_id AND b.deleted = 0 ORDER BY rs.book_id",
            |r| Ok((r.get::<_, String>(0)?, r.get::<_, String>(1)?)),
        )? {
            let locator: Locator = serde_json::from_str(&raw)?;
            emit(
                "progress",
                &book_id,
                &serde_json::json!({ "bookId": book_id, "locator": locator }),
            )?;
        }
        for ann in query_all(
            &tx,
            &format!(
                "SELECT {} FROM annotations a JOIN books b ON b.id = a.book_id AND b.deleted = 0 WHERE a.deleted = 0 ORDER BY a.created_at, a.id",
                prefixed(ANNOTATION_COLUMNS, "a")
            ),
            annotation_row,
        )? {
            emit("annotation", &ann.id, &ann)?;
        }
        for mark in query_all(
            &tx,
            &format!(
                "SELECT {} FROM bookmarks m JOIN books b ON b.id = m.book_id AND b.deleted = 0 WHERE m.deleted = 0 ORDER BY m.created_at, m.id",
                prefixed(BOOKMARK_COLUMNS, "m")
            ),
            bookmark_row,
        )? {
            emit("bookmark", &mark.id, &mark)?;
        }
        for conv in query_all(
            &tx,
            "SELECT id, COALESCE(book_id, ''), title, created_at FROM conversations WHERE deleted = 0 ORDER BY created_at, id",
            |r| {
                Ok(Conversation {
                    id: r.get(0)?,
                    book_id: r.get(1)?,
                    title: r.get(2)?,
                    created_at: r.get(3)?,
                })
            },
        )? {
            emit("conversation", &conv.id, &conv)?;
        }
        for msg in query_all(
            &tx,
            "SELECT id, conversation_id, role, content, citations, created_at FROM messages WHERE deleted = 0 ORDER BY created_at, id",
            |r| {
                let raw: String = r.get(4)?;
                Ok(Message {
                    id: r.get(0)?,
                    conversation_id: r.get(1)?,
                    role: r.get(2)?,
                    content: r.get(3)?,
                    citations: serde_json::from_str(&raw).unwrap_or_default(),
                    created_at: r.get(5)?,
                })
            },
        )? {
            emit("message", &msg.id, &msg)?;
        }
        for shelf in query_all(
            &tx,
            "SELECT id, name, position, created_at FROM shelves WHERE deleted = 0 ORDER BY position, created_at, id",
            |r| {
                Ok(Shelf {
                    id: r.get(0)?,
                    name: r.get(1)?,
                    position: r.get(2)?,
                    created_at: r.get(3)?,
                })
            },
        )? {
            emit("shelf", &shelf.id, &shelf)?;
        }
        for (shelf_id, book_id) in query_all(
            &tx,
            "SELECT si.shelf_id, si.book_id FROM shelf_items si \
             JOIN shelves s ON s.id = si.shelf_id AND s.deleted = 0 \
             JOIN books b ON b.id = si.book_id AND b.deleted = 0 \
             WHERE si.deleted = 0 ORDER BY si.added_at, si.shelf_id, si.book_id",
            |r| Ok((r.get::<_, String>(0)?, r.get::<_, String>(1)?)),
        )? {
            emit(
                "shelf_item",
                &shelf_item_id(&shelf_id, &book_id),
                &serde_json::json!({ "shelfId": shelf_id, "bookId": book_id }),
            )?;
        }
        for (id, book_id, name) in query_all(
            &tx,
            "SELECT t.id, t.book_id, t.name FROM tags t JOIN books b ON b.id = t.book_id AND b.deleted = 0 WHERE t.deleted = 0 ORDER BY t.id",
            |r| {
                Ok((
                    r.get::<_, String>(0)?,
                    r.get::<_, String>(1)?,
                    r.get::<_, String>(2)?,
                ))
            },
        )? {
            emit(
                "tag",
                &id,
                &serde_json::json!({ "bookId": book_id, "name": name }),
            )?;
        }
        for key in setting_keys {
            let value: Option<String> = rusqlite::OptionalExtension::optional(tx.query_row(
                "SELECT v FROM sync_state WHERE k = ?1",
                [&key],
                |r| r.get(0),
            ))?;
            if let Some(value) = value {
                emit(
                    "setting",
                    &key,
                    &serde_json::json!({ "key": key, "value": value }),
                )?;
            }
        }
        tx.commit()?;
        Ok(())
    }
}

/// `"id, book_id"` → `"a.id, a.book_id"`.
fn prefixed(columns: &str, alias: &str) -> String {
    columns
        .split(", ")
        .map(|c| format!("{alias}.{c}"))
        .collect::<Vec<_>>()
        .join(", ")
}

fn query_all<T>(
    tx: &Transaction,
    sql: &str,
    map: impl FnMut(&rusqlite::Row) -> rusqlite::Result<T>,
) -> Result<Vec<T>> {
    let mut stmt = tx.prepare(sql)?;
    let rows = stmt.query_map([], map)?;
    Ok(rows.collect::<std::result::Result<_, _>>()?)
}

mod erased {
    /// Lets `emit` take any serialisable payload by reference.
    pub trait Payload {
        fn json(&self) -> serde_json::Result<String>;
    }
    impl<T: serde::Serialize> Payload for T {
        fn json(&self) -> serde_json::Result<String> {
            serde_json::to_string(self)
        }
    }
}
