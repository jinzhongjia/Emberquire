use rusqlite::{OptionalExtension, params};

use super::*;
use crate::model::{Book, TextChunk};
use crate::store::search::fts_text;

impl Store {
    /// Adds a book with its text chunks; `false` when one with the same hash
    /// already exists.
    pub fn add_book(&mut self, book: &Book, chunks: &[TextChunk]) -> Result<bool> {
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
        for chunk in chunks {
            tx.execute(
                "INSERT INTO book_fts (book_id, chunk_id, title_path, text) VALUES (?1, ?2, ?3, ?4)",
                params![book.id, chunk.id, chunk.path, fts_text(&chunk.text)],
            )?;
        }
        enqueue(&tx, "book", &book.id, &hlc, "upsert", book)?;
        tx.commit()?;
        Ok(true)
    }

    /// Live books, newest first.
    pub fn books(&self) -> Result<Vec<Book>> {
        let mut stmt = self.db.prepare(&format!(
            "SELECT {BOOK_COLUMNS} FROM books WHERE deleted = 0 ORDER BY added_at DESC, id DESC"
        ))?;
        let rows = stmt.query_map([], book_row)?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    pub fn book(&self, id: &str) -> Result<Book> {
        self.db
            .query_row(
                &format!("SELECT {BOOK_COLUMNS} FROM books WHERE id = ?1 AND deleted = 0"),
                [id],
                book_row,
            )
            .optional()?
            .ok_or(Error::NotFound)
    }

    /// Renames a book and enqueues a book upsert in the same transaction so
    /// the new title/author replicates.
    pub fn update_book_meta(&mut self, id: &str, title: &str, author: &str) -> Result<()> {
        let title = title.trim();
        if title.is_empty() {
            return Err(Error::Invalid("书名不能为空".into()));
        }
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        expect_changed(tx.execute(
            "UPDATE books SET title = ?1, author = ?2, hlc = ?3 WHERE id = ?4 AND deleted = 0",
            params![title, author, hlc, id],
        )?)?;
        let book = tx.query_row(
            &format!("SELECT {BOOK_COLUMNS} FROM books WHERE id = ?1"),
            [id],
            book_row,
        )?;
        record_upsert(&tx, "book", id, &hlc, &book)?;
        tx.commit()?;
        Ok(())
    }

    /// Soft-deletes a book, drops its text index and queues a delete op.
    pub fn delete_book(&mut self, id: &str) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        expect_changed(tx.execute(
            "UPDATE books SET deleted = 1, hlc = ?1 WHERE id = ?2 AND deleted = 0",
            params![hlc, id],
        )?)?;
        tx.execute("DELETE FROM book_fts WHERE book_id = ?1", [id])?;
        record_delete(&tx, "book", id, &hlc, &serde_json::json!({ "id": id }))?;
        tx.commit()?;
        Ok(())
    }

    /// A previously cloud-only book now has its file on this device.
    /// Device-local state: nothing is enqueued.
    pub fn mark_book_local(&mut self, id: &str, path: &str, size: i64) -> Result<()> {
        expect_changed(self.db.execute(
            "UPDATE books SET path = ?1, size = ?2 WHERE id = ?3",
            params![path, size, id],
        )?)
    }

    /// The indexed text of one chunk with the CJK separators removed.
    pub fn section_text(&self, book_id: &str, chunk_id: &str) -> Result<String> {
        let text: String = self
            .db
            .query_row(
                "SELECT text FROM book_fts WHERE book_id = ?1 AND chunk_id = ?2",
                params![book_id, chunk_id],
                |r| r.get(0),
            )
            .optional()?
            .ok_or(Error::NotFound)?;
        Ok(text.replace('\u{200b}', ""))
    }

    /// `chunk_id → title_path` for a book's FTS chunks.
    pub fn section_paths(
        &self,
        book_id: &str,
    ) -> Result<std::collections::BTreeMap<String, String>> {
        let mut stmt = self
            .db
            .prepare("SELECT chunk_id, title_path FROM book_fts WHERE book_id = ?1")?;
        let rows = stmt.query_map([book_id], |r| Ok((r.get(0)?, r.get(1)?)))?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// Indexed chunk IDs of a book, ascending by their numeric value.
    pub fn chunk_ids(&self, book_id: &str) -> Result<Vec<String>> {
        let mut stmt = self.db.prepare(
            "SELECT chunk_id FROM book_fts WHERE book_id = ?1 ORDER BY CAST(chunk_id AS INTEGER)",
        )?;
        let rows = stmt.query_map([book_id], |r| r.get(0))?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// Stores an embedding (a local cache; never synced).
    pub fn save_embedding(
        &mut self,
        book_id: &str,
        chunk_id: &str,
        model: &str,
        vec: &[f32],
    ) -> Result<()> {
        let blob: Vec<u8> = vec.iter().flat_map(|v| v.to_le_bytes()).collect();
        self.db.execute(
            "INSERT INTO embeddings (book_id, chunk_id, model, vec, created_at) VALUES (?1, ?2, ?3, ?4, ?5) \
             ON CONFLICT(book_id, chunk_id, model) DO UPDATE SET vec = excluded.vec",
            params![book_id, chunk_id, model, blob, now_ms()],
        )?;
        Ok(())
    }

    /// Every stored vector of a book under a model.
    pub fn embeddings_for(
        &self,
        book_id: &str,
        model: &str,
    ) -> Result<std::collections::BTreeMap<String, Vec<f32>>> {
        let mut stmt = self
            .db
            .prepare("SELECT chunk_id, vec FROM embeddings WHERE book_id = ?1 AND model = ?2")?;
        let rows = stmt.query_map(params![book_id, model], |r| {
            let blob: Vec<u8> = r.get(1)?;
            let vec = blob
                .chunks_exact(4)
                .map(|c| f32::from_le_bytes([c[0], c[1], c[2], c[3]]))
                .collect();
            Ok((r.get(0)?, vec))
        })?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }
}
