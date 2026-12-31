//! FictionBook (.fb2) reader (port of `internal/formats/fb2`): parses the
//! single XML document into plain-text sections that render through the
//! text pipeline. Binary elements (covers) are skipped, not embedded.

use quick_xml::{
    Reader,
    events::{BytesStart, Event},
};

use super::{
    error::{FormatError, Result},
    text::{self, Section},
};

const MAX_FB2_BYTES: usize = 64 << 20;
const MAX_SECTIONS: usize = 4000;

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Document {
    pub title: String,
    pub author: String,
    pub sections: Vec<Section>,
}

#[derive(Default)]
struct State {
    doc_title: String,
    doc_author: String,
    sections: Vec<Section>,
    cur: String,
    cur_title: String,
    meta_field: &'static str,
    author_part: &'static str,
    first_name: String,
    last_name: String,
    in_body: bool,
    in_section: bool,
    in_title: bool,
    in_para: u32,
    saw_book: bool,
}

fn local(start: &BytesStart<'_>) -> String {
    start.local_name().as_ref().to_owned()
}

impl State {
    fn flush(&mut self) {
        let body = self.cur.trim().to_owned();
        self.cur.clear();
        let name = self.cur_title.trim().to_owned();
        self.cur_title.clear();
        if body.is_empty() {
            return;
        }
        if self.sections.len() >= MAX_SECTIONS {
            let last = self.sections.last_mut().unwrap();
            last.text.push_str("\n\n");
            last.text.push_str(&body);
            return;
        }
        let title = if name.is_empty() {
            "正文".to_owned()
        } else {
            name
        };
        self.sections.push(Section { title, text: body });
    }

    fn start(&mut self, name: &str) {
        match name {
            "FictionBook" => self.saw_book = true,
            "book-title" => self.meta_field = "title",
            "first-name" => self.author_part = "first-name",
            "last-name" => self.author_part = "last-name",
            "nickname" => self.author_part = "nickname",
            "author" => {
                self.first_name.clear();
                self.last_name.clear();
            }
            "body" => self.in_body = true,
            "section" if self.in_body => self.in_section = true,
            "title" if self.in_section => self.in_title = true,
            "p" | "v" | "subtitle" => self.in_para += 1,
            "empty-line" if self.in_section && !self.in_title => self.cur.push_str("\n\n"),
            _ => {}
        }
    }

    fn end(&mut self, name: &str) {
        match name {
            "book-title" => self.meta_field = "",
            "first-name" | "last-name" | "nickname" => self.author_part = "",
            "author" => {
                self.doc_author = format!("{} {}", self.first_name.trim(), self.last_name.trim())
                    .trim()
                    .to_owned();
            }
            "body" => self.in_body = false,
            "section" if self.in_section => {
                self.flush();
                self.in_section = false;
            }
            "title" => self.in_title = false,
            "p" | "v" | "subtitle" if self.in_para > 0 => {
                self.in_para -= 1;
                if self.in_section && !self.in_title {
                    self.cur.push('\n');
                }
            }
            _ => {}
        }
    }

    /// Handles one run of character data between two markup events.
    fn chars(&mut self, raw: &str) {
        let data = raw.trim();
        if data.is_empty() {
            return;
        }
        if self.meta_field == "title" {
            self.doc_title = data.to_owned();
        } else if self.author_part == "first-name" {
            self.first_name.push_str(data);
        } else if self.author_part == "last-name" {
            self.last_name.push_str(data);
        } else if self.author_part == "nickname" && self.doc_author.is_empty() {
            self.doc_author = data.to_owned();
        } else if self.in_title && self.in_section {
            if !self.cur_title.is_empty() {
                self.cur_title.push(' ');
            }
            self.cur_title.push_str(data);
        } else if self.in_section && self.in_para > 0 {
            if !self.cur.is_empty() {
                self.cur.push(' ');
            }
            self.cur.push_str(data);
        }
    }
}

fn invalid(err: impl std::fmt::Display) -> FormatError {
    FormatError::new(format!("invalid FB2: {err}"))
}

/// The encoding named by `encoding="..."` in an XML declaration near the
/// start of the document.
fn declared_encoding(head: &[u8]) -> Option<&'static encoding_rs::Encoding> {
    let start = head.windows(5).position(|w| w == b"<?xml")?;
    let end = start + head[start..].windows(2).position(|w| w == b"?>")?;
    let decl = &head[start..end];
    let at = decl
        .windows(8)
        .position(|w| w.eq_ignore_ascii_case(b"encoding"))?;
    let rest = &decl[at + 8..];
    let eq = rest.iter().position(|&b| b == b'=')?;
    let rest = &rest[eq + 1..];
    let quote_at = rest.iter().position(|&b| b == b'"' || b == b'\'')?;
    let quote = rest[quote_at];
    let rest = &rest[quote_at + 1..];
    let close = rest.iter().position(|&b| b == quote)?;
    encoding_rs::Encoding::for_label(rest[..close].trim_ascii())
}

/// Decodes the whole document to UTF-8 before parsing, like Go's XML
/// decoder does with a charset reader. Doing this before quick-xml sees the
/// bytes avoids decoding an early 64-byte prefix as UTF-8 before the XML
/// declaration's encoding is known.
fn decode_xml(data: &[u8]) -> Result<String> {
    if data.starts_with(&[0xFF, 0xFE]) {
        return Ok(encoding_rs::UTF_16LE.decode(data).0.into_owned());
    }
    if data.starts_with(&[0xFE, 0xFF]) {
        return Ok(encoding_rs::UTF_16BE.decode(data).0.into_owned());
    }
    if data.starts_with(&[0xEF, 0xBB, 0xBF]) {
        return Ok(encoding_rs::UTF_8.decode(data).0.into_owned());
    }
    let head = &data[..data.len().min(512)];
    if let Some(encoding) = declared_encoding(head)
        && encoding != encoding_rs::UTF_8
    {
        return Ok(encoding.decode(data).0.into_owned());
    }
    let (text, _, had_errors) = encoding_rs::UTF_8.decode(data);
    if had_errors {
        return Err(invalid("cannot decode input"));
    }
    Ok(text.into_owned())
}

/// Parses a FictionBook file into sections plus title/author metadata,
/// bounded by the same size caps as plain text. Legacy encodings declared
/// in the XML prolog (windows-1251 is common) are decoded.
pub fn open(data: &[u8]) -> Result<Document> {
    if data.is_empty() || data.len() > MAX_FB2_BYTES {
        return Err(FormatError::new("fb2 size outside supported range"));
    }
    let text = decode_xml(data)?;
    let mut reader = Reader::from_str(&text);
    reader.config_mut().check_end_names = true;
    let mut st = State::default();
    // Text arrives in pieces (text, entity references, CDATA); the Go
    // decoder delivered one CharData token per run, so reassemble it.
    let mut pending = String::new();
    let mut depth = 0usize;
    loop {
        let event = reader.read_event().map_err(invalid)?;
        let is_text = matches!(
            event,
            Event::Text(_) | Event::CData(_) | Event::GeneralRef(_)
        );
        if !is_text && !pending.is_empty() {
            st.chars(&std::mem::take(&mut pending));
        }
        match event {
            Event::Start(e) => {
                depth += 1;
                st.start(&local(&e));
            }
            Event::Empty(e) => {
                let name = local(&e);
                st.start(&name);
                st.end(&name);
            }
            Event::End(e) => {
                depth = depth.saturating_sub(1);
                st.end(e.local_name().as_ref());
            }
            Event::Text(t) => pending.push_str(&t.xml10_content()),
            Event::CData(t) => pending.push_str(&t),
            Event::GeneralRef(r) => {
                let name = r.as_ref().to_owned();
                if let Some(c) = r.resolve_char_ref().map_err(invalid)? {
                    pending.push(c);
                } else if let Some(text) = quick_xml::escape::resolve_predefined_entity(&name) {
                    pending.push_str(text);
                } else {
                    return Err(invalid(format!("unknown entity &{name};")));
                }
            }
            Event::Eof => break,
            _ => {}
        }
    }
    if depth != 0 {
        return Err(invalid("unexpected EOF"));
    }
    if !st.saw_book {
        return Err(FormatError::new("not a FictionBook document"));
    }
    st.flush();
    if st.sections.is_empty() {
        return Err(FormatError::new("fb2 has no readable sections"));
    }
    Ok(Document {
        title: st.doc_title,
        author: st.doc_author,
        sections: st.sections,
    })
}

impl Document {
    /// Renders one section like [`text::Document::html`] does.
    pub fn html(&self, index: usize) -> Result<Vec<u8>> {
        text::Document {
            sections: self.sections.clone(),
        }
        .html(index)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const SAMPLE: &str = r#"<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
 <description><title-info>
  <author><first-name>张三</first-name><last-name>四</last-name></author>
  <book-title>样书</book-title>
 </title-info></description>
 <body>
  <section><title><p>第一章</p></title><p>开篇第一段。</p><p>第二段。</p></section>
  <section><title><p>第二章</p></title><p>后续内容。</p></section>
 </body>
</FictionBook>"#;

    #[test]
    fn opens_metadata_and_sections() {
        let doc = open(SAMPLE.as_bytes()).unwrap();
        assert_eq!(
            (doc.title.as_str(), doc.author.as_str()),
            ("样书", "张三 四")
        );
        assert_eq!(doc.sections.len(), 2, "sections: {:?}", doc.sections);
        assert_eq!(doc.sections[0].title, "第一章");
        assert!(
            doc.sections[0].text.contains("第二段"),
            "text: {:?}",
            doc.sections[0].text
        );
        let page = String::from_utf8(doc.html(1).unwrap()).unwrap();
        assert!(page.contains("后续内容"));
    }

    #[test]
    fn rejects_non_fb2() {
        assert!(
            open(b"<html>no</html>").is_err(),
            "accepted non-FictionBook"
        );
        assert!(
            open(b"<FictionBook><body/></FictionBook>").is_err(),
            "accepted empty book"
        );
        assert!(open(b"").is_err());
    }

    #[test]
    fn keeps_entities_inside_a_paragraph() {
        let src = SAMPLE.replace("开篇第一段。", "A &amp; B &lt;c&gt; &#x4E2D;");
        let doc = open(src.as_bytes()).unwrap();
        assert!(
            doc.sections[0].text.contains("A & B <c> 中"),
            "text: {:?}",
            doc.sections[0].text
        );
    }

    #[test]
    fn decodes_declared_legacy_encoding() {
        let xml = "<?xml version=\"1.0\" encoding=\"windows-1251\"?><FictionBook><body><section><title><p>Глава</p></title><p>Текст.</p></section></body></FictionBook>";
        let (bytes, _, _) = encoding_rs::WINDOWS_1251.encode(xml);
        let doc = open(&bytes).unwrap();
        assert_eq!(doc.sections[0].title, "Глава");
        assert_eq!(doc.sections[0].text, "Текст.");
    }

    #[test]
    fn decodes_legacy_encoding_with_non_ascii_in_first_block() {
        // The first non-ASCII byte (the Cyrillic name) sits inside the
        // first 64 bytes, where a streaming decoder would already have
        // committed to UTF-8 before seeing the XML declaration.
        let xml = "<?xml version=\"1.0\" encoding=\"cp1251\"?><FictionBook><body><p>Привет мир</p></body></FictionBook>";
        let (bytes, _, _) = encoding_rs::WINDOWS_1251.encode(xml);
        assert!(
            bytes[..64].iter().any(|&b| b >= 0x80),
            "fixture must contain non-ASCII bytes in its first 64 bytes"
        );
        assert_eq!(
            open(&bytes).unwrap_err().0,
            "fb2 has no readable sections",
            "decoding or XML parsing failed"
        );
    }

    #[test]
    fn decodes_utf16be_bom_with_declaration() {
        let src = SAMPLE.replacen("encoding=\"utf-8\"", "encoding=\"UTF-16\"", 1);
        let mut bytes = vec![0xFE, 0xFF];
        for unit in src.encode_utf16() {
            bytes.extend_from_slice(&unit.to_be_bytes());
        }
        let doc = open(&bytes).unwrap();
        assert_eq!(doc.title, "样书");
        assert_eq!(doc.sections.len(), 2);
    }

    #[test]
    fn late_xml_declaration_is_rejected_or_ignored_without_panicking() {
        let src = format!("{SAMPLE}\n<?xml version=\"1.0\" encoding=\"windows-1251\"?>");
        match open(src.as_bytes()) {
            Ok(doc) => assert_eq!(doc.sections.len(), 2),
            Err(err) => assert!(err.0.starts_with("invalid FB2"), "{err}"),
        }
    }

    #[test]
    fn rejects_truncated_xml() {
        let cut = &SAMPLE[..SAMPLE.len() - 20];
        assert!(open(cut.as_bytes()).is_err(), "accepted truncated document");
    }

    /// Port of Go's FuzzOpen: mutated input must never panic.
    #[test]
    fn mutated_input_never_panics() {
        let mut state = 0x9E3779B97F4A7C15u64;
        let mut next = move || {
            state ^= state << 13;
            state ^= state >> 7;
            state ^= state << 17;
            state
        };
        for round in 0..2000 {
            let mut data = SAMPLE.as_bytes().to_vec();
            for _ in 0..1 + round % 3 {
                let at = (next() as usize) % data.len();
                data[at] = next() as u8;
            }
            let _ = open(&data);
        }
        let _ = open(b"<FictionBook/>");
    }
}
