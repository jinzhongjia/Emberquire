//! Markdown / JSON export of a book's bookmarks and notes. Ports Go
//! `internal/export`: same Markdown layout, same `reader://open` deep links
//! (query keys sorted, Go `url.Values` escaping) and same JSON field names.

use std::collections::HashMap;

use serde::Serialize;
use time::macros::format_description;

use crate::model::{Book, Locator, ts};
use crate::store::{Result, Store};

fn is_pdf(loc: &Locator) -> bool { loc.kind == "pdf" }

fn position_text(loc: &Locator) -> String {
    if is_pdf(loc) { format!("第 {} 页", loc.page.saturating_add(1)) } else { format!("第 {} 节", loc.spine_index.saturating_add(1)) }
}

fn chunk_id(loc: &Locator) -> String {
    if is_pdf(loc) { loc.page.to_string() } else { loc.spine_index.to_string() }
}

fn section_title(paths: &HashMap<String, String>, loc: &Locator) -> String {
    let title = paths.get(&chunk_id(loc)).map(|s| s.trim()).unwrap_or("");
    if title == position_text(loc) { String::new() } else { title.to_string() }
}

fn location_text(loc: &Locator, section: &str) -> String {
    let base = position_text(loc);
    if section.is_empty() { base } else { format!("{section}（{base}）") }
}

/// Go `url.QueryEscape`: unreserved bytes pass, space → `+`, rest `%XX`.
fn query_escape(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for b in s.bytes() {
        match b {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' => out.push(b as char),
            b' ' => out.push('+'),
            _ => out.push_str(&format!("%{b:02X}")),
        }
    }
    out
}

fn deep_link(book_id: &str, loc: &Locator) -> String {
    // Keys in sorted order, like Go's url.Values.Encode: book, cfi, page|spine.
    let mut q = vec![format!("book={}", query_escape(book_id))];
    if !loc.cfi.is_empty() {
        q.push(format!("cfi={}", query_escape(&loc.cfi)));
    }
    q.push(if is_pdf(loc) { format!("page={}", loc.page) } else { format!("spine={}", loc.spine_index) });
    format!("reader://open?{}", q.join("&"))
}

fn minute_stamp(ms: i64) -> String {
    time::OffsetDateTime::from_unix_timestamp_nanos(ms as i128 * 1_000_000)
        .ok()
        .and_then(|t| t.format(format_description!("[year]-[month]-[day] [hour]:[minute]")).ok())
        .unwrap_or_default()
}

fn percent_text(p: f64) -> String { format!("{:.0}%", p * 100.0) }

const EMPTY_MARK: &str = "（暂无书签或笔记）";

/// Markdown digest of one book's bookmarks and notes.
pub fn notes(store: &Store, book: &Book) -> Result<String> {
    let marks = store.bookmarks(&book.id)?;
    let anns = store.annotations(&book.id)?;
    let paths = store.section_paths(&book.id).unwrap_or_default();
    let mut b = format!("# {}\n\n", book.title);
    if !book.author.is_empty() {
        b.push_str(&format!("作者：{}\n\n", book.author));
    }
    b.push_str("> 导出自 Emberquire\n\n");
    if !marks.is_empty() {
        b.push_str("## 书签\n\n");
        for m in &marks {
            let section = section_title(&paths, &m.locator);
            let pos = location_text(&m.locator, &section);
            let label = m.label.trim();
            let entry = if !label.is_empty() && label != section && label != pos { format!("{label} · {pos}") } else { pos };
            b.push_str(&format!("- {entry}（{}） · [打开]({})\n", percent_text(m.locator.percent), deep_link(&book.id, &m.locator)));
        }
        b.push('\n');
    }
    if !anns.is_empty() {
        b.push_str("## 笔记\n\n");
        for a in &anns {
            let section = section_title(&paths, &a.locator);
            let mut heading = format!("{} · {}", location_text(&a.locator, &section), minute_stamp(a.created_at));
            if a.source == "ai" {
                heading.push_str(" · AI");
            }
            b.push_str(&format!("### {heading}\n\n位置：[打开]({})\n\n", deep_link(&book.id, &a.locator)));
            if !a.text.is_empty() {
                b.push_str(&format!("> {}\n\n", a.text.trim().replace('\n', "\n> ")));
            }
            if !a.note.is_empty() {
                b.push_str(&format!("{}\n\n", a.note.trim()));
            }
        }
    }
    if marks.is_empty() && anns.is_empty() {
        b.push_str(EMPTY_MARK);
        b.push('\n');
    }
    Ok(b)
}

/// Concatenated digests of every book that has any bookmarks or notes.
pub fn all(store: &Store, books: &[Book]) -> Result<String> {
    let mut out = String::new();
    for book in books {
        let data = notes(store, book)?;
        if data.contains(EMPTY_MARK) {
            continue;
        }
        out.push_str(&data);
        out.push_str("\n---\n\n");
    }
    Ok(out)
}

/// Whole numbers print as integers (Go's `0.5`, `1`, `0`).
fn go_number<S: serde::Serializer>(v: &f64, s: S) -> std::result::Result<S::Ok, S::Error> {
    if v.fract() == 0.0 && v.abs() < 1e15 { s.serialize_i64(*v as i64) } else { s.serialize_f64(*v) }
}

fn rfc3339<S: serde::Serializer>(ms: &i64, s: S) -> std::result::Result<S::Ok, S::Error> {
    ts::serialize(ms, s)
}

#[allow(clippy::ptr_arg)] // serde `skip_serializing_if` passes &String
fn is_empty(s: &String) -> bool { s.is_empty() }

#[derive(Debug, Serialize)]
pub struct BookmarkJson {
    pub id: String,
    pub label: String,
    #[serde(skip_serializing_if = "is_empty")]
    pub section: String,
    pub location: String,
    #[serde(skip_serializing_if = "is_empty")]
    pub cfi: String,
    #[serde(serialize_with = "go_number")]
    pub percent: f64,
    pub link: String,
    #[serde(rename = "createdAt", serialize_with = "rfc3339")]
    pub created_at: i64,
}

#[derive(Debug, Serialize)]
pub struct NoteJson {
    pub id: String,
    #[serde(skip_serializing_if = "is_empty")]
    pub section: String,
    pub location: String,
    #[serde(skip_serializing_if = "is_empty")]
    pub cfi: String,
    pub link: String,
    #[serde(skip_serializing_if = "is_empty")]
    pub color: String,
    #[serde(skip_serializing_if = "is_empty")]
    pub text: String,
    pub note: String,
    #[serde(skip_serializing_if = "is_empty")]
    pub source: String,
    #[serde(rename = "createdAt", serialize_with = "rfc3339")]
    pub created_at: i64,
    #[serde(rename = "updatedAt", serialize_with = "rfc3339")]
    pub updated_at: i64,
}

#[derive(Debug, Serialize)]
pub struct BookJson {
    pub id: String,
    pub title: String,
    #[serde(skip_serializing_if = "is_empty")]
    pub author: String,
    pub bookmarks: Vec<BookmarkJson>,
    pub notes: Vec<NoteJson>,
}

fn book_json(store: &Store, book: &Book) -> Result<BookJson> {
    let paths = store.section_paths(&book.id).unwrap_or_default();
    let bookmarks = store.bookmarks(&book.id)?.into_iter().map(|m| {
        let section = section_title(&paths, &m.locator);
        let label = if m.label.trim().is_empty() { location_text(&m.locator, &section) } else { m.label.trim().to_string() };
        BookmarkJson {
            id: m.id, label, section, location: position_text(&m.locator), cfi: m.locator.cfi.clone(),
            percent: m.locator.percent, link: deep_link(&book.id, &m.locator), created_at: m.created_at,
        }
    }).collect();
    let notes = store.annotations(&book.id)?.into_iter().map(|a| NoteJson {
        id: a.id, section: section_title(&paths, &a.locator), location: position_text(&a.locator), cfi: a.locator.cfi.clone(),
        link: deep_link(&book.id, &a.locator), color: a.color, text: a.text, note: a.note, source: a.source,
        created_at: a.created_at, updated_at: a.updated_at,
    }).collect();
    Ok(BookJson { id: book.id.clone(), title: book.title.clone(), author: book.author.clone(), bookmarks, notes })
}

/// Structured export of one book (included even without marks).
pub fn json(store: &Store, book: &Book) -> Result<String> {
    Ok(serde_json::to_string_pretty(&book_json(store, book)?)?)
}

/// JSON array of every book that has bookmarks or notes.
pub fn all_json(store: &Store, books: &[Book]) -> Result<String> {
    let mut out = Vec::new();
    for book in books {
        let data = book_json(store, book)?;
        if !data.bookmarks.is_empty() || !data.notes.is_empty() {
            out.push(data);
        }
    }
    Ok(serde_json::to_string_pretty(&out)?)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn book(format: &str) -> Book {
        Book { id: "b1".into(), hash: "h1".into(), format: format.into(), path: "books/b1".into(), size: 1, title: "书".into(), author: "作者".into(), cover: String::new(), added_at: 1 }
    }

    fn loc(kind: &str, spine: i64, page: i64, cfi: &str, percent: f64) -> Locator {
        Locator { kind: kind.into(), spine_index: spine, page, cfi: cfi.into(), percent, ..Default::default() }
    }

    #[test]
    fn markdown_notes() {
        let mut s = Store::open_in_memory().unwrap();
        let b = book("epub");
        s.add_book(&b, &[("1".into(), "第二章 远行".into(), "正文".into())]).unwrap();
        s.add_bookmark(&b.id, &loc("epub", 1, 0, "", 0.5), "第二章").unwrap();
        s.add_annotation(&b.id, &loc("epub", 1, 0, "", 0.5), "yellow", "", "这个想法不错", "ai").unwrap();
        let md = notes(&s, &b).unwrap();
        for want in ["# 书", "作者：作者", "## 书签", "第二章", "## 笔记", "这个想法不错", "第二章 远行（第 2 节）", " · AI", "reader://open?book=b1&spine=1", "位置：[打开]"] {
            assert!(md.contains(want), "missing {want}:\n{md}");
        }
    }

    #[test]
    fn json_export_for_pdf() {
        let mut s = Store::open_in_memory().unwrap();
        let b = book("pdf");
        s.add_book(&b, &[]).unwrap();
        let l = loc("pdf", 0, 2, "", 0.7);
        s.add_bookmark(&b.id, &l, "第三页").unwrap();
        s.add_annotation(&b.id, &l, "blue", "原文", "批注", "ai").unwrap();
        let text = all_json(&s, &[b]).unwrap();
        for want in ["\"title\": \"书\"", "\"label\": \"第三页\"", "\"location\": \"第 3 页\"", "\"note\": \"批注\"", "\"text\": \"原文\"", "reader://open?book=b1&page=2", "\"percent\": 0.7"] {
            assert!(text.contains(want), "missing {want} in {text}");
        }
    }

    #[test]
    fn cfi_links_use_go_escaping() {
        let mut s = Store::open_in_memory().unwrap();
        let b = book("epub");
        s.add_book(&b, &[]).unwrap();
        let l = loc("epub", 1, 0, "epubcfi(/6/4!/4/2/1:5)", 0.5);
        s.add_bookmark(&b.id, &l, "精确位置").unwrap();
        s.add_annotation(&b.id, &l, "yellow", "", "CFI 笔记", "").unwrap();
        let md = notes(&s, &b).unwrap();
        assert!(md.contains("reader://open?book=b1&cfi=epubcfi%28%2F6%2F4%21%2F4%2F2%2F1%3A5%29&spine=1"), "{md}");
        let text = json(&s, &b).unwrap();
        for want in ["\"cfi\": \"epubcfi(/6/4!/4/2/1:5)\"", "\"label\": \"精确位置\"", "\"percent\": 0.5", "\"link\": \"reader://open?book=b1&cfi="] {
            assert!(text.contains(want), "missing {want} in {text}");
        }
    }

    #[test]
    fn empty_and_all() {
        let mut s = Store::open_in_memory().unwrap();
        let b = book("epub");
        s.add_book(&b, &[]).unwrap();
        assert!(notes(&s, &b).unwrap().contains("（暂无书签或笔记）"));
        assert_eq!(all(&s, std::slice::from_ref(&b)).unwrap(), "");
        assert_eq!(all_json(&s, std::slice::from_ref(&b)).unwrap(), "[]");
        assert!(json(&s, &b).unwrap().contains("\"bookmarks\": []"));
    }
}
