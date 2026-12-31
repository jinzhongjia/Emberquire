//! Everything the bookshelf screen needs in one read (Go
//! `App.refreshShelfData`), so the UI makes one call instead of one per book.

use std::collections::BTreeMap;

use serde::Serialize;

use super::*;
use crate::model::{Book, BookInfo, Shelf};

/// Snapshot of the shelf: books plus the per-book maps the filters use. The
/// grouping, filtering and sorting logic lives in the UI (`ui/shelf.ts`).
#[derive(Debug, Clone, PartialEq, Default, Serialize)]
pub struct ShelfData {
    pub books: Vec<Book>,
    pub shelves: Vec<Shelf>,
    /// book id → first shelf id (the one-group-per-book UI).
    #[serde(rename = "shelfByBook")]
    pub shelf_by_book: BTreeMap<String, String>,
    /// book id → percent read, 0–1.
    pub progress: BTreeMap<String, f64>,
    /// book id → last read, unix ms.
    #[serde(rename = "progressAt")]
    pub progress_at: BTreeMap<String, i64>,
    /// book id → [bookmarks, annotations].
    #[serde(rename = "markCounts")]
    pub mark_counts: BTreeMap<String, [i64; 2]>,
    /// book id → tag names.
    pub tags: BTreeMap<String, Vec<String>>,
    #[serde(rename = "tagNames")]
    pub tag_names: Vec<String>,
    /// Synced `shelf.sort` preference (`""` = date added).
    pub sort: String,
    /// Synced `shelf.format` preference (`""` = all formats).
    pub format: String,
}

impl Store {
    pub fn shelf_data(&self) -> Result<ShelfData> {
        let books = self.books()?;
        let mut shelf_by_book = BTreeMap::new();
        {
            let mut stmt = self.db.prepare("SELECT book_id, shelf_id FROM shelf_items WHERE deleted = 0 ORDER BY added_at, rowid")?;
            let rows =
                stmt.query_map([], |r| Ok((r.get::<_, String>(0)?, r.get::<_, String>(1)?)))?;
            for row in rows {
                let (book_id, shelf_id) = row?;
                shelf_by_book.entry(book_id).or_insert(shelf_id);
            }
        }
        let ids: Vec<&str> = books.iter().map(|b| b.id.as_str()).collect();
        let tags = self.tags_for(&ids)?;
        Ok(ShelfData {
            shelves: self.shelves()?,
            shelf_by_book,
            progress: self.progress_by_book()?,
            progress_at: self.progress_times()?,
            mark_counts: self.mark_counts()?,
            tags,
            tag_names: self.tag_names()?,
            sort: self.setting("shelf.sort")?.unwrap_or_default(),
            format: self.setting("shelf.format")?.unwrap_or_default(),
            books,
        })
    }

    /// The info dialog's payload: what the store knows about the book. File
    /// metadata (language, publisher, accessibility …) joins in with the
    /// format parsers.
    pub fn book_info(&self, id: &str) -> Result<BookInfo> {
        Ok(BookInfo {
            book: self.book(id)?,
            ..Default::default()
        })
    }
}
