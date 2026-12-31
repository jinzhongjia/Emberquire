//! CBR comic archives (port of `internal/formats/cbr`): a RAR of image
//! files read in name order, one image per page.
//!
//! The Go version streamed RAR sequentially and needed a `Pager` to avoid
//! rescanning from the start. `rar-reader` lists every header when the
//! archive is opened and extracts entries by index, so that wrapper is not
//! needed: [`Document::page`] is random access.
//!
//! Supported: RAR 1.5 to 4.x and RAR 5, stored or compressed. Not
//! supported: encrypted archives and, for RAR 4, files that continue a
//! solid stream (reported as a page-read error, not at open).

use std::io::Cursor;

use rar_reader::{Archive, Limits};

use super::{
    cbz::{dir_title, image_media},
    error::{FormatError, Result},
};

const MAX_PAGE: u64 = 64 << 20;

pub struct Document {
    archive: Archive<Cursor<Vec<u8>>>,
    /// (normalised name, entry index) in reading order.
    pages: Vec<(String, usize)>,
}

fn invalid(err: impl std::fmt::Display) -> FormatError {
    FormatError::new(format!("invalid CBR archive: {err}"))
}

pub fn open(data: Vec<u8>) -> Result<Document> {
    let limits = Limits::default();
    let archive = Archive::with_limits(Cursor::new(data), limits).map_err(invalid)?;
    let mut pages = Vec::new();
    for (index, entry) in archive.entries().iter().enumerate() {
        let name = entry.name.replace('\\', "/");
        if !entry.is_file() || image_media(&name).is_none() || name.starts_with("__MACOSX/") {
            continue;
        }
        if entry.size > MAX_PAGE {
            return Err(FormatError::new(format!("CBR page too large: {name}")));
        }
        pages.push((name, index));
    }
    pages.sort_by(|a, b| a.0.cmp(&b.0));
    if pages.is_empty() {
        return Err(FormatError::new("CBR contains no image pages"));
    }
    Ok(Document { archive, pages })
}

impl Document {
    pub fn pages(&self) -> usize {
        self.pages.len()
    }

    pub fn page_name(&self, index: usize) -> &str {
        &self.pages[index].0
    }

    /// Decompresses a page image and returns it with its media type.
    pub fn page(&mut self, index: usize) -> Result<(Vec<u8>, &'static str)> {
        let (name, entry) = self
            .pages
            .get(index)
            .ok_or_else(|| FormatError::new("page outside archive"))?;
        let media = image_media(name).unwrap_or("application/octet-stream");
        let data = self
            .archive
            .extract_to_vec(*entry)
            .map_err(|e| FormatError::new(e.to_string()))?;
        Ok((data, media))
    }

    /// The first page image.
    pub fn cover(&mut self) -> Result<(Vec<u8>, &'static str)> {
        self.page(0)
    }

    /// Display title derived from the first page's directory.
    pub fn title(&self, fallback: &str) -> String {
        dir_title(&self.pages[0].0, fallback)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::formats::testutil::{cover_png, rar5_store};

    fn fixture() -> Vec<u8> {
        let png = cover_png();
        rar5_store(&[
            ("02.png", [png.clone(), vec![2]].concat()),
            ("01.png", [png.clone(), vec![1]].concat()),
            ("info.txt", b"credits".to_vec()),
        ])
    }

    #[test]
    fn opens_pages_and_cover() {
        let mut doc = open(fixture()).unwrap();
        assert_eq!(doc.pages(), 2);
        let (page, media) = doc.page(0).unwrap();
        assert_eq!(media, "image/png");
        let decoded = png::Decoder::new(Cursor::new(&page[..page.len() - 1])).read_info();
        assert!(decoded.is_ok(), "page not a png: {:?}", decoded.err());
        let (cover, media) = doc.cover().unwrap();
        assert_eq!((media, cover), ("image/png", page));
        assert_eq!(doc.title("fallback"), "fallback");
        assert!(doc.page(2).is_err(), "served page outside archive");
    }

    #[test]
    fn rejects_non_cbr() {
        assert!(open(b"not a rar".to_vec()).is_err(), "accepted garbage");
    }

    /// Port of Go's TestPagerSequential: sequential reads, then a
    /// backwards seek, return the same bytes.
    #[test]
    fn sequential_then_backward_reads() {
        let mut doc = open(fixture()).unwrap();
        let mut first = Vec::new();
        for i in 0..doc.pages() {
            let (page, media) = doc.page(i).unwrap();
            assert_eq!(media, "image/png");
            assert!(!page.is_empty());
            if i == 0 {
                first = page;
            }
        }
        assert_eq!(doc.page(0).unwrap().0, first);
    }
}
