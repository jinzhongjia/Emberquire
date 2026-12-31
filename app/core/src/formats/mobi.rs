//! MOBI/AZW3 (KF8) reader (port of `internal/formats/mobi`): a PalmDB
//! container with PalmDOC-compressed HTML text records and embedded image
//! records. HUFF/CDIC compression and DRM are rejected.

use std::sync::LazyLock;

use regex::Regex;

use super::error::{FormatError, Result};

pub const MAX_BOOK_BYTES: usize = 200 << 20;
const MAX_RECORDS: usize = 65535;
const MAX_EXPANDED: usize = 512 << 20;
const MAX_RECORD: usize = 64 << 20;

fn bad() -> FormatError {
    FormatError::new("invalid MOBI book")
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Section {
    pub title: String,
    pub html: String,
}

#[derive(Debug, Clone, Copy)]
struct Record {
    offset: usize,
    length: usize,
}

#[derive(Debug)]
pub struct Document {
    pub title: String,
    pub author: String,
    pub sections: Vec<Section>,
    cover: Vec<u8>,
    cover_ext: &'static str,
    /// Record index of image recindex 1, if the book has images.
    image_base: Option<usize>,
    records: Vec<Record>,
}

fn be16(b: &[u8], at: usize) -> u16 {
    u16::from_be_bytes([b[at], b[at + 1]])
}
fn be32(b: &[u8], at: usize) -> u32 {
    u32::from_be_bytes([b[at], b[at + 1], b[at + 2], b[at + 3]])
}

fn read_record(data: &[u8], rec: Record) -> Result<&[u8]> {
    if rec.length > MAX_RECORD {
        return Err(bad());
    }
    data.get(rec.offset..rec.offset + rec.length)
        .ok_or_else(bad)
}

/// Opens a book held fully in memory.
pub fn open(data: &[u8]) -> Result<Document> {
    let size = data.len();
    if !(78 + 16..=MAX_BOOK_BYTES).contains(&size) {
        return Err(bad());
    }
    let header = &data[..78];
    let count = be16(header, 76) as usize;
    if !(2..=MAX_RECORDS).contains(&count) {
        return Err(bad());
    }
    let table = data.get(78..78 + 8 * count).ok_or_else(bad)?;
    let mut records = vec![
        Record {
            offset: 0,
            length: 0
        };
        count
    ];
    for i in 0..count {
        let offset = be32(table, i * 8) as usize;
        if offset < 78 + 8 * count || offset >= size {
            return Err(bad());
        }
        records[i].offset = offset;
        if i > 0 {
            if offset <= records[i - 1].offset {
                return Err(bad());
            }
            records[i - 1].length = offset - records[i - 1].offset;
        }
    }
    records[count - 1].length = size - records[count - 1].offset;

    let first = read_record(data, records[0]).map_err(|_| bad())?;
    if first.len() < 256 {
        return Err(bad());
    }
    let compression = be16(first, 0);
    if compression != 1 && compression != 2 {
        return Err(FormatError::new(
            "unsupported MOBI compression (HUFF/CDIC not supported)",
        ));
    }
    if be16(first, 12) != 0 {
        return Err(FormatError::new(
            "DRM-encrypted MOBI books are not supported",
        ));
    }
    let text_length = be32(first, 4) as usize;
    let text_records = be16(first, 8) as usize;
    if text_records == 0 || 1 + text_records > records.len() {
        return Err(bad());
    }
    if &first[16..20] != b"MOBI" {
        return Err(bad());
    }
    let mobi_length = be32(first, 20) as usize;
    if mobi_length < 116 || 16 + mobi_length > first.len() {
        return Err(bad());
    }
    let encoding = be32(first, 28);
    if encoding != 65001 && encoding != 1252 {
        return Err(FormatError::new(format!(
            "unsupported MOBI text encoding {encoding}"
        )));
    }

    let mut doc = Document {
        title: String::new(),
        author: String::new(),
        sections: Vec::new(),
        cover: Vec::new(),
        cover_ext: "",
        image_base: None,
        records,
    };
    let mut full_name = String::new();
    let (name_offset, name_length) = (be32(first, 84) as usize, be32(first, 88) as usize);
    if name_offset > 0
        && let Some(end) = name_offset.checked_add(name_length)
        && end <= first.len()
    {
        full_name = String::from_utf8_lossy(&first[name_offset..end]).into_owned();
    }
    let image_base = be32(first, 108) as i32;
    if image_base >= 0 && (image_base as usize) < doc.records.len() {
        doc.image_base = Some(image_base as usize);
    }
    if be32(first, 128) & (1 << 6) != 0 {
        doc.read_exth(&first[16 + mobi_length..]);
    }
    if doc.title.is_empty() {
        doc.title = full_name.trim_matches('\0').trim().to_owned();
    }
    if doc.title.is_empty() {
        doc.title = String::from_utf8_lossy(&header[..32])
            .trim_matches(['\0', ' '])
            .to_owned();
    }
    // Extra-data flags live at 0xF0 of record 0, only in headers long
    // enough to carry them.
    let extra_flags = if mobi_length >= 228 {
        be32(first, 240) & 0xFFFF
    } else {
        0
    };
    let body = text(
        data,
        &doc.records[1..1 + text_records],
        compression,
        text_length,
        extra_flags,
    )?;
    let body = rewrite_images(&body);
    doc.sections = split_sections(&body);
    if doc.sections.is_empty() {
        return Err(FormatError::new("MOBI book has no readable text"));
    }
    doc.load_cover(data);
    Ok(doc)
}

impl Document {
    fn read_exth(&mut self, data: &[u8]) {
        if data.len() < 12 || &data[..4] != b"EXTH" {
            return;
        }
        let count = be32(data, 8) as usize;
        let mut data = &data[12..];
        for _ in 0..count {
            if data.len() < 8 {
                break;
            }
            let (kind, length) = (be32(data, 0), be32(data, 4) as usize);
            if length < 8 || length > data.len() {
                return;
            }
            let value = String::from_utf8_lossy(&data[8..length]);
            let value = value.trim_matches('\0').trim().to_owned();
            match kind {
                100 => self.author = value,
                503 if self.title.is_empty() => self.title = value,
                _ => {}
            }
            data = &data[length..];
        }
    }

    fn load_cover(&mut self, data: &[u8]) {
        let Some(base) = self.image_base else { return };
        let Ok(rec) = read_record(data, self.records[base]) else {
            return;
        };
        let ext = image_ext(rec);
        if !ext.is_empty() {
            self.cover = rec.to_vec();
            self.cover_ext = ext;
        }
    }

    /// Returns the bytes and extension of image record `n` (1-based
    /// recindex), reading it from the original file bytes.
    pub fn image(&self, data: &[u8], n: usize) -> Result<(Vec<u8>, &'static str)> {
        let base = self
            .image_base
            .filter(|base| {
                n >= 1
                    && base
                        .checked_add(n - 1)
                        .is_some_and(|i| i < self.records.len())
            })
            .ok_or_else(|| FormatError::new("image outside MOBI records"))?;
        let rec = read_record(data, self.records[base + n - 1]).map_err(|_| bad())?;
        match image_ext(rec) {
            "" => Err(FormatError::new("MOBI record is not a supported image")),
            ext => Ok((rec.to_vec(), ext)),
        }
    }

    /// The embedded cover image and its extension (empty when absent).
    pub fn cover(&self) -> (&[u8], &str) {
        (&self.cover, self.cover_ext)
    }

    /// Visible text of a section, for indexing.
    pub fn text(&self, index: usize) -> String {
        let Some(section) = self.sections.get(index) else {
            return String::new();
        };
        let stripped = TAGS.replace_all(&section.html, " ");
        let decoded = html_escape::decode_html_entities(&stripped);
        decoded.split_whitespace().collect::<Vec<_>>().join(" ")
    }
}

fn text(
    data: &[u8],
    records: &[Record],
    compression: u16,
    text_length: usize,
    extra_flags: u32,
) -> Result<String> {
    let mut out: Vec<u8> = Vec::new();
    for rec in records {
        if out.len() > MAX_EXPANDED {
            return Err(FormatError::new("MOBI text exceeds expansion limit"));
        }
        let raw = read_record(data, *rec).map_err(|_| bad())?;
        let raw = trim_trailing(raw, extra_flags);
        if compression == 2 {
            out.extend_from_slice(&decompress(raw)?);
        } else {
            out.extend_from_slice(raw);
        }
    }
    if out.len() > text_length.saturating_add(1 << 20) {
        out.truncate(text_length);
    }
    Ok(to_valid_utf8(&out))
}

/// Drops invalid UTF-8 sequences (Go's `strings.ToValidUTF8(s, "")`).
fn to_valid_utf8(bytes: &[u8]) -> String {
    let mut out = String::with_capacity(bytes.len());
    for chunk in bytes.utf8_chunks() {
        out.push_str(chunk.valid());
    }
    out
}

/// Size of one trailing entry: a backward variable-length integer whose
/// value includes its own bytes (the last byte carries the stop bit).
fn trailing_entry_size(data: &[u8]) -> usize {
    let (mut size, mut shift) = (0usize, 0);
    for &byte in data.iter().rev().take(4) {
        size |= ((byte & 0x7F) as usize) << shift;
        shift += 7;
        if byte & 0x80 != 0 {
            break;
        }
    }
    size
}

/// Removes the trailing entries every text record carries: bit 0 of the
/// MOBI header's extra-data flags marks the multibyte-overlap bytes, each
/// higher bit one more backward-sized entry.
///
/// The Go version guessed these from the record's last bytes, which cut
/// real text whenever a record happened to end in a byte with low bits
/// set; reading the flags from the header is what the format specifies.
fn trim_trailing(data: &[u8], flags: u32) -> &[u8] {
    let mut len = data.len();
    for bit in 1..16 {
        if flags & (1 << bit) != 0 {
            len = len.saturating_sub(trailing_entry_size(&data[..len]));
        }
    }
    if flags & 1 != 0 && len > 0 {
        len = len.saturating_sub((data[len - 1] & 3) as usize + 1);
    }
    &data[..len]
}

/// Inflates one PalmDOC LZ77 record.
fn decompress(src: &[u8]) -> Result<Vec<u8>> {
    let mut out: Vec<u8> = Vec::with_capacity(src.len() * 4);
    let mut i = 0;
    while i < src.len() {
        let c = src[i];
        i += 1;
        match c {
            0xC0..=0xFF => {
                out.push(b' ');
                out.push(c & 0x7F);
            }
            0x80..=0xBF => {
                let c2 = *src
                    .get(i)
                    .ok_or_else(|| FormatError::new("truncated PalmDOC stream"))?;
                i += 1;
                let distance = (((c & 0x3F) as usize) << 8 | c2 as usize) >> 3;
                let length = (c2 & 0x07) as usize + 3;
                if distance == 0 || distance > out.len() {
                    return Err(FormatError::new("corrupt PalmDOC back reference"));
                }
                for _ in 0..length {
                    out.push(out[out.len() - distance]);
                }
            }
            0x09..=0x7F => out.push(c),
            n => {
                let n = n as usize;
                if i + n > src.len() {
                    return Err(FormatError::new("truncated PalmDOC literal"));
                }
                out.extend_from_slice(&src[i..i + n]);
                i += n;
            }
        }
    }
    Ok(out)
}

static PAGEBREAK: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"(?i)<mbp:pagebreak[ \t\n\x0c\r]*/?>").unwrap());
static H_TAG: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"(?i)<h[1-3][^>]*>(.*?)</h[1-3]>").unwrap());
static TAGS: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"<[^>]*>").unwrap());
static REC_INDEX: LazyLock<Regex> = LazyLock::new(|| {
    Regex::new(r#"(?i)<img(?-u:\b)[^>]*(?-u:\b)recindex="?([0-9]+)"?[^>]*>"#).unwrap()
});

fn rewrite_images(body: &str) -> String {
    REC_INDEX
        .replace_all(body, r#"<img src="mobi-image:${1}" alt="">"#)
        .into_owned()
}

fn split_sections(body: &str) -> Vec<Section> {
    let mut parts: Vec<&str> = PAGEBREAK.split(body).collect();
    if parts.len() < 2 {
        parts = vec![body];
    }
    let mut sections = Vec::with_capacity(parts.len());
    for part in parts {
        let part = part.trim();
        if TAGS.replace_all(part, "").is_empty() && !part.contains("mobi-image:") {
            continue;
        }
        let mut title = String::new();
        if let Some(m) = H_TAG.captures(part) {
            let stripped = TAGS.replace_all(&m[1], "");
            title = html_escape::decode_html_entities(&stripped)
                .trim()
                .to_owned();
        }
        if title.is_empty() {
            title = format!("第 {} 节", sections.len() + 1);
        }
        sections.push(Section {
            title,
            html: part.to_owned(),
        });
    }
    sections
}

fn image_ext(data: &[u8]) -> &'static str {
    if data.len() >= 3 && data[..3] == [0xFF, 0xD8, 0xFF] {
        "jpg"
    } else if data.starts_with(b"\x89PNG\r\n\x1a\n") {
        "png"
    } else if data.starts_with(b"GIF87a") || data.starts_with(b"GIF89a") {
        "gif"
    } else {
        ""
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn build_mobi(name: &str, author: &str, body: &str, image: &[u8]) -> Vec<u8> {
        let record_count = if image.is_empty() { 2 } else { 3 };
        let mut exth = Vec::new();
        exth.extend_from_slice(b"EXTH");
        exth.extend_from_slice(&((12 + 8 + author.len()) as u32).to_be_bytes());
        exth.extend_from_slice(&1u32.to_be_bytes());
        exth.extend_from_slice(&100u32.to_be_bytes());
        exth.extend_from_slice(&((8 + author.len()) as u32).to_be_bytes());
        exth.extend_from_slice(author.as_bytes());

        let mobi_len = 232usize;
        let mut header = vec![0u8; 16 + mobi_len + exth.len() + 64];
        let put16 =
            |h: &mut Vec<u8>, at: usize, v: u16| h[at..at + 2].copy_from_slice(&v.to_be_bytes());
        let put32 =
            |h: &mut Vec<u8>, at: usize, v: u32| h[at..at + 4].copy_from_slice(&v.to_be_bytes());
        put16(&mut header, 0, 1); // no compression
        put32(&mut header, 4, body.len() as u32);
        put16(&mut header, 8, 1); // one text record
        put16(&mut header, 10, 4096);
        header[16..20].copy_from_slice(b"MOBI");
        put32(&mut header, 20, mobi_len as u32);
        put32(&mut header, 28, 65001);
        put32(&mut header, 80, 2); // first non-book record
        header[16 + mobi_len..16 + mobi_len + exth.len()].copy_from_slice(&exth);
        let name_offset = 16 + mobi_len + exth.len() + 16;
        header[name_offset..name_offset + name.len()].copy_from_slice(name.as_bytes());
        put32(&mut header, 84, name_offset as u32);
        put32(&mut header, 88, name.len() as u32);
        put32(&mut header, 108, (record_count - 1) as u32);
        put32(&mut header, 128, 1 << 6);
        put32(&mut header, 240, 1); // extra-data flags: multibyte overlap
        header.truncate(name_offset + name.len());

        let mut records: Vec<Vec<u8>> = vec![header, [body.as_bytes(), &[0]].concat()];
        if !image.is_empty() {
            records.push(image.to_vec());
        }
        let mut out = vec![0u8; 78 + 8 * records.len()];
        out[..name.len().min(32)].copy_from_slice(&name.as_bytes()[..name.len().min(32)]);
        out[76..78].copy_from_slice(&(records.len() as u16).to_be_bytes());
        let mut offset = out.len();
        for (i, rec) in records.iter().enumerate() {
            out[78 + i * 8..78 + i * 8 + 4].copy_from_slice(&(offset as u32).to_be_bytes());
            offset += rec.len();
        }
        for rec in &records {
            out.extend_from_slice(rec);
        }
        out
    }

    const PNG: &[u8] = &[
        0x89, b'P', b'N', b'G', b'\r', b'\n', 0x1a, b'\n', 1, 2, 3, 4,
    ];

    #[test]
    fn opens_book_with_metadata_sections_and_images() {
        let body = r#"<html><body><h1>第一章 启程</h1><p>正文内容。</p><img recindex="1"><mbp:pagebreak/><h1>第二章 深入</h1><p>第二章文字。</p></body></html>"#;
        let data = build_mobi("MOBI 样书", "作者甲", body, PNG);
        let doc = open(&data).unwrap();
        assert_eq!(
            (doc.title.as_str(), doc.author.as_str()),
            ("MOBI 样书", "作者甲")
        );
        assert_eq!(doc.sections.len(), 2, "sections: {:?}", doc.sections);
        assert_eq!(doc.sections[0].title, "第一章 启程");
        assert_eq!(doc.sections[1].title, "第二章 深入");
        assert!(
            doc.sections[0].html.contains(r#"src="mobi-image:1""#),
            "image not rewritten: {}",
            doc.sections[0].html
        );
        assert!(
            doc.text(1).contains("第二章文字"),
            "text: {:?}",
            doc.text(1)
        );
        let (cover, ext) = doc.cover();
        assert_eq!((ext, cover), ("png", PNG));
        let (img, ext) = doc.image(&data, 1).unwrap();
        assert_eq!((ext, img.as_slice()), ("png", PNG));
        assert!(doc.image(&data, 9).is_err(), "served image outside records");
    }

    #[test]
    fn decompresses_palmdoc_lz77() {
        // "abc" + back reference distance 3 length 3 => "abcabc", then 0xC0|'X' => " X"
        let src = [b'a', b'b', b'c', 0x80, 3 << 3, 0xC0 | b'X'];
        assert_eq!(decompress(&src).unwrap(), b"abcabc X");
    }

    #[test]
    fn decompress_rejects_corrupt_streams() {
        assert!(decompress(&[0x80]).is_err(), "truncated back reference");
        assert!(decompress(&[0x80, 8]).is_err(), "reference before start");
        assert!(decompress(&[3, b'a']).is_err(), "truncated literal");
    }

    #[test]
    fn reads_lz77_compressed_text_records() {
        // Build a book whose single text record is PalmDOC-compressed.
        let body = "<p>abcabcabc</p>";
        let mut data = build_mobi("x", "", body, &[]);
        let rec0 = be32(&data, 78) as usize;
        let rec1 = be32(&data, 78 + 8) as usize;
        data[rec0..rec0 + 2].copy_from_slice(&2u16.to_be_bytes());
        // literal "<p>abc" (6 bytes), back ref dist 3 len 6 -> needs len<=10; use two refs, then literal "</p>"
        let mut comp = vec![6, b'<', b'p', b'>', b'a', b'b', b'c'];
        comp.extend_from_slice(&[0x80, (3 << 3) | 3]); // dist 3, len 6 => abcabc
        comp.extend_from_slice(&[4, b'<', b'/', b'p', b'>']);
        comp.push(0); // trailing multibyte-overlap count
        data.truncate(rec1);
        data.extend_from_slice(&comp);
        // Declare the real expanded length so the text is not truncated.
        data[rec0 + 4..rec0 + 8].copy_from_slice(&(body.len() as u32).to_be_bytes());
        let doc = open(&data).unwrap();
        assert!(doc.text(0).contains("abcabcabc"), "text: {:?}", doc.text(0));
    }

    #[test]
    fn trims_trailing_entries_by_header_flags() {
        // Layout: text, multibyte-overlap bytes (the last one counts them), then one
        // 3-byte entry whose backward varint (0x83: value 3, stop bit) ends the record.
        let rec = [b'a', b'b', b'c', b'y', 0x01, b'e', b'e', 0x83];
        assert_eq!(trim_trailing(&rec, 0b11), b"abc");
        // Without flags nothing is cut, even when the last byte has low bits set.
        assert_eq!(trim_trailing(&rec, 0), &rec);
    }

    #[test]
    fn rejects_bad_books() {
        assert!(open(b"not a book").is_err(), "accepted tiny file");
        let mut data = build_mobi("x", "", "body", &[]);
        let off = be32(&data, 78) as usize;
        data[off + 16..off + 20].copy_from_slice(b"FAKE");
        assert!(open(&data).is_err(), "accepted non-MOBI record zero");

        let mut data = build_mobi("x", "", "body", &[]);
        data[off + 12..off + 14].copy_from_slice(&1u16.to_be_bytes()); // encryption type
        let err = open(&data).unwrap_err();
        assert!(err.0.contains("DRM"), "accepted DRM-encrypted book: {err}");

        let mut data = build_mobi("x", "", "body", &[]);
        data[off..off + 2].copy_from_slice(&17480u16.to_be_bytes()); // HUFF/CDIC
        let err = open(&data).unwrap_err();
        assert!(err.0.contains("HUFF"), "accepted HUFF/CDIC book: {err}");
    }

    /// Port of Go's FuzzOpen: arbitrary mutations of a valid book must
    /// never panic, and every accessor must stay in bounds.
    #[test]
    fn mutated_books_never_panic() {
        let seed = build_mobi("x", "y", "<p>body</p>", PNG);
        let mut state = 0x2545F4914F6CDD1Du64;
        let mut next = move || {
            state ^= state << 13;
            state ^= state >> 7;
            state ^= state << 17;
            state
        };
        for round in 0..4000 {
            let mut data = seed.clone();
            for _ in 0..1 + round % 4 {
                let at = (next() as usize) % data.len();
                data[at] = next() as u8;
            }
            if round % 7 == 0 {
                data.truncate((next() as usize) % data.len());
            }
            if let Ok(doc) = open(&data) {
                for i in 0..doc.sections.len() {
                    doc.text(i);
                }
                for i in 0..doc.records.len() + 2 {
                    let _ = doc.image(&data, i);
                }
            }
        }
    }
}
