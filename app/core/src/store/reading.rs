//! Reading progress and local reading-time statistics (Go `store.go`
//! progress functions, `reading_time.go`).

use std::collections::BTreeMap;

use rusqlite::{OptionalExtension, params};

use super::*;
use crate::model::{Locator, ReadingStat};

impl Store {
    pub fn save_progress(&mut self, book_id: &str, loc: &Locator) -> Result<()> {
        if !loc.percent.is_finite() || !(0.0..=1.0).contains(&loc.percent) || loc.page < 0 {
            return Err(Error::Invalid("invalid reading progress".into()));
        }
        let data = serde_json::to_string(loc)?;
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute(
            "INSERT INTO reading_state (book_id, locator, percent, hlc, updated_at) VALUES (?1, ?2, ?3, ?4, ?5) \
             ON CONFLICT(book_id) DO UPDATE SET locator = excluded.locator, percent = excluded.percent, hlc = excluded.hlc, updated_at = excluded.updated_at",
            params![book_id, data, loc.percent, hlc, now_ms()],
        )?;
        record_upsert(
            &tx,
            "progress",
            book_id,
            &hlc,
            &serde_json::json!({ "bookId": book_id, "locator": loc }),
        )?;
        tx.commit()?;
        Ok(())
    }

    pub fn progress(&self, book_id: &str) -> Result<Locator> {
        let raw: String = self
            .db
            .query_row(
                "SELECT locator FROM reading_state WHERE book_id = ?1",
                [book_id],
                |r| r.get(0),
            )
            .optional()?
            .ok_or(Error::NotFound)?;
        Ok(serde_json::from_str(&raw)?)
    }

    /// Percent read (0–1) per book that has state.
    pub fn progress_by_book(&self) -> Result<BTreeMap<String, f64>> {
        let mut stmt = self
            .db
            .prepare("SELECT book_id, percent FROM reading_state")?;
        let rows = stmt.query_map([], |r| Ok((r.get(0)?, r.get(1)?)))?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// Last-read timestamp (unix ms) per book.
    pub fn progress_times(&self) -> Result<BTreeMap<String, i64>> {
        let mut stmt = self
            .db
            .prepare("SELECT book_id, updated_at FROM reading_state")?;
        let rows = stmt.query_map([], |r| Ok((r.get(0)?, r.get(1)?)))?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// Adds reading seconds for a book under today's local date. Local-only
    /// statistics; not part of sync.
    pub fn record_reading(&mut self, book_id: &str, seconds: i64) -> Result<()> {
        if seconds <= 0 {
            return Ok(());
        }
        self.db.execute(
            "INSERT INTO reading_time (book_id, day, seconds) VALUES (?1, date('now', 'localtime'), ?2) \
             ON CONFLICT (book_id, day) DO UPDATE SET seconds = seconds + excluded.seconds",
            params![book_id, seconds],
        )?;
        Ok(())
    }

    /// Per-book totals ordered by most time read.
    pub fn reading_stats(&self) -> Result<Vec<ReadingStat>> {
        let mut stmt = self.db.prepare("SELECT book_id, SUM(seconds), COUNT(*) FROM reading_time GROUP BY book_id ORDER BY 2 DESC")?;
        let rows = stmt.query_map([], |r| {
            Ok(ReadingStat {
                book_id: r.get(0)?,
                seconds: r.get(1)?,
                days: r.get(2)?,
            })
        })?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// Total reading seconds across all books.
    pub fn reading_total(&self) -> Result<i64> {
        Ok(self.db.query_row(
            "SELECT COALESCE(SUM(seconds), 0) FROM reading_time",
            [],
            |r| r.get(0),
        )?)
    }

    /// Seconds read in the last `days` days, inclusive of today.
    pub fn reading_since(&self, days: i64) -> Result<i64> {
        Ok(self.db.query_row(
            "SELECT COALESCE(SUM(seconds), 0) FROM reading_time WHERE day >= date('now', 'localtime', ?1)",
            [format!("-{} days", (days - 1).max(0))],
            |r| r.get(0),
        )?)
    }
}

/// Merges a remote progress op.
pub(crate) fn apply_progress(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute(
            "DELETE FROM reading_state WHERE book_id = ?1",
            [&op.entity_id],
        )?;
        return Ok(());
    }
    #[derive(serde::Deserialize)]
    struct Payload {
        #[serde(rename = "bookId", default)]
        book_id: String,
        #[serde(default)]
        locator: Locator,
    }
    let payload: Payload = serde_json::from_str(&op.payload)?;
    let book_id = if payload.book_id.is_empty() {
        op.entity_id.clone()
    } else {
        payload.book_id
    };
    remote::stub_book(tx, &book_id, &op.hlc)?;
    tx.execute(
        "INSERT INTO reading_state (book_id, locator, percent, hlc, updated_at) VALUES (?1, ?2, ?3, ?4, ?5) \
         ON CONFLICT(book_id) DO UPDATE SET locator = excluded.locator, percent = excluded.percent, hlc = excluded.hlc, updated_at = excluded.updated_at",
        params![book_id, serde_json::to_string(&payload.locator)?, payload.locator.percent, op.hlc, now_ms()],
    )?;
    Ok(())
}
