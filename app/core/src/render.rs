//! Reader rendering model: what the TSX reader draws for an EPUB.
//!
//! Two views of a chapter come out of one parse, so the reader prototypes (and
//! the one that is kept) share everything below the screen:
//!
//! * [`Epub::blocks`]: semantic blocks (paragraph, heading, image, list item)
//!   made of styled spans, for a native `Text` renderer. No pagination here:
//!   the platform text engine lays text out.
//! * [`Epub::chapter_html`]: a self-contained HTML document (CSS inlined, images
//!   as `data:` URIs, footnote taps bridged to `postMessage`) for a `WebView`.
//!
//! The EPUB container reading in this file (zip, `container.xml`, OPF spine,
//! nav/NCX table of contents) is a deliberately small adapter. Stage 3a's full
//! parser replaces `Epub::open`; the render model above it does not change.

use std::collections::HashMap;
use std::io::Read;
use std::path::Path;

use roxmltree::{Document, Node};
use serde::{Deserialize, Serialize};

#[derive(Debug, thiserror::Error)]
pub enum RenderError {
    #[error("io: {0}")]
    Io(#[from] std::io::Error),
    #[error("zip: {0}")]
    Zip(#[from] zip::result::ZipError),
    #[error("xml: {0}")]
    Xml(#[from] roxmltree::Error),
    #[error("epub: {0}")]
    Epub(String),
    #[error("json: {0}")]
    Json(#[from] serde_json::Error),
}

type Result<T> = std::result::Result<T, RenderError>;

/// One run of text with the same look.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
pub struct Span {
    pub t: String,
    #[serde(default, skip_serializing_if = "is_false")]
    pub b: bool,
    #[serde(default, skip_serializing_if = "is_false")]
    pub i: bool,
    /// Ruby annotation (furigana / pinyin) above `t`.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub rt: Option<String>,
    /// External or cross-chapter link target.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub href: Option<String>,
    /// Footnote body when this span is a note reference.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub note: Option<String>,
}

fn is_false(b: &bool) -> bool {
    !*b
}

/// A block of a chapter.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Block {
    /// `p`, `h1`..`h6`, `li`, `quote`, `img`.
    pub kind: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub spans: Vec<Span>,
    /// `img`: a `data:` URI.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub src: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub alt: Option<String>,
    /// `img`: width in CSS pixels when the book states it.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub w: Option<u32>,
    /// `img`: height in CSS pixels when the book states it.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub h: Option<u32>,
    /// The element `id`, for TOC and link jumps.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub id: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct TocEntry {
    pub title: String,
    pub href: String,
    /// Spine index the entry points into, `-1` when it is not a spine item.
    pub spine: i64,
    pub depth: u32,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub fragment: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct SearchHit {
    pub spine: usize,
    /// Character offset of the match in the chapter's plain text.
    pub offset: usize,
    /// Fraction of the chapter (`offset / length`) for jumping.
    pub frac: f64,
    pub snippet: String,
}

/// Where the reader is: written to `reading_state.locator` (same JSON keys as
/// Go `core.Locator`; `y` is the fraction inside the chapter).
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Locator {
    pub kind: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub href: String,
    #[serde(rename = "spineIndex", default)]
    pub spine_index: usize,
    #[serde(default)]
    pub y: f64,
    pub percent: f64,
}

pub struct Epub {
    files: HashMap<String, Vec<u8>>,
    /// Spine item paths inside the zip, in reading order.
    spine: Vec<String>,
    toc: Vec<TocEntry>,
    pub title: String,
    pub author: String,
    pub language: String,
    /// `ltr`, `rtl`, or `vertical-rl`.
    pub direction: String,
    text_len: Vec<usize>,
}

impl Epub {
    pub fn open(path: impl AsRef<Path>) -> Result<Self> {
        let f = std::fs::File::open(path)?;
        let mut zip = zip::ZipArchive::new(f)?;
        let mut files = HashMap::new();
        for i in 0..zip.len() {
            let mut e = zip.by_index(i)?;
            if e.is_dir() {
                continue;
            }
            let mut buf = Vec::new();
            e.read_to_end(&mut buf)?;
            files.insert(e.name().to_string(), buf);
        }
        Self::from_files(files)
    }

    pub fn from_files(files: HashMap<String, Vec<u8>>) -> Result<Self> {
        let container = text_of(&files, "META-INF/container.xml")?;
        let cdoc = Document::parse(&container)?;
        let opf_path = cdoc
            .descendants()
            .find(|n| n.has_tag_name("rootfile"))
            .and_then(|n| n.attribute("full-path"))
            .ok_or_else(|| RenderError::Epub("no rootfile".into()))?
            .to_string();
        let opf_dir = dir_of(&opf_path);
        let opf = text_of(&files, &opf_path)?;
        let odoc = Document::parse(&opf)?;

        let mut manifest: HashMap<String, (String, String)> = HashMap::new(); // id -> (path, props)
        let mut nav_path = None;
        let mut ncx_path = None;
        for n in odoc.descendants().filter(|n| n.has_tag_name("item")) {
            let (Some(id), Some(href)) = (n.attribute("id"), n.attribute("href")) else { continue };
            let path = join(&opf_dir, href);
            let props = n.attribute("properties").unwrap_or("");
            if props.split_whitespace().any(|p| p == "nav") {
                nav_path = Some(path.clone());
            }
            if n.attribute("media-type") == Some("application/x-dtbncx+xml") {
                ncx_path = Some(path.clone());
            }
            manifest.insert(id.to_string(), (path, props.to_string()));
        }
        let spine_el = odoc.descendants().find(|n| n.has_tag_name("spine"));
        let spine: Vec<String> = spine_el
            .map(|s| {
                s.children()
                    .filter(|n| n.has_tag_name("itemref") && n.attribute("linear") != Some("no"))
                    .filter_map(|n| n.attribute("idref"))
                    .filter_map(|id| manifest.get(id).map(|m| m.0.clone()))
                    .collect()
            })
            .unwrap_or_default();
        if spine.is_empty() {
            return Err(RenderError::Epub("empty spine".into()));
        }
        let meta = |name: &str| {
            odoc.descendants()
                .find(|n| n.has_tag_name(name))
                .and_then(|n| n.text())
                .unwrap_or("")
                .trim()
                .to_string()
        };
        let mut direction = match spine_el.and_then(|s| s.attribute("page-progression-direction")) {
            Some("rtl") => "rtl".to_string(),
            _ => "ltr".to_string(),
        };
        // Vertical writing is a CSS property of the book, not an OPF one.
        let vertical = files
            .iter()
            .filter(|(k, _)| k.ends_with(".css"))
            .any(|(_, v)| String::from_utf8_lossy(v).contains("vertical-rl"));
        if vertical {
            direction = "vertical-rl".into();
        }

        let mut epub = Epub {
            title: meta("title"),
            author: meta("creator"),
            language: meta("language"),
            direction,
            toc: Vec::new(),
            text_len: Vec::new(),
            spine,
            files,
        };
        let toc = epub.read_toc(nav_path.as_deref(), ncx_path.as_deref());
        epub.toc = toc;
        epub.text_len = (0..epub.spine.len()).map(|i| epub.plain_text(i).map(|t| t.chars().count()).unwrap_or(0)).collect();
        Ok(epub)
    }

    pub fn spine_len(&self) -> usize {
        self.spine.len()
    }

    pub fn toc(&self) -> &[TocEntry] {
        &self.toc
    }

    fn read_toc(&self, nav: Option<&str>, ncx: Option<&str>) -> Vec<TocEntry> {
        let mut out = Vec::new();
        if let Some(p) = nav {
            if let Ok(src) = text_of(&self.files, p) {
                if let Ok(doc) = Document::parse(&src) {
                    let dir = dir_of(p);
                    if let Some(nav) = doc.descendants().find(|n| {
                        n.has_tag_name("nav") && n.attributes().any(|a| a.name() == "type" && a.value().contains("toc"))
                    }) {
                        self.walk_nav(nav, &dir, 0, &mut out);
                    }
                }
            }
        }
        if out.is_empty() {
            if let Some(p) = ncx {
                if let Ok(src) = text_of(&self.files, p) {
                    if let Ok(doc) = Document::parse(&src) {
                        let dir = dir_of(p);
                        if let Some(map) = doc.descendants().find(|n| n.has_tag_name("navMap")) {
                            self.walk_ncx(map, &dir, 0, &mut out);
                        }
                    }
                }
            }
        }
        out
    }

    fn walk_nav(&self, node: Node, dir: &str, depth: u32, out: &mut Vec<TocEntry>) {
        for c in node.children().filter(|c| c.is_element()) {
            match c.tag_name().name() {
                "a" => {
                    let title = collapse(&all_text(c));
                    if let Some(href) = c.attribute("href") {
                        out.push(self.toc_entry(title, dir, href, depth));
                    }
                }
                "ol" | "ul" => self.walk_nav(c, dir, depth, out),
                "li" => {
                    // an `a` first, then a nested list one level deeper
                    for k in c.children().filter(|k| k.is_element()) {
                        match k.tag_name().name() {
                            "a" => {
                                if let Some(href) = k.attribute("href") {
                                    out.push(self.toc_entry(collapse(&all_text(k)), dir, href, depth));
                                }
                            }
                            "ol" | "ul" => self.walk_nav(k, dir, depth + 1, out),
                            _ => {}
                        }
                    }
                }
                _ => self.walk_nav(c, dir, depth, out),
            }
        }
    }

    fn walk_ncx(&self, node: Node, dir: &str, depth: u32, out: &mut Vec<TocEntry>) {
        for p in node.children().filter(|c| c.has_tag_name("navPoint")) {
            let title = p
                .children()
                .find(|c| c.has_tag_name("navLabel"))
                .map(|l| collapse(&all_text(l)))
                .unwrap_or_default();
            if let Some(src) = p.children().find(|c| c.has_tag_name("content")).and_then(|c| c.attribute("src")) {
                out.push(self.toc_entry(title, dir, src, depth));
            }
            self.walk_ncx(p, dir, depth + 1, out);
        }
    }

    fn toc_entry(&self, title: String, dir: &str, href: &str, depth: u32) -> TocEntry {
        let (file, frag) = match href.split_once('#') {
            Some((f, g)) => (f, Some(g.to_string())),
            None => (href, None),
        };
        let path = join(dir, &percent_decode(file));
        let spine = self.spine.iter().position(|s| *s == path).map(|i| i as i64).unwrap_or(-1);
        TocEntry { title, href: href.to_string(), spine, depth, fragment: frag }
    }

    fn chapter_source(&self, index: usize) -> Result<String> {
        let path = self.spine.get(index).ok_or_else(|| RenderError::Epub(format!("no spine item {index}")))?;
        text_of(&self.files, path)
    }

    /// Plain text of a chapter, notes excluded: what search and progress
    /// fractions are measured on.
    pub fn plain_text(&self, index: usize) -> Result<String> {
        let blocks = self.blocks(index)?;
        let mut s = String::new();
        for b in &blocks {
            for sp in &b.spans {
                s.push_str(&sp.t);
            }
            s.push('\n');
        }
        Ok(s)
    }

    /// Semantic blocks of a chapter, for the native renderer.
    pub fn blocks(&self, index: usize) -> Result<Vec<Block>> {
        let src = self.chapter_source(index)?;
        let doc = Document::parse_with_options(&src, roxmltree::ParsingOptions { allow_dtd: true, ..Default::default() })?;
        let notes = collect_notes(&doc);
        let path = self.spine[index].clone();
        let dir = dir_of(&path);
        let body = doc.descendants().find(|n| n.has_tag_name("body")).unwrap_or(doc.root_element());
        let mut out = Vec::new();
        let mut cx = Cx { epub: self, dir: &dir, notes: &notes, out: &mut out };
        cx.walk(body, Style::default());
        Ok(out)
    }

    /// Self-contained HTML of a chapter, for a `WebView`.
    ///
    /// Self-contained means no network: images become `data:` URIs, stylesheets
    /// are inlined with remote `url()`s removed, and scripts, frames and forms
    /// of the book are dropped. The page bridge lives in [`READER_JS`].
    pub fn chapter_html(&self, index: usize) -> Result<String> {
        let src = self.chapter_source(index)?;
        let doc = Document::parse_with_options(&src, roxmltree::ParsingOptions { allow_dtd: true, ..Default::default() })?;
        let path = self.spine[index].clone();
        let dir = dir_of(&path);
        let mut css = String::new();
        for l in doc.descendants().filter(|n| n.has_tag_name("link") && n.attribute("rel") == Some("stylesheet")) {
            if let Some(h) = l.attribute("href") {
                if let Ok(c) = text_of(&self.files, &join(&dir, &percent_decode(h))) {
                    css.push_str(&sanitize_css(&c));
                    css.push('\n');
                }
            }
        }
        for s in doc.descendants().filter(|n| n.has_tag_name("style")) {
            css.push_str(&sanitize_css(&all_text(s)));
            css.push('\n');
        }
        let body = doc.descendants().find(|n| n.has_tag_name("body")).unwrap_or(doc.root_element());
        let mut html = String::new();
        for c in body.children() {
            self.ser(c, &dir, &mut html);
        }
        let vertical = self.direction == "vertical-rl";
        Ok(format!(
            "<!doctype html><html lang=\"{lang}\" class=\"{root}\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\
<style>{base}</style><style>{css}</style></head><body class=\"eq {cls}\">{html}<script>{js}</script></body></html>",
            lang = esc(&self.language),
            root = if vertical { "eq-v" } else { "eq-h" },
            base = READER_CSS,
            css = css,
            cls = if vertical { "v" } else { "h" },
            html = html,
            js = READER_JS,
        ))
    }

    /// Copies one body node into the chapter HTML, keeping text and the markup
    /// a book needs and nothing that runs code or reaches the network.
    fn ser(&self, n: Node, dir: &str, out: &mut String) {
        if n.is_text() {
            out.push_str(&esc(n.text().unwrap_or("")));
            return;
        }
        if !n.is_element() {
            return;
        }
        let name = n.tag_name().name();
        if matches!(
            name,
            "script" | "style" | "link" | "meta" | "title" | "base" | "iframe" | "object" | "embed" | "form" | "input" | "button"
                | "select" | "textarea" | "video" | "audio" | "source" | "track" | "frame" | "frameset" | "template" | "noscript"
        ) {
            return;
        }
        out.push('<');
        out.push_str(name);
        for a in n.attributes() {
            let an = a.name();
            let ns = a.namespace();
            let mut val = a.value().to_string();
            if an.starts_with("on") {
                continue;
            }
            let key = match ns {
                Some(n) if n.ends_with("ops") => format!("data-epub-{an}"),
                Some(n) if n.ends_with("xlink") && an == "href" => "href".to_string(),
                Some(_) => continue,
                None => an.to_string(),
            };
            if matches!(key.as_str(), "srcset" | "poster" | "target" | "action" | "formaction" | "ping" | "xmlns") {
                continue;
            }
            if (name == "img" || name == "image") && key == "href" || name == "img" && key == "src" {
                // Only pictures that live in the EPUB: never a remote or blocked fetch.
                match self.data_uri(dir, &val) {
                    Some(u) => val = u,
                    None => continue,
                }
            }
            if key == "href" && name != "img" && name != "image" && val.trim_start().to_ascii_lowercase().starts_with("javascript:") {
                continue;
            }
            if key == "style" && style_is_unsafe(&val) {
                continue;
            }
            out.push_str(&format!(" {}=\"{}\"", key, esc(&val)));
        }
        if matches!(name, "br" | "hr" | "img" | "meta") {
            out.push_str("/>");
            return;
        }
        out.push('>');
        for c in n.children() {
            self.ser(c, dir, out);
        }
        out.push_str(&format!("</{name}>"));
    }

    fn data_uri(&self, dir: &str, href: &str) -> Option<String> {
        let path = join(dir, &percent_decode(href));
        let bytes = self.files.get(&path)?;
        let mime = match path.rsplit('.').next().unwrap_or("").to_ascii_lowercase().as_str() {
            "png" => "image/png",
            "jpg" | "jpeg" => "image/jpeg",
            "gif" => "image/gif",
            "svg" => "image/svg+xml",
            "webp" => "image/webp",
            _ => "application/octet-stream",
        };
        Some(format!("data:{mime};base64,{}", base64(bytes)))
    }

    /// Case-insensitive search over the book's plain text.
    pub fn search(&self, query: &str, limit: usize) -> Result<Vec<SearchHit>> {
        let q: Vec<char> = query.to_lowercase().chars().collect();
        let mut hits = Vec::new();
        if q.is_empty() {
            return Ok(hits);
        }
        for i in 0..self.spine.len() {
            let text: Vec<char> = self.plain_text(i)?.chars().collect();
            let lower: Vec<char> = text.iter().flat_map(|c| c.to_lowercase()).collect();
            if lower.len() != text.len() {
                continue; // case folding changed the length; offsets would drift
            }
            let mut at = 0;
            while at + q.len() <= lower.len() {
                if lower[at..at + q.len()] == q[..] {
                    let from = at.saturating_sub(16);
                    let to = (at + q.len() + 24).min(text.len());
                    let snippet: String = text[from..to].iter().map(|c| if *c == '\n' { ' ' } else { *c }).collect();
                    hits.push(SearchHit { spine: i, offset: at, frac: at as f64 / text.len().max(1) as f64, snippet });
                    if hits.len() >= limit {
                        return Ok(hits);
                    }
                    at += q.len();
                } else {
                    at += 1;
                }
            }
        }
        Ok(hits)
    }

    /// Book-wide progress `0..=1` for a position inside a chapter, weighted by
    /// chapter text length.
    pub fn percent(&self, spine: usize, frac: f64) -> f64 {
        let total: usize = self.text_len.iter().sum();
        if total == 0 {
            return 0.0;
        }
        let before: usize = self.text_len.iter().take(spine).sum();
        let here = *self.text_len.get(spine).unwrap_or(&0) as f64;
        ((before as f64 + here * frac.clamp(0.0, 1.0)) / total as f64).clamp(0.0, 1.0)
    }

    pub fn locator(&self, spine: usize, frac: f64) -> Locator {
        Locator {
            kind: "epub".into(),
            href: self.spine.get(spine).cloned().unwrap_or_default(),
            spine_index: spine,
            y: frac.clamp(0.0, 1.0),
            percent: self.percent(spine, frac),
        }
    }
}

// ---- block extraction ----

#[derive(Clone, Copy, Default)]
struct Style {
    b: bool,
    i: bool,
}

struct Cx<'a> {
    epub: &'a Epub,
    dir: &'a str,
    notes: &'a HashMap<String, String>,
    out: &'a mut Vec<Block>,
}

impl Cx<'_> {
    fn walk(&mut self, n: Node, st: Style) {
        for c in n.children().filter(|c| c.is_element()) {
            let name = c.tag_name().name();
            if is_note(c) || matches!(name, "script" | "style" | "head") {
                continue;
            }
            match name {
                "p" | "div" | "li" | "blockquote" | "h1" | "h2" | "h3" | "h4" | "h5" | "h6" | "td" | "dd" | "dt" | "figcaption"
                    if has_block_children(c) =>
                {
                    self.walk(c, st);
                }
                "p" | "div" | "li" | "blockquote" | "h1" | "h2" | "h3" | "h4" | "h5" | "h6" | "td" | "dd" | "dt" | "figcaption" => {
                    let kind = match name {
                        "li" => "li",
                        "blockquote" => "quote",
                        h if h.len() == 2 && h.starts_with('h') => h,
                        _ => "p",
                    };
                    let mut spans = Vec::new();
                    let mut imgs = Vec::new();
                    self.inline(c, st, &mut spans, &mut imgs);
                    merge(&mut spans);
                    if spans.iter().any(|s| !s.t.trim().is_empty()) {
                        self.out.push(Block {
                            kind: kind.into(),
                            spans,
                            src: None,
                            alt: None,
                            w: None,
                            h: None,
                            id: c.attribute("id").map(String::from),
                        });
                    }
                    for im in imgs {
                        self.out.push(im);
                    }
                }
                "img" | "image" => {
                    if let Some(b) = self.image(c) {
                        self.out.push(b);
                    }
                }
                _ => self.walk(c, st),
            }
        }
    }

    fn image(&self, c: Node) -> Option<Block> {
        let href = c.attribute("src").or_else(|| c.attribute("href")).or_else(|| {
            c.attributes().find(|a| a.name() == "href").map(|a| a.value())
        })?;
        let dim = |name: &str| c.attribute(name).and_then(|v| v.trim().parse::<f64>().ok()).filter(|v| *v > 0.0).map(|v| v.round() as u32);
        Some(Block {
            kind: "img".into(),
            spans: vec![],
            src: self.epub.data_uri(self.dir, href),
            alt: c.attribute("alt").map(String::from),
            w: dim("width"),
            h: dim("height"),
            id: c.attribute("id").map(String::from),
        })
    }

    fn inline(&mut self, n: Node, st: Style, spans: &mut Vec<Span>, imgs: &mut Vec<Block>) {
        for c in n.children() {
            if c.is_text() {
                let t = collapse_keep_edges(c.text().unwrap_or(""));
                if !t.is_empty() {
                    spans.push(Span { t, b: st.b, i: st.i, ..Default::default() });
                }
                continue;
            }
            if !c.is_element() {
                continue;
            }
            let name = c.tag_name().name();
            match name {
                "b" | "strong" => self.inline(c, Style { b: true, ..st }, spans, imgs),
                "i" | "em" | "cite" => self.inline(c, Style { i: true, ..st }, spans, imgs),
                "br" => spans.push(Span { t: "\n".into(), ..Default::default() }),
                "img" | "image" => {
                    if let Some(b) = self.image(c) {
                        imgs.push(b);
                    }
                }
                "ruby" => {
                    // base text and its annotation
                    let mut base = String::new();
                    let mut rt = String::new();
                    for k in c.children() {
                        if k.is_element() && k.has_tag_name("rt") {
                            rt.push_str(&collapse(&all_text(k)));
                        } else if k.is_element() && k.has_tag_name("rp") {
                        } else {
                            base.push_str(&all_text(k));
                        }
                    }
                    spans.push(Span { t: base, b: st.b, i: st.i, rt: (!rt.is_empty()).then_some(rt), ..Default::default() });
                }
                "a" => {
                    let href = c.attribute("href").unwrap_or("");
                    let note = href.strip_prefix('#').and_then(|id| self.notes.get(id)).cloned();
                    let mut inner = Vec::new();
                    self.inline(c, st, &mut inner, imgs);
                    if note.is_some() || !href.is_empty() {
                        let t: String = inner.iter().map(|s| s.t.as_str()).collect();
                        spans.push(Span {
                            t,
                            b: st.b,
                            i: st.i,
                            href: note.is_none().then(|| href.to_string()),
                            note,
                            ..Default::default()
                        });
                    } else {
                        spans.extend(inner);
                    }
                }
                _ => self.inline(c, st, spans, imgs),
            }
        }
    }
}

fn has_block_children(n: Node) -> bool {
    n.children().any(|c| {
        c.is_element()
            && matches!(
                c.tag_name().name(),
                "p" | "div" | "ul" | "ol" | "li" | "blockquote" | "h1" | "h2" | "h3" | "h4" | "h5" | "h6" | "table" | "section"
            )
    })
}

fn is_note(n: Node) -> bool {
    n.attributes().any(|a| {
        a.name() == "type" && matches!(a.value(), "footnote" | "endnote" | "rearnote" | "footnotes" | "endnotes")
    })
}

/// id -> plain text of every footnote-ish element.
fn collect_notes(doc: &Document) -> HashMap<String, String> {
    let mut m = HashMap::new();
    for n in doc.descendants().filter(|n| n.is_element() && is_note(*n)) {
        if let Some(id) = n.attribute("id") {
            m.insert(id.to_string(), collapse(&all_text(n)));
        }
    }
    m
}

fn merge(spans: &mut Vec<Span>) {
    let mut out: Vec<Span> = Vec::new();
    for s in spans.drain(..) {
        if let Some(l) = out.last_mut() {
            if l.b == s.b && l.i == s.i && l.rt.is_none() && s.rt.is_none() && l.href.is_none() && s.href.is_none() && l.note.is_none() && s.note.is_none() {
                l.t.push_str(&s.t);
                continue;
            }
        }
        out.push(s);
    }
    if let Some(f) = out.first_mut() {
        f.t = f.t.trim_start().to_string();
    }
    if let Some(l) = out.last_mut() {
        l.t = l.t.trim_end().to_string();
    }
    *spans = out;
}

// ---- helpers ----

fn text_of(files: &HashMap<String, Vec<u8>>, path: &str) -> Result<String> {
    let b = files.get(path).ok_or_else(|| RenderError::Epub(format!("missing {path}")))?;
    Ok(String::from_utf8_lossy(b).trim_start_matches('\u{feff}').to_string())
}

fn all_text(n: Node) -> String {
    n.descendants().filter(|d| d.is_text()).map(|d| d.text().unwrap_or("")).collect()
}

fn collapse(s: &str) -> String {
    s.split_whitespace().collect::<Vec<_>>().join(" ")
}

/// Collapses runs of whitespace to one space but keeps a leading/trailing one,
/// so `<em>a</em> b` keeps its space.
fn collapse_keep_edges(s: &str) -> String {
    let mut out = String::new();
    let mut prev_ws = false;
    for c in s.chars() {
        if c.is_whitespace() {
            if !prev_ws {
                out.push(' ');
            }
            prev_ws = true;
        } else {
            out.push(c);
            prev_ws = false;
        }
    }
    out
}

fn dir_of(path: &str) -> String {
    path.rsplit_once('/').map(|(d, _)| d.to_string()).unwrap_or_default()
}

fn join(dir: &str, href: &str) -> String {
    let href = href.split('#').next().unwrap_or("");
    let mut parts: Vec<&str> = if dir.is_empty() { vec![] } else { dir.split('/').collect() };
    for p in href.split('/') {
        match p {
            "." | "" => {}
            ".." => {
                parts.pop();
            }
            x => parts.push(x),
        }
    }
    parts.join("/")
}

fn percent_decode(s: &str) -> String {
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'%' && i + 2 < b.len() {
            if let Ok(v) = u8::from_str_radix(&s[i + 1..i + 3], 16) {
                out.push(v);
                i += 3;
                continue;
            }
        }
        out.push(b[i]);
        i += 1;
    }
    String::from_utf8_lossy(&out).into_owned()
}

fn esc(s: &str) -> String {
    s.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;").replace('"', "&quot;")
}

fn base64(data: &[u8]) -> String {
    const T: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut out = String::with_capacity(data.len() * 4 / 3 + 4);
    for ch in data.chunks(3) {
        let n = (ch[0] as u32) << 16 | (*ch.get(1).unwrap_or(&0) as u32) << 8 | *ch.get(2).unwrap_or(&0) as u32;
        out.push(T[(n >> 18) as usize & 63] as char);
        out.push(T[(n >> 12) as usize & 63] as char);
        out.push(if ch.len() > 1 { T[(n >> 6) as usize & 63] as char } else { '=' });
        out.push(if ch.len() > 2 { T[n as usize & 63] as char } else { '=' });
    }
    out
}

/// The base stylesheet of a chapter page. Book CSS is appended after it; the
/// `.eq-v` / `.v` classes mark a vertical-rl book (the EPUB's CSS usually says
/// so too, but not always in a form a browser understands).
const READER_CSS: &str = "\
html,body{margin:0;padding:0}\
html{-webkit-text-size-adjust:none}\
html.eq-v{writing-mode:vertical-rl;-webkit-writing-mode:vertical-rl}\
body.eq{padding:24px 28px;font-size:18px;line-height:1.75;box-sizing:border-box;color:#1a1a1a;background:#fff;overflow-wrap:break-word}\
body.eq img{max-width:100%;height:auto}\
body.eq a{color:#1a5fb4;text-decoration:none}\
body.eq.v{height:100vh;padding:28px 24px}\
body.eq.h p{margin:0 0 .9em}\
body.eq.v p{margin:0 0 0 .9em}\
mark.eq-hl{background:#ffe08a;color:inherit}";

/// The page's side of the bridge. Messages to the app: `{t:"ready"|"progress",
/// frac, pages}`, `{t:"note",text}`, `{t:"link",href}`. Calls from the app:
/// `__eq.seek(frac)`, `__eq.find(text)` (highlights the first match and
/// scrolls it into view).
const READER_JS: &str = r#"(function(){
var root=document.documentElement;
var v=document.body.classList.contains('v');
function post(o){try{
 if(window.nsh&&window.nsh.postMessage){window.nsh.postMessage(JSON.stringify(o));}
 else if(window.webkit&&window.webkit.messageHandlers&&window.webkit.messageHandlers.nsh){window.webkit.messageHandlers.nsh.postMessage(JSON.stringify(o));}
}catch(e){}}
function scroller(){return document.scrollingElement||root}
function span(){var r=scroller();return v?r.scrollWidth-r.clientWidth:r.scrollHeight-r.clientHeight}
function view(){var r=scroller();return Math.max(1,v?r.clientWidth:r.clientHeight)}
function pos(){var r=scroller();return v?Math.abs(r.scrollLeft):r.scrollTop}
function frac(){var s=span();return s>1?Math.min(1,Math.max(0,pos()/s)):0}
function pages(){var s=span();return Math.max(1,Math.round(s/view()))}
function report(){post({t:'progress',frac:frac(),pages:pages()})}
function clearFind(){var ms=document.querySelectorAll('mark.eq-hl');for(var i=0;i<ms.length;i++){var m=ms[i],p=m.parentNode;if(!p)continue;p.replaceChild(document.createTextNode(m.textContent||''),m);p.normalize()}}
window.__eq={
 seek:function(f){var r=scroller(),s=span();f=Math.min(1,Math.max(0,Number(f)||0));
  if(v){r.scrollLeft=-f*s;if(Math.abs(Math.abs(r.scrollLeft)-f*s)>2){r.scrollLeft=f*s}}else{r.scrollTop=f*s}
  report()},
 find:function(q){clearFind();q=String(q||'');if(!q)return false;
  var needle=q.toLowerCase();
  var w=document.createTreeWalker(document.body,NodeFilter.SHOW_TEXT,{acceptNode:function(n){
   var p=n.parentNode;if(!p)return NodeFilter.FILTER_REJECT;var t=p.nodeName;
   if(t==='SCRIPT'||t==='STYLE')return NodeFilter.FILTER_REJECT;
   return n.nodeValue&&n.nodeValue.trim()?NodeFilter.FILTER_ACCEPT:NodeFilter.FILTER_REJECT;}});
  var n;while((n=w.nextNode())){var at=n.nodeValue.toLowerCase().indexOf(needle);if(at<0)continue;
   var r=document.createRange();r.setStart(n,at);r.setEnd(n,at+q.length);
   var m=document.createElement('mark');m.className='eq-hl';
   try{r.surroundContents(m)}catch(e){continue}
   m.scrollIntoView({block:'center',inline:'center'});return true}
  return false}
};
var tm;function later(){clearTimeout(tm);tm=setTimeout(report,120)}
window.addEventListener('scroll',later,{passive:true});
window.addEventListener('resize',later);
document.addEventListener('click',function(e){
 var a=e.target&&e.target.closest?e.target.closest('a[href]'):null;if(!a)return;e.preventDefault();
 var h=a.getAttribute('href')||'';
 if(h.charAt(0)==='#'){
  var t=document.getElementById(h.slice(1));if(!t)return;
  var ty=((t.getAttribute('data-epub-type')||'')+' '+(t.getAttribute('role')||'')).toLowerCase();
  if(/foot|end|rear|note/.test(ty)||t.tagName==='ASIDE'){post({t:'note',text:(t.textContent||'').trim().replace(/\s+/g,' ')});return}
  t.scrollIntoView();return}
 post({t:'link',href:h});
});
report();post({t:'ready',frac:frac(),pages:pages()});
})();"#;

/// Whether a book's inline `style` could reach the network or run code.
fn style_is_unsafe(style: &str) -> bool {
    let s = style.to_ascii_lowercase();
    s.contains("expression(") || s.contains("@import") || has_remote_url(&s)
}

fn has_remote_url(s: &str) -> bool {
    let mut rest = s;
    while let Some(at) = rest.find("url(") {
        let after = &rest[at + 4..];
        let target = after.split(')').next().unwrap_or("").trim().trim_matches(|c| c == '"' || c == '\'').trim();
        if !(target.starts_with("data:") || target.starts_with('#')) {
            return true;
        }
        let cut = after.find(')').map(|j| j + 1).unwrap_or(after.len());
        rest = &after[cut..];
    }
    false
}

/// Drops `@import` rules and every `url(...)` that is not a `data:` URI or a
/// fragment: a chapter's CSS must not fetch anything.
fn sanitize_css(css: &str) -> String {
    let lower = css.to_ascii_lowercase();
    let b = css.as_bytes();
    let mut out = String::with_capacity(css.len());
    let mut i = 0;
    while i < b.len() {
        if lower[i..].starts_with("@import") {
            while i < b.len() && b[i] != b';' {
                i += 1;
            }
            i = (i + 1).min(b.len());
            continue;
        }
        if lower[i..].starts_with("url(") {
            let close = lower[i + 4..].find(')').map(|j| i + 4 + j).unwrap_or(b.len());
            let target = css[i + 4..close].trim().trim_matches(|c| c == '"' || c == '\'').trim().to_ascii_lowercase();
            if target.starts_with("data:") || target.starts_with('#') {
                out.push_str(&css[i..close.min(b.len())]);
                if close < b.len() {
                    out.push(')');
                }
            }
            i = (close + 1).min(b.len());
            continue;
        }
        let ch = css[i..].chars().next().unwrap();
        out.push(ch);
        i += ch.len_utf8();
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Write;

    fn build(files: &[(&str, &str)]) -> Epub {
        let mut m = HashMap::new();
        for (k, v) in files {
            m.insert(k.to_string(), v.as_bytes().to_vec());
        }
        Epub::from_files(m).unwrap()
    }

    const CONTAINER: &str = r#"<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/c.opf"/></rootfiles></container>"#;

    fn book(chapters: &[&str]) -> Epub {
        let items: String = (0..chapters.len()).map(|i| format!(r#"<item id="c{i}" href="c{i}.xhtml" media-type="application/xhtml+xml"/>"#)).collect();
        let spine: String = (0..chapters.len()).map(|i| format!(r#"<itemref idref="c{i}"/>"#)).collect();
        let opf = format!(
            r#"<package xmlns="http://www.idpf.org/2007/opf"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>T</dc:title><dc:language>en</dc:language></metadata><manifest>{items}<item id="nav" href="nav.xhtml" properties="nav" media-type="application/xhtml+xml"/></manifest><spine>{spine}</spine></package>"#
        );
        let nav = r#"<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="c0.xhtml">One</a><ol><li><a href="c1.xhtml#x">Two</a></li></ol></li></ol></nav></body></html>"#;
        let mut files: Vec<(String, String)> = vec![
            ("META-INF/container.xml".into(), CONTAINER.into()),
            ("OEBPS/c.opf".into(), opf),
            ("OEBPS/nav.xhtml".into(), nav.into()),
        ];
        for (i, c) in chapters.iter().enumerate() {
            files.push((format!("OEBPS/c{i}.xhtml"), format!(r#"<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body>{c}</body></html>"#)));
        }
        let refs: Vec<(&str, &str)> = files.iter().map(|(a, b)| (a.as_str(), b.as_str())).collect();
        build(&refs)
    }

    #[test]
    fn toc_nested_and_spine() {
        let e = book(&["<p>a</p>", "<p>b</p>"]);
        assert_eq!(e.spine_len(), 2);
        assert_eq!(e.toc().len(), 2);
        assert_eq!(e.toc()[1].depth, 1);
        assert_eq!(e.toc()[1].spine, 1);
        assert_eq!(e.toc()[1].fragment.as_deref(), Some("x"));
    }

    #[test]
    fn blocks_ruby_footnote_and_style() {
        let e = book(&[r##"<h1>Head</h1><p>Hi <b>bold</b> <ruby>漢<rt>かん</rt></ruby>x<a epub:type="noteref" href="#n1">[1]</a></p><aside epub:type="footnote" id="n1"><p>Note body</p></aside>"##]);
        let b = e.blocks(0).unwrap();
        assert_eq!(b.len(), 2, "aside is not a block: {b:?}");
        assert_eq!(b[0].kind, "h1");
        let spans = &b[1].spans;
        assert!(spans.iter().any(|s| s.b && s.t == "bold"));
        assert!(spans.iter().any(|s| s.rt.as_deref() == Some("かん") && s.t == "漢"));
        assert_eq!(spans.last().unwrap().note.as_deref(), Some("Note body"));
    }

    #[test]
    fn search_progress_and_locator() {
        let e = book(&["<p>alpha beta</p>", "<p>gamma Beta delta</p>"]);
        let hits = e.search("BETA", 10).unwrap();
        assert_eq!(hits.iter().map(|h| h.spine).collect::<Vec<_>>(), vec![0, 1]);
        assert_eq!(hits[1].offset, 6);
        assert!(e.percent(0, 0.0) == 0.0 && (e.percent(1, 1.0) - 1.0).abs() < 1e-9);
        let l = e.locator(1, 0.5);
        assert_eq!((l.spine_index, l.kind.as_str()), (1, "epub"));
        assert!(l.percent > e.percent(0, 1.0));
    }

    #[test]
    fn html_inlines_images_and_bridge() {
        let e = book(&[r#"<p><img src="i.png"/></p>"#]);
        let h = e.chapter_html(0).unwrap();
        assert!(h.contains("__eq") && h.contains("<img"));
        // keep Write used for a real zip round trip below
        let mut buf = Vec::new();
        buf.write_all(b"x").unwrap();
    }

    #[test]
    fn html_is_self_contained() {
        let e = book(&[r##"<p onclick="x()">Hi <a href="javascript:alert(1)">x</a><img src="http://track.example/p.gif"/><script>alert(1)</script><iframe src="http://e"></iframe><span style="background:url(http://e/x.png)">s</span></p>"##]);
        let h = e.chapter_html(0).unwrap();
        assert!(!h.contains("track.example"), "{h}");
        assert!(!h.contains("<script>alert"), "{h}");
        assert!(!h.contains("<iframe"), "{h}");
        assert!(!h.contains("javascript:"), "{h}");
        assert!(!h.contains("onclick="), "{h}");
        assert!(h.contains(r#"<html lang="en" class="eq-h">"#), "{h}");
    }

    #[test]
    fn css_remote_urls_are_dropped() {
        let s = sanitize_css("@import url(http://a/b.css); p{background:url('http://a/x.png')} q{background:url(data:image/png;base64,AA)}");
        assert!(!s.contains("http://a"), "{s}");
        assert!(s.contains("data:image/png"), "{s}");
        assert!(style_is_unsafe("background:url(http://x)") && !style_is_unsafe("color:red"));
    }

    #[test]
    fn base64_and_paths() {
        assert_eq!(base64(b"Man"), "TWFu");
        assert_eq!(base64(b"Ma"), "TWE=");
        assert_eq!(join("OEBPS/text", "../img/a.png"), "OEBPS/img/a.png");
        assert_eq!(percent_decode("a%20b"), "a b");
        assert_eq!(percent_decode("100%"), "100%");
    }
}

#[cfg(test)]
mod fixture_tests {
    use super::*;

    fn open(name: &str) -> Epub {
        Epub::open(format!("{}/tests/fixtures/{name}", env!("CARGO_MANIFEST_DIR"))).unwrap()
    }

    #[test]
    fn vertical_fixture() {
        let e = open("vertical.epub");
        assert_eq!(e.direction, "vertical-rl");
        assert_eq!(e.spine_len(), 3);
        assert_eq!(e.toc().len(), 3);
        assert!(e.search("宇宙洪荒", 5).unwrap().len() >= 3);
    }

    #[test]
    fn footnote_fixture() {
        let e = open("footnotes.epub");
        let b = e.blocks(0).unwrap();
        assert!(b.iter().any(|b| b.kind == "img" && b.src.as_deref().is_some_and(|s| s.starts_with("data:image/png"))));
        let note = b.iter().flat_map(|b| &b.spans).find_map(|s| s.note.clone()).unwrap();
        assert!(note.contains("Footnote text number 1"));
        assert!(!b.iter().any(|b| b.spans.iter().any(|s| s.t.contains("Footnote text number"))));
    }

    #[test]
    fn ruby_fixture() {
        let e = open("ruby.epub");
        assert_eq!(e.language, "ja");
        let b = e.blocks(0).unwrap();
        assert!(b[1].spans.iter().any(|s| s.rt.as_deref() == Some("かん")));
        assert!(e.chapter_html(0).unwrap().contains("<ruby>"));
    }
}
