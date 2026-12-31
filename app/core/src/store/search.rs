use rusqlite::params;

use super::*;
use crate::model::SearchHit;

/// Han / Hiragana / Katakana / Hangul (Go checks the `unicode.Han` etc.
/// script tables; these are the same blocks).
fn ideograph(c: char) -> bool {
    matches!(c as u32,
        0x1100..=0x11FF | 0x2E80..=0x2FD5 | 0x3005 | 0x3007 | 0x3021..=0x3029 | 0x302E..=0x302F | 0x3038..=0x303B
        | 0x3041..=0x3096 | 0x309D..=0x309F | 0x30A1..=0x30FA | 0x30FD..=0x30FF | 0x3131..=0x318E | 0x31F0..=0x31FF
        | 0x3200..=0x321E | 0x3220..=0x3247 | 0x3260..=0x327E | 0x3280..=0x32B0 | 0x32D0..=0x32FE | 0x3300..=0x3357
        | 0x3400..=0x4DBF | 0x4E00..=0x9FFF | 0xA960..=0xA97C | 0xAC00..=0xD7A3 | 0xD7B0..=0xD7C6 | 0xD7CB..=0xD7FB
        | 0xF900..=0xFAD9 | 0xFF66..=0xFF6F | 0xFF71..=0xFF9D | 0xFFA0..=0xFFDC | 0x1B000..=0x1B16F | 0x1F200
        | 0x20000..=0x323AF)
}

/// Separates consecutive CJK ideographs with zero-width spaces so the
/// `unicode61` tokenizer indexes them one by one, which makes Chinese queries
/// match substrings anywhere in a word.
pub(crate) fn fts_text(s: &str) -> String {
    let mut out = String::with_capacity(s.len() + s.len() / 3);
    let mut prev = false;
    for c in s.chars() {
        let cur = ideograph(c);
        if cur && prev {
            out.push('\u{200b}');
        }
        out.push(c);
        prev = cur;
    }
    out
}

impl Store {
    /// Full-text search over live books (AND of whitespace-separated terms).
    pub fn search(&self, query: &str) -> Result<Vec<SearchHit>> {
        let parts: Vec<String> = query
            .split_whitespace()
            .map(|term| format!("\"{}\"", fts_text(term).replace('"', "\"\"")))
            .collect();
        if parts.is_empty() {
            return Ok(Vec::new());
        }
        let mut stmt = self.db.prepare(
            "SELECT b.id, b.hash, b.format, b.path, b.size, b.title, b.author, COALESCE(b.cover_path, ''), b.added_at, \
                    book_fts.chunk_id, snippet(book_fts, 2, '', '', '…', 24) \
             FROM book_fts JOIN books b ON b.id = book_fts.book_id \
             WHERE book_fts MATCH ?1 AND b.deleted = 0 ORDER BY rank LIMIT 50",
        )?;
        let rows = stmt.query_map(params![parts.join(" ")], |r| {
            Ok(SearchHit {
                book: book_row_at(r, 0)?,
                chunk_id: r.get(9)?,
                snippet: r.get::<_, String>(10)?.replace('\u{200b}', ""),
                cfi: String::new(),
            })
        })?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }
}
