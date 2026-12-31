//! Reading progress in `reading_state` (same row and JSON as Go
//! `Store.SaveProgress`, so the sync outbox payload is unchanged).

use rusqlite::{OptionalExtension, params};

use crate::render::Locator;
use crate::store::{Error, Result, Store, enqueue, mark_entity, revision};

impl Store {
    /// Saves where `book_id` is being read and queues the sync op.
    pub fn save_progress(&mut self, book_id: &str, loc: &Locator) -> Result<()> {
        if !loc.percent.is_finite() || !(0.0..=1.0).contains(&loc.percent) {
            return Err(Error::NotFound);
        }
        let data = serde_json::to_string(loc)?;
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        let now = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map(|d| d.as_millis() as i64)
            .unwrap_or(0);
        tx.execute(
            "INSERT INTO reading_state (book_id, locator, percent, hlc, updated_at) VALUES (?1, ?2, ?3, ?4, ?5) \
             ON CONFLICT(book_id) DO UPDATE SET locator = excluded.locator, percent = excluded.percent, hlc = excluded.hlc, updated_at = excluded.updated_at",
            params![book_id, data, loc.percent, hlc, now],
        )?;
        mark_entity(&tx, "progress", book_id, &hlc)?;
        enqueue(&tx, "progress", book_id, &hlc, "upsert", &serde_json::json!({ "bookId": book_id, "locator": loc }).to_string())?;
        tx.commit()?;
        Ok(())
    }

    /// The saved position of `book_id`, if any.
    pub fn progress(&self, book_id: &str) -> Result<Option<Locator>> {
        let raw: Option<String> = self
            .db
            .query_row("SELECT locator FROM reading_state WHERE book_id = ?1", [book_id], |r| r.get(0))
            .optional()?;
        Ok(match raw {
            Some(s) => Some(serde_json::from_str(&s)?),
            None => None,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::Book;

    #[test]
    fn progress_round_trip_and_outbox() {
        let mut s = Store::open_in_memory().unwrap();
        let b = Book { id: "b1".into(), hash: "h".into(), format: "epub".into(), path: "p".into(), size: 1, title: "t".into(), author: "a".into(), cover: String::new(), added_at: 1 };
        s.add_book(&b, &[]).unwrap();
        assert!(s.progress("b1").unwrap().is_none());
        let l = Locator { kind: "epub".into(), href: "c1.xhtml".into(), spine_index: 1, y: 0.25, percent: 0.4 };
        s.save_progress("b1", &l).unwrap();
        s.save_progress("b1", &Locator { y: 0.5, ..l.clone() }).unwrap();
        assert_eq!(s.progress("b1").unwrap().unwrap().y, 0.5);
        assert!(s.save_progress("b1", &Locator { percent: 2.0, ..l }).is_err());
    }
}
