//! The reader's Rust side: one open EPUB, rendered as semantic blocks (native
//! text renderer) or as chapter HTML (WebView renderer). Everything crosses to
//! TSX as JSON of the `emberquire_core::render` models.

use emberquire_core::render::Epub;
use nsh_core::prelude::*;

/// An open EPUB: chapters as semantic blocks (native text) or as HTML
/// (WebView), the table of contents, search and reading positions.
#[class]
pub struct Reader {
    epub: Epub,
}

#[class]
impl Reader {
    /// Opens the EPUB at `path`.
    pub fn open(path: String) -> Result<Reader, String> {
        Epub::open(path).map(|epub| Reader { epub }).map_err(|e| e.to_string())
    }

    /// `{title, author, language, direction, spineLength}` as JSON.
    pub fn info_json(&self) -> String {
        serde_json::json!({
            "title": self.epub.title,
            "author": self.epub.author,
            "language": self.epub.language,
            "direction": self.epub.direction,
            "spineLength": self.epub.spine_len(),
        })
        .to_string()
    }

    /// The table of contents as a JSON array of `TocEntry`.
    pub fn toc_json(&self) -> Result<String, String> {
        serde_json::to_string(self.epub.toc()).map_err(|e| e.to_string())
    }

    /// Chapter `index` as a JSON array of `Block`.
    pub fn blocks_json(&self, index: i64) -> Result<String, String> {
        let b = self.epub.blocks(index.max(0) as usize).map_err(|e| e.to_string())?;
        serde_json::to_string(&b).map_err(|e| e.to_string())
    }

    /// Chapter `index` as one self-contained HTML document.
    pub fn chapter_html(&self, index: i64) -> Result<String, String> {
        self.epub.chapter_html(index.max(0) as usize).map_err(|e| e.to_string())
    }

    /// Search hits as a JSON array of `SearchHit`.
    pub fn search_json(&self, query: String, limit: i64) -> Result<String, String> {
        let h = self.epub.search(&query, limit.max(1) as usize).map_err(|e| e.to_string())?;
        serde_json::to_string(&h).map_err(|e| e.to_string())
    }

    /// The `Locator` JSON for a spot (`frac` is the fraction of chapter `spine`).
    pub fn locator_json(&self, spine: i64, frac: f64) -> Result<String, String> {
        serde_json::to_string(&self.epub.locator(spine.max(0) as usize, frac)).map_err(|e| e.to_string())
    }
}
