//! Shelves and their memberships (Go `shelves.go`).

use std::collections::BTreeSet;

use rusqlite::{OptionalExtension, params};

use super::*;
use crate::model::Shelf;

/// The stable entity ID of a shelf membership.
pub(crate) fn shelf_item_id(shelf_id: &str, book_id: &str) -> String {
    format!("{shelf_id}:{book_id}")
}

fn shelf_payload(shelf_id: &str, book_id: &str) -> serde_json::Value {
    serde_json::json!({ "shelfId": shelf_id, "bookId": book_id })
}

fn shelf_row(r: &rusqlite::Row) -> rusqlite::Result<Shelf> {
    Ok(Shelf {
        id: r.get(0)?,
        name: r.get(1)?,
        position: r.get(2)?,
        created_at: r.get(3)?,
    })
}

impl Store {
    pub fn create_shelf(&mut self, name: &str) -> Result<Shelf> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        let position: i64 = tx
            .query_row(
                "SELECT COALESCE(MAX(position) + 1, 0) FROM shelves WHERE deleted = 0",
                [],
                |r| r.get(0),
            )
            .unwrap_or(0);
        let shelf = Shelf {
            id: new_id(),
            name: name.into(),
            position,
            created_at: now_ms(),
        };
        tx.execute(
            "INSERT INTO shelves (id, name, position, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5)",
            params![shelf.id, name, shelf.position, hlc, shelf.created_at],
        )?;
        record_upsert(&tx, "shelf", &shelf.id, &hlc, &shelf)?;
        tx.commit()?;
        Ok(shelf)
    }

    pub fn shelves(&self) -> Result<Vec<Shelf>> {
        let mut stmt = self.db.prepare("SELECT id, name, position, created_at FROM shelves WHERE deleted = 0 ORDER BY position, created_at, id")?;
        let rows = stmt.query_map([], shelf_row)?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// Deletes a shelf and, so the removal propagates, each of its memberships.
    pub fn delete_shelf(&mut self, id: &str) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        expect_changed(tx.execute(
            "UPDATE shelves SET deleted = 1, hlc = ?1 WHERE id = ?2 AND deleted = 0",
            params![hlc, id],
        )?)?;
        record_delete(&tx, "shelf", id, &hlc, &serde_json::json!({ "id": id }))?;
        let members: Vec<String> = {
            let mut stmt =
                tx.prepare("SELECT book_id FROM shelf_items WHERE shelf_id = ?1 AND deleted = 0")?;
            let rows = stmt.query_map([id], |r| r.get(0))?;
            rows.collect::<std::result::Result<_, _>>()?
        };
        for book_id in members {
            let item_hlc = revision(&tx)?;
            tx.execute(
                "UPDATE shelf_items SET deleted = 1, hlc = ?1 WHERE shelf_id = ?2 AND book_id = ?3",
                params![item_hlc, id, book_id],
            )?;
            record_delete(
                &tx,
                "shelf_item",
                &shelf_item_id(id, &book_id),
                &item_hlc,
                &shelf_payload(id, &book_id),
            )?;
        }
        tx.commit()?;
        Ok(())
    }

    /// Marks a book as a member of a shelf (idempotent).
    pub fn add_to_shelf(&mut self, shelf_id: &str, book_id: &str) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute(
            "INSERT INTO shelf_items (shelf_id, book_id, hlc, added_at) VALUES (?1, ?2, ?3, ?4) \
             ON CONFLICT(shelf_id, book_id) DO UPDATE SET deleted = 0, hlc = excluded.hlc",
            params![shelf_id, book_id, hlc, now_ms()],
        )?;
        record_upsert(
            &tx,
            "shelf_item",
            &shelf_item_id(shelf_id, book_id),
            &hlc,
            &shelf_payload(shelf_id, book_id),
        )?;
        tx.commit()?;
        Ok(())
    }

    pub fn remove_from_shelf(&mut self, shelf_id: &str, book_id: &str) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute(
            "UPDATE shelf_items SET deleted = 1, hlc = ?1 WHERE shelf_id = ?2 AND book_id = ?3",
            params![hlc, shelf_id, book_id],
        )?;
        record_delete(
            &tx,
            "shelf_item",
            &shelf_item_id(shelf_id, book_id),
            &hlc,
            &shelf_payload(shelf_id, book_id),
        )?;
        tx.commit()?;
        Ok(())
    }

    /// The first shelf a book belongs to (the one-group-per-book UI), or `""`.
    pub fn shelf_of(&self, book_id: &str) -> Result<String> {
        Ok(self
            .db
            .query_row("SELECT shelf_id FROM shelf_items WHERE book_id = ?1 AND deleted = 0 ORDER BY added_at LIMIT 1", [book_id], |r| r.get(0))
            .optional()?
            .unwrap_or_default())
    }

    /// Book IDs currently in a shelf.
    pub fn books_in_shelf(&self, shelf_id: &str) -> Result<BTreeSet<String>> {
        let mut stmt = self
            .db
            .prepare("SELECT book_id FROM shelf_items WHERE shelf_id = ?1 AND deleted = 0")?;
        let rows = stmt.query_map([shelf_id], |r| r.get(0))?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// Updates a shelf's name and replicates the change.
    pub fn rename_shelf(&mut self, id: &str, name: &str) -> Result<()> {
        let name = name.trim();
        if name.is_empty() {
            return Err(Error::Invalid("分组名不能为空".into()));
        }
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        expect_changed(tx.execute(
            "UPDATE shelves SET name = ?1, hlc = ?2 WHERE id = ?3 AND deleted = 0",
            params![name, hlc, id],
        )?)?;
        let shelf = tx.query_row(
            "SELECT id, name, position, created_at FROM shelves WHERE id = ?1",
            [id],
            shelf_row,
        )?;
        record_upsert(&tx, "shelf", id, &hlc, &shelf)?;
        tx.commit()?;
        Ok(())
    }

    /// Swaps a shelf with its neighbour (`dir` -1 up, +1 down) and replicates
    /// both position updates. At either end it is a no-op.
    pub fn reorder_shelf(&mut self, id: &str, dir: i64) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        let mut list: Vec<(String, i64, i64)> = {
            let mut stmt = tx.prepare("SELECT id, position, created_at FROM shelves WHERE deleted = 0 ORDER BY position, created_at, id")?;
            let rows = stmt.query_map([], |r| Ok((r.get(0)?, r.get(1)?, r.get(2)?)))?;
            rows.collect::<std::result::Result<_, _>>()?
        };
        let at = list.iter().position(|r| r.0 == id).ok_or(Error::NotFound)?;
        let other = at as i64 + dir;
        if other < 0 || other >= list.len() as i64 {
            return Ok(());
        }
        let other = other as usize;
        // Positions may be uninitialised or drifted; normalise to row order
        // first so the swap is meaningful and stable across devices.
        for (i, row) in list.iter_mut().enumerate() {
            row.1 = i as i64;
        }
        let (a, b) = (list[at].1, list[other].1);
        list[at].1 = b;
        list[other].1 = a;
        for idx in [at, other] {
            let (rid, pos, created) = list[idx].clone();
            tx.execute(
                "UPDATE shelves SET position = ?1, hlc = ?2 WHERE id = ?3",
                params![pos, hlc, rid],
            )?;
            let name: String =
                tx.query_row("SELECT name FROM shelves WHERE id = ?1", [&rid], |r| {
                    r.get(0)
                })?;
            record_upsert(
                &tx,
                "shelf",
                &rid,
                &hlc,
                &Shelf {
                    id: rid.clone(),
                    name,
                    position: pos,
                    created_at: created,
                },
            )?;
        }
        tx.commit()?;
        Ok(())
    }
}

/// Merges a remote shelf op.
pub(crate) fn apply_shelf(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute(
            "UPDATE shelves SET deleted = 1, hlc = ?1 WHERE id = ?2",
            params![op.hlc, op.entity_id],
        )?;
        return Ok(());
    }
    let mut shelf: Shelf = serde_json::from_str(&op.payload)?;
    if shelf.id.is_empty() {
        shelf.id = op.entity_id.clone();
    }
    let created = if shelf.created_at <= 0 {
        now_ms()
    } else {
        shelf.created_at
    };
    tx.execute(
        "INSERT INTO shelves (id, name, position, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5) \
         ON CONFLICT(id) DO UPDATE SET name = excluded.name, position = excluded.position, hlc = excluded.hlc, deleted = 0",
        params![shelf.id, shelf.name, shelf.position, op.hlc, created],
    )?;
    Ok(())
}

/// Merges a remote shelf-membership op.
pub(crate) fn apply_shelf_item(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    #[derive(serde::Deserialize, Default)]
    struct Item {
        #[serde(rename = "shelfId", default)]
        shelf_id: String,
        #[serde(rename = "bookId", default)]
        book_id: String,
    }
    let (mut shelf_id, mut book_id) = match op.entity_id.split_once(':') {
        Some((a, b)) => (a.to_string(), b.to_string()),
        None => (op.entity_id.clone(), String::new()),
    };
    if op.kind != "delete" {
        let item: Item = serde_json::from_str(&op.payload)?;
        if !item.shelf_id.is_empty() {
            shelf_id = item.shelf_id;
        }
        if !item.book_id.is_empty() {
            book_id = item.book_id;
        }
    }
    if shelf_id.is_empty() || book_id.is_empty() {
        return Ok(());
    }
    if op.kind == "delete" {
        tx.execute(
            "UPDATE shelf_items SET deleted = 1, hlc = ?1 WHERE shelf_id = ?2 AND book_id = ?3",
            params![op.hlc, shelf_id, book_id],
        )?;
        return Ok(());
    }
    remote::stub_book(tx, &book_id, &op.hlc)?;
    // Stub the shelf itself so an item landing before its shelf still
    // resolves to a nameable row later.
    tx.execute(
        "INSERT INTO shelves (id, name, hlc, created_at) SELECT ?1, '', ?2, ?3 WHERE NOT EXISTS (SELECT 1 FROM shelves WHERE id = ?1)",
        params![shelf_id, op.hlc, now_ms()],
    )?;
    tx.execute(
        "INSERT INTO shelf_items (shelf_id, book_id, hlc, added_at) VALUES (?1, ?2, ?3, ?4) \
         ON CONFLICT(shelf_id, book_id) DO UPDATE SET deleted = 0, hlc = excluded.hlc",
        params![shelf_id, book_id, op.hlc, now_ms()],
    )?;
    Ok(())
}
