//! Plain text, Markdown and HTML imports (port of `internal/formats/text`).
//!
//! All three produce a list of [`Section`]s; the reader renders a section
//! with [`Document::html`], which escapes everything, so no markup from
//! the source file ever reaches the reader.

use std::sync::LazyLock;

use encoding_rs::{GB18030, UTF_16BE, UTF_16LE};
use regex::Regex;
use scraper::{Html, Node, node::Element};

use super::error::{FormatError, Result};

pub const MAX_TEXT_BYTES: usize = 64 << 20;
const MAX_SECTIONS: usize = 20000;
const DEFAULT_TITLE: &str = "正文";

static HEADING: LazyLock<Regex> = LazyLock::new(|| {
    // Go's `\w` / `\s` are ASCII-only; spell them out to match.
    Regex::new(
        r"^(第[一二三四五六七八九十百千零〇0-9]+[章节卷部回篇]|Chapter[ \t\n\x0c\r]+[A-Za-z0-9_]+|CHAPTER[ \t\n\x0c\r]+[A-Za-z0-9_]+|卷[ \t\n\x0c\r]*[0-9一二三四五六七八九十]+)",
    )
    .unwrap()
});
static MD_HEADING: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^#{1,6}\s+\S").unwrap());

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Section {
    pub title: String,
    pub text: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Document {
    pub sections: Vec<Section>,
}

fn unsupported_text() -> FormatError {
    FormatError::new("text must be UTF-8, UTF-16 or GB18030")
}

/// Returns the text as UTF-8. Accepts UTF-8 (with optional BOM), UTF-16
/// with BOM, and falls back to GB18030 for legacy Chinese files.
fn decode(mut data: &[u8]) -> Result<String> {
    if data.starts_with(&[0xEF, 0xBB, 0xBF]) {
        data = &data[3..];
    }
    if let Ok(s) = std::str::from_utf8(data) {
        if !printable(s) {
            return Err(unsupported_text());
        }
        return Ok(s.to_owned());
    }
    if data.len() >= 2 {
        let utf16 = if data.starts_with(&[0xFF, 0xFE]) {
            Some(UTF_16LE)
        } else if data.starts_with(&[0xFE, 0xFF]) {
            Some(UTF_16BE)
        } else {
            None
        };
        if let Some(enc) = utf16 {
            let (decoded, _) = enc.decode_with_bom_removal(data);
            if printable(&decoded) {
                return Ok(decoded.into_owned());
            }
        }
    }
    let (decoded, _, _) = GB18030.decode(data);
    if !printable(&decoded) {
        return Err(unsupported_text());
    }
    Ok(decoded.into_owned())
}

/// Rejects decoded content with too many control characters, which
/// indicates a binary file rather than a legacy-encoded text.
fn printable(s: &str) -> bool {
    let mut total = 0usize;
    let mut bad = 0usize;
    for c in s.chars() {
        total += 1;
        if (c.is_control() && c != '\n' && c != '\t' && c != '\r') || c == '\u{FFFD}' {
            bad += 1;
        }
    }
    total != 0 && bad * 50 <= total
}

fn check_size(len: usize, what: &str) -> Result<()> {
    if len == 0 || len > MAX_TEXT_BYTES {
        return Err(FormatError::new(format!(
            "{what} size outside supported range"
        )));
    }
    Ok(())
}

/// Accumulates sections the way the Go closures did. `reset_title_on_empty`
/// differs between plain text (keeps a pending title) and Markdown/HTML.
struct Builder {
    sections: Vec<Section>,
    title: String,
    body: String,
    reset_title_on_empty: bool,
}

impl Builder {
    fn new(reset_title_on_empty: bool) -> Self {
        Self {
            sections: Vec::new(),
            title: String::new(),
            body: String::new(),
            reset_title_on_empty,
        }
    }

    fn flush(&mut self) {
        let content = self.body.trim().to_owned();
        self.body.clear();
        if content.is_empty() {
            if self.reset_title_on_empty {
                self.title.clear();
            }
            return;
        }
        if self.sections.len() >= MAX_SECTIONS {
            let last = self.sections.last_mut().unwrap();
            last.text.push_str("\n\n");
            last.text.push_str(&content);
            return;
        }
        let name = self.title.trim().to_owned();
        self.title.clear();
        let title = if name.is_empty() {
            DEFAULT_TITLE.to_owned()
        } else {
            name
        };
        self.sections.push(Section {
            title,
            text: content,
        });
    }

    fn finish(mut self, what: &str) -> Result<Document> {
        self.flush();
        if self.sections.is_empty() {
            return Err(FormatError::new(format!("{what} has no readable content")));
        }
        Ok(Document {
            sections: self.sections,
        })
    }
}

/// Parses plain text, splitting at chapter-style heading lines.
pub fn open(data: &[u8]) -> Result<Document> {
    check_size(data.len(), "text")?;
    let text = decode(data)?;
    let text = text.replace("\r\n", "\n");
    let mut b = Builder::new(false);
    for line in text.split('\n') {
        let line = line.trim_end_matches([' ', '\t']);
        let trimmed = line.trim();
        if !trimmed.is_empty() && trimmed.chars().count() <= 60 && HEADING.is_match(trimmed) {
            b.flush();
            b.title.push_str(trimmed);
            continue;
        }
        if line.is_empty() {
            b.body.push_str("\n\n");
            continue;
        }
        b.body.push_str(line);
        b.body.push('\n');
    }
    b.finish("text")
}

/// Parses Markdown into sections split at ATX headings; markup is kept as
/// literal text (safe, readable).
pub fn open_markdown(data: &[u8]) -> Result<Document> {
    check_size(data.len(), "markdown")?;
    let text = decode(data)?.replace("\r\n", "\n");
    let mut b = Builder::new(true);
    for line in text.split('\n') {
        if MD_HEADING.is_match(line.trim()) {
            b.flush();
            b.title.push_str(line.trim_start_matches('#').trim());
            continue;
        }
        b.body.push_str(line);
        b.body.push('\n');
    }
    b.finish("markdown")
}

/// Extracts visible text from an HTML file into sections split at h1/h2
/// headings. All markup is dropped; this is a text import, not an HTML
/// renderer, so scripts and styles never reach the reader.
pub fn open_html(data: &[u8]) -> Result<Document> {
    check_size(data.len(), "html")?;
    let source = String::from_utf8_lossy(data);
    let dom = Html::parse_document(&source);
    let mut b = Builder::new(true);
    // While set, we are inside a subtree that must not contribute text.
    let mut skipping: Option<ego_tree::NodeId> = None;
    for edge in dom.tree.root().traverse() {
        use ego_tree::iter::Edge;
        match edge {
            Edge::Open(node) => {
                if skipping.is_some() {
                    continue;
                }
                match node.value() {
                    Node::Element(el) => {
                        let name = el.name();
                        if matches!(
                            name,
                            "script" | "style" | "noscript" | "template" | "iframe" | "object"
                        ) {
                            skipping = Some(node.id());
                        } else if matches!(name, "h1" | "h2") {
                            b.flush();
                            for d in node.descendants() {
                                if let Node::Text(t) = d.value() {
                                    b.title.push_str(t);
                                }
                            }
                            skipping = Some(node.id());
                        }
                    }
                    Node::Text(t) => {
                        let t = t.trim();
                        if !t.is_empty() {
                            b.body.push_str(t);
                            b.body.push(' ');
                        }
                    }
                    _ => {}
                }
            }
            Edge::Close(node) => {
                if skipping == Some(node.id()) {
                    skipping = None;
                    continue;
                }
                if skipping.is_some() {
                    continue;
                }
                if let Node::Element(el) = node.value()
                    && is_block(el)
                {
                    b.body.push('\n');
                }
            }
        }
    }
    b.finish("html")
}

fn is_block(el: &Element) -> bool {
    matches!(
        el.name(),
        "p" | "h3"
            | "h4"
            | "h5"
            | "h6"
            | "li"
            | "blockquote"
            | "pre"
            | "tr"
            | "div"
            | "section"
            | "article"
    )
}

/// Matches Go's `html.EscapeString`.
fn escape(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '&' => out.push_str("&amp;"),
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            '\'' => out.push_str("&#39;"),
            '"' => out.push_str("&#34;"),
            c => out.push(c),
        }
    }
    out
}

impl Document {
    /// Renders one section as an escaped HTML page.
    pub fn html(&self, index: usize) -> Result<Vec<u8>> {
        let section = self
            .sections
            .get(index)
            .ok_or_else(|| FormatError::new("text section outside document"))?;
        let title = escape(&section.title);
        let mut out = format!("<html><head><title>{title}</title></head><body><h1>{title}</h1>");
        for para in section.text.split("\n\n") {
            let para = para.trim();
            if para.is_empty() {
                continue;
            }
            out.push_str("<p>");
            out.push_str(&escape(para).replace('\n', "<br>"));
            out.push_str("</p>");
        }
        out.push_str("</body></html>");
        Ok(out.into_bytes())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn open_splits_chapters() {
        let content =
            "前言内容第一行。\n\n第二行。\n\n第一章 开始\n正文A\n\n正文B\n第二章 继续\n正文C";
        let doc = open(content.as_bytes()).unwrap();
        assert_eq!(doc.sections.len(), 3, "sections: {:?}", doc.sections);
        assert_eq!(doc.sections[0].title, "正文");
        assert_eq!(doc.sections[1].title, "第一章 开始");
        assert_eq!(doc.sections[2].title, "第二章 继续");
        let page = String::from_utf8(doc.html(1).unwrap()).unwrap();
        assert!(
            page.contains("正文A") && page.contains("正文B"),
            "html: {page}"
        );
        assert!(doc.html(3).is_err(), "served section outside document");
    }

    #[test]
    fn open_escapes_markup() {
        let content = "标题不重要\n<script>alert(1)</script>\n";
        let doc = open(content.as_bytes()).unwrap();
        let page = String::from_utf8(doc.html(0).unwrap()).unwrap();
        assert!(!page.contains("<script>"), "unescaped markup: {page}");
    }

    #[test]
    fn open_rejects_invalid_text() {
        assert!(open(&[0u8; 64]).is_err(), "accepted binary text");
        assert!(open(&[]).is_err(), "accepted empty text");
    }

    #[test]
    fn open_decodes_legacy_encodings() {
        let (gbk, _, _) = GB18030.encode("第一章 开始\n正文内容。");
        let doc = open(&gbk).unwrap();
        assert_eq!(doc.sections[0].title, "第一章 开始");
        assert!(
            doc.sections[0].text.contains("正文内容"),
            "gb18030: {:?}",
            doc.sections
        );

        let mut utf16 = vec![0xFF, 0xFE];
        for unit in "第二段。".encode_utf16() {
            utf16.extend_from_slice(&unit.to_le_bytes());
        }
        let doc = open(&utf16).unwrap();
        assert!(doc.sections[0].text.contains("第二段"), "utf16: {doc:?}");

        let mut binary = vec![0x00, 0x01, 0x02, 0x03];
        binary.extend(std::iter::repeat_n(0u8, 100));
        assert!(open(&binary).is_err(), "accepted binary garbage");
    }

    #[test]
    fn open_markdown_splits_headings() {
        let src = "# 第一章\n\n开篇。\n\n## 小节\n\n内容。\n\n# 第二章\n\n后续。";
        let doc = open_markdown(src.as_bytes()).unwrap();
        assert_eq!(doc.sections.len(), 3, "sections: {:?}", doc.sections);
        assert_eq!(doc.sections[0].title, "第一章");
        assert_eq!(doc.sections[2].title, "第二章");
        assert!(
            doc.sections[1].text.contains("内容"),
            "text: {:?}",
            doc.sections[1].text
        );
    }

    #[test]
    fn open_html_drops_scripts() {
        let src = r#"<html><body><h1>标题一</h1><p>第一段。</p><script>alert(1)</script><h2>标题二</h2><p>第二段。</p></body></html>"#;
        let doc = open_html(src.as_bytes()).unwrap();
        assert_eq!(doc.sections.len(), 2, "sections: {:?}", doc.sections);
        assert_eq!(doc.sections[0].title, "标题一");
        assert!(!doc.sections[0].text.contains("alert"));
        assert!(
            doc.sections[0].text.contains("第一段"),
            "text: {:?}",
            doc.sections[0].text
        );
    }
}
