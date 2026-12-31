use rusqlite::params;

use super::*;
use crate::model::SearchHit;

/// Han / Hiragana / Katakana / Hangul. These ranges copy Go's `unicode.Han`,
/// `unicode.Hiragana`, `unicode.Katakana` and `unicode.Hangul` tables
/// (inclusive bounds and strides), since the FTS text written here must be
/// byte-identical to what the Go build writes into a shared database.
const IDEOGRAPH_RANGES: &[(u32, u32, u32)] = &[
    // Han
    (0x2E80, 0x2E99, 1),
    (0x2E9B, 0x2EF3, 1),
    (0x2F00, 0x2FD5, 1),
    (0x3005, 0x3007, 2),
    (0x3021, 0x3029, 1),
    (0x3038, 0x303B, 1),
    (0x3400, 0x4DBF, 1),
    (0x4E00, 0x9FFF, 1),
    (0xF900, 0xFA6D, 1),
    (0xFA70, 0xFAD9, 1),
    (0x16FE2, 0x16FE3, 1),
    (0x16FF0, 0x16FF6, 1),
    (0x20000, 0x2A6DF, 1),
    (0x2A700, 0x2B81D, 1),
    (0x2B820, 0x2CEAD, 1),
    (0x2CEB0, 0x2EBE0, 1),
    (0x2EBF0, 0x2EE5D, 1),
    (0x2F800, 0x2FA1D, 1),
    (0x30000, 0x3134A, 1),
    (0x31350, 0x33479, 1),
    // Hiragana
    (0x3041, 0x3096, 1),
    (0x309D, 0x309F, 1),
    (0x1B001, 0x1B11F, 1),
    (0x1B132, 0x1B150, 30),
    (0x1B151, 0x1B152, 1),
    (0x1F200, 0x1F200, 1),
    // Katakana
    (0x30A1, 0x30FA, 1),
    (0x30FD, 0x30FF, 1),
    (0x31F0, 0x31FF, 1),
    (0x32D0, 0x32FE, 1),
    (0x3300, 0x3357, 1),
    (0xFF66, 0xFF6F, 1),
    (0xFF71, 0xFF9D, 1),
    (0x1AFF0, 0x1AFF3, 1),
    (0x1AFF5, 0x1AFFB, 1),
    (0x1AFFD, 0x1AFFE, 1),
    (0x1B000, 0x1B120, 288),
    (0x1B121, 0x1B122, 1),
    (0x1B155, 0x1B164, 15),
    (0x1B165, 0x1B167, 1),
    // Hangul
    (0x1100, 0x11FF, 1),
    (0x302E, 0x302F, 1),
    (0x3131, 0x318E, 1),
    (0x3200, 0x321E, 1),
    (0x3260, 0x327E, 1),
    (0xA960, 0xA97C, 1),
    (0xAC00, 0xD7A3, 1),
    (0xD7B0, 0xD7C6, 1),
    (0xD7CB, 0xD7FB, 1),
    (0xFFA0, 0xFFBE, 1),
    (0xFFC2, 0xFFC7, 1),
    (0xFFCA, 0xFFCF, 1),
    (0xFFD2, 0xFFD7, 1),
    (0xFFDA, 0xFFDC, 1),
];

fn ideograph(c: char) -> bool {
    let x = c as u32;
    IDEOGRAPH_RANGES
        .iter()
        .any(|&(lo, hi, stride)| x >= lo && x <= hi && (x - lo) % stride == 0)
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
