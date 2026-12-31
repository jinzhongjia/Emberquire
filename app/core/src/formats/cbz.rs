//! CBZ comic archives (port of `internal/formats/cbz`): a zip of image
//! files read in name order, one image per page. Validation mirrors the
//! ebook limit policy (bounded entries, bounded extracted size).

use std::io::{Cursor, Read};

use zip::ZipArchive;

use super::error::{FormatError, Result};

const MAX_ENTRIES: usize = 20000;
const MAX_INFLATE: u64 = 512 << 20;
const MAX_PAGE: u64 = 64 << 20;

/// Media type for an archive entry's extension, or `None` for non-images.
pub(super) fn image_media(name: &str) -> Option<&'static str> {
    let ext = name.rsplit_once('.')?.1.to_ascii_lowercase();
    Some(match ext.as_str() {
        "jpg" | "jpeg" => "image/jpeg",
        "png" => "image/png",
        "gif" => "image/gif",
        "webp" => "image/webp",
        "avif" => "image/avif",
        "bmp" => "image/bmp",
        _ => return None,
    })
}

/// Lexically cleans a slash-separated path like Go's `path.Clean`.
fn clean_path(path: &str) -> String {
    let absolute = path.starts_with('/');
    let mut parts: Vec<&str> = Vec::new();
    for component in path.split('/') {
        match component {
            "" | "." => {}
            ".." => {
                if parts.last().is_some_and(|last| *last != "..") {
                    parts.pop();
                } else if !absolute {
                    parts.push("..");
                }
            }
            c => parts.push(c),
        }
    }
    let joined = parts.join("/");
    if absolute {
        format!("/{joined}")
    } else if joined.is_empty() {
        ".".to_owned()
    } else {
        joined
    }
}

/// Go's `path.Dir` for slash-separated archive entry names.
fn path_dir(path: &str) -> String {
    match path.rfind('/') {
        None => ".".to_owned(),
        Some(0) => "/".to_owned(),
        Some(i) => clean_path(&path[..i]),
    }
}

/// Title from the first page's parent directory, else `fallback`
/// (Go: `dir := path.Dir(first); if dir != "." && dir != "/" { path.Base(dir) }`).
pub(super) fn dir_title(first_page: &str, fallback: &str) -> String {
    let dir = path_dir(first_page);
    if dir != "."
        && dir != "/"
        && let Some(base) = dir.rsplit('/').next().filter(|b| !b.is_empty())
    {
        return base.to_owned();
    }
    fallback.to_owned()
}

/// An opened CBZ archive.
pub struct Document {
    zip: ZipArchive<Cursor<Vec<u8>>>,
    /// (entry name, zip index) in reading order.
    pages: Vec<(String, usize)>,
}

pub fn open(data: Vec<u8>) -> Result<Document> {
    let mut zip = ZipArchive::new(Cursor::new(data))
        .map_err(|e| FormatError::new(format!("invalid CBZ archive: {e}")))?;
    if zip.len() > MAX_ENTRIES {
        return Err(FormatError::new("CBZ has too many entries"));
    }
    let mut total = 0u64;
    let mut pages = Vec::new();
    for index in 0..zip.len() {
        let file = zip
            .by_index_raw(index)
            .map_err(|e| FormatError::new(format!("invalid CBZ archive: {e}")))?;
        let name = file
            .name()
            .map_err(|e| FormatError::new(format!("invalid CBZ archive: {e}")))?;
        if file.is_dir() || image_media(&name).is_none() || name.starts_with("__MACOSX/") {
            continue;
        }
        if file.size() > MAX_PAGE {
            return Err(FormatError::new(format!("CBZ page too large: {name}")));
        }
        total += file.size();
        if total > MAX_INFLATE {
            return Err(FormatError::new("CBZ uncompressed size over limit"));
        }
        pages.push((name.into_owned(), index));
    }
    pages.sort_by(|a, b| a.0.cmp(&b.0));
    if pages.is_empty() {
        return Err(FormatError::new("CBZ contains no image pages"));
    }
    Ok(Document { zip, pages })
}

impl Document {
    pub fn pages(&self) -> usize {
        self.pages.len()
    }

    pub fn page_name(&self, index: usize) -> &str {
        &self.pages[index].0
    }

    /// Reads a page image and its media type.
    pub fn page(&mut self, index: usize) -> Result<(Vec<u8>, &'static str)> {
        let (name, zip_index) = self
            .pages
            .get(index)
            .ok_or_else(|| FormatError::new("page outside archive"))?;
        let media = image_media(name).unwrap_or("application/octet-stream");
        let file = self
            .zip
            .by_index(*zip_index)
            .map_err(|e| FormatError::new(e.to_string()))?;
        let mut data = Vec::new();
        file.take(MAX_PAGE)
            .read_to_end(&mut data)
            .map_err(|e| FormatError::new(e.to_string()))?;
        Ok((data, media))
    }

    /// The first page image.
    pub fn cover(&mut self) -> Result<(Vec<u8>, &'static str)> {
        self.page(0)
    }

    /// Display title derived from the first page's directory, falling
    /// back to the caller-provided filename.
    pub fn title(&self, fallback: &str) -> String {
        dir_title(&self.pages[0].0, fallback)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::formats::testutil::zip_of;

    #[test]
    fn opens_pages_in_sorted_order() {
        let png = "\u{0}PNG-fake";
        let data = zip_of(&[
            ("02.png", format!("{png}2").as_bytes()),
            ("01.png", format!("{png}1").as_bytes()),
            ("info.txt", b"not an image"),
            ("sub/03.jpg", b"jpeg"),
            ("__MACOSX/01.png", b"junk"),
        ]);
        let mut doc = open(data).unwrap();
        assert_eq!(doc.pages(), 3);
        assert_eq!(
            (doc.page_name(0), doc.page_name(2)),
            ("01.png", "sub/03.jpg")
        );
        let (page, media) = doc.page(0).unwrap();
        assert_eq!(media, "image/png");
        assert!(page.ends_with(b"1"));
        let (cover, media) = doc.cover().unwrap();
        assert_eq!((media, cover), ("image/png", page));
        assert_eq!(doc.title("fallback"), "fallback");
        assert!(doc.page(3).is_err(), "served page outside archive");
    }

    #[test]
    fn title_comes_from_first_directory() {
        let data = zip_of(&[("My Comic/001.jpg", b"a"), ("My Comic/002.jpg", b"b")]);
        assert_eq!(open(data).unwrap().title("fallback"), "My Comic");
    }

    #[test]
    fn title_matches_go_path_semantics() {
        assert_eq!(dir_title("./01.png", "fallback"), "fallback");
        assert_eq!(dir_title("/01.png", "fallback"), "fallback");
        assert_eq!(dir_title("a/./02.png", "fallback"), "a");
        assert_eq!(dir_title("a/../02.png", "fallback"), "fallback");
        assert_eq!(dir_title("/Comic/01.png", "fallback"), "Comic");
        assert_eq!(dir_title("x/My Comic/01.png", "fallback"), "My Comic");
    }

    #[test]
    fn rejects_non_cbz() {
        assert!(open(b"not a zip".to_vec()).is_err(), "accepted garbage");
        let empty = zip_of(&[("readme.txt", b"hi")]);
        assert!(open(empty).is_err(), "accepted image-less archive");
    }
}
