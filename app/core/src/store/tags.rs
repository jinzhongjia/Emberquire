//! Book tags (Go `tags.go`); the entity ID is `bookID:name`.

use std::collections::BTreeMap;

use rusqlite::params;
use rusqlite::types::Value;

use super::*;

fn tag_id(book_id: &str, name: &str) -> String {
    format!("{book_id}:{name}")
}

fn tag_payload(book_id: &str, name: &str) -> serde_json::Value {
    serde_json::json!({ "bookId": book_id, "name": name })
}

const UPSERT_TAG: &str = "INSERT INTO tags (id, book_id, name, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5) \
     ON CONFLICT(id) DO UPDATE SET deleted = 0, hlc = excluded.hlc";

impl Store {
    /// Attaches a tag to a book (idempotent). Names are trimmed and may not
    /// be empty or contain `:`.
    pub fn tag_book(&mut self, book_id: &str, name: &str) -> Result<()> {
        let name = name.trim();
        if name.is_empty() || name.contains(':') {
            return Err(Error::Invalid("invalid tag name".into()));
        }
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        let id = tag_id(book_id, name);
        tx.execute(UPSERT_TAG, params![id, book_id, name, hlc, now_ms()])?;
        record_upsert(&tx, "tag", &id, &hlc, &tag_payload(book_id, name))?;
        tx.commit()?;
        Ok(())
    }

    pub fn untag_book(&mut self, book_id: &str, name: &str) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        let id = tag_id(book_id, name);
        tx.execute(
            "UPDATE tags SET deleted = 1, hlc = ?1 WHERE id = ?2",
            params![hlc, id],
        )?;
        record_delete(&tx, "tag", &id, &hlc, &tag_payload(book_id, name))?;
        tx.commit()?;
        Ok(())
    }

    /// Tag names per book (sorted by name), for shelf display.
    pub fn tags_for(&self, book_ids: &[&str]) -> Result<BTreeMap<String, Vec<String>>> {
        let mut out: BTreeMap<String, Vec<String>> = BTreeMap::new();
        if book_ids.is_empty() {
            return Ok(out);
        }
        let marks = vec!["?"; book_ids.len()].join(",");
        let mut stmt = self.db.prepare(&format!("SELECT book_id, name FROM tags WHERE deleted = 0 AND book_id IN ({marks}) ORDER BY name"))?;
        let args: Vec<Value> = book_ids
            .iter()
            .map(|id| Value::Text((*id).into()))
            .collect();
        let rows = stmt.query_map(rusqlite::params_from_iter(args), |r| {
            Ok((r.get::<_, String>(0)?, r.get::<_, String>(1)?))
        })?;
        for row in rows {
            let (book_id, name) = row?;
            out.entry(book_id).or_default().push(name);
        }
        Ok(out)
    }

    /// Every live tag name, for filter suggestions.
    pub fn tag_names(&self) -> Result<Vec<String>> {
        let mut stmt = self
            .db
            .prepare("SELECT DISTINCT name FROM tags WHERE deleted = 0 ORDER BY name")?;
        let rows = stmt.query_map([], |r| r.get(0))?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }
}

/// Merges a remote tag op.
pub(crate) fn apply_tag(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    #[derive(serde::Deserialize, Default)]
    struct Tag {
        #[serde(rename = "bookId", default)]
        book_id: String,
        #[serde(default)]
        name: String,
    }
    let (mut book_id, mut name) = match op.entity_id.split_once(':') {
        Some((a, b)) => (a.to_string(), b.to_string()),
        None => (op.entity_id.clone(), String::new()),
    };
    if op.kind != "delete" {
        let tag: Tag = serde_json::from_str(&op.payload)?;
        if !tag.book_id.is_empty() {
            book_id = tag.book_id;
        }
        if !tag.name.is_empty() {
            name = tag.name;
        }
    }
    if book_id.is_empty() || name.is_empty() {
        return Ok(());
    }
    if op.kind == "delete" {
        tx.execute(
            "UPDATE tags SET deleted = 1, hlc = ?1 WHERE id = ?2",
            params![op.hlc, op.entity_id],
        )?;
        return Ok(());
    }
    remote::stub_book(tx, &book_id, &op.hlc)?;
    tx.execute(
        UPSERT_TAG,
        params![op.entity_id, book_id, name, op.hlc, now_ms()],
    )?;
    Ok(())
}
