//! EPUB parsing (port of Go `internal/formats/epub`).
//!
//! [`Publication::open`] validates the archive (path safety, size budgets,
//! DRM detection), reads the package document, resolves the spine, builds
//! navigation, rendition and accessibility metadata, and exposes manifest
//! resources (with IDPF/Adobe font de-obfuscation), SMIL media overlays and
//! plain-text extraction.

use std::collections::HashMap;
use std::io::{Cursor, Read, Seek, SeekFrom, Write};
use std::sync::Mutex;

mod gopath;
mod metadata;
mod obfuscation;
mod package;
mod rendition;
mod smil;
mod text;
mod toc;
mod xml;

#[cfg(test)]
mod tests;

pub use metadata::{
    AccessibilityMetadata, CreatorEntry, IdentifierEntry, Metadata, TitleEntry,
};
pub use obfuscation::{ADOBE_XOR_BYTES, IDPF_XOR_BYTES};
pub use rendition::{ManifestItem, Rendition, SpineItem};
pub use smil::{MediaOverlay, SmilDocument, SmilPar, parse_clock_value, parse_smil};
pub use text::html_text;
pub use toc::TocEntry;

use obfuscation::Obfuscation;
use package::PackageDocument;

/// Maximum size of an ordinary resource.
pub const MAX_RESOURCE_BYTES: usize = 16 << 20;
/// Maximum size of a manifest audio/video resource.
pub const MAX_MEDIA_RESOURCE_BYTES: usize = 512 << 20;
const MAX_EXPANDED_BYTES: u64 = 512 << 20;
const MAX_ENTRIES: usize = 10000;
const MAX_FALLBACK_DEPTH: usize = 16;

/// EPUB parsing error. `Display` mirrors the Go messages.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum Error {
    /// The EPUB is protected by rights management this reader will not
    /// decrypt (Adobe ADEPT, Readium LCP, Apple FairPlay and similar).
    #[error("EPUB is protected by DRM: {0}")]
    Drm(String),
    /// The requested resource does not exist (Go `fs.ErrNotExist`).
    #[error("file does not exist")]
    NotExist,
    #[error("{0}")]
    Other(String),
}

impl Error {
    pub(crate) fn msg(s: impl Into<String>) -> Self {
        Error::Other(s.into())
    }

    pub(crate) fn drm(s: impl Into<String>) -> Self {
        Error::Drm(s.into())
    }

    /// Go `errors.Is(err, ErrDRM)`.
    pub fn is_drm(&self) -> bool {
        matches!(self, Error::Drm(_))
    }

    /// Go `errors.Is(err, fs.ErrNotExist)`.
    pub fn is_not_exist(&self) -> bool {
        matches!(self, Error::NotExist)
    }
}

pub type Result<T> = std::result::Result<T, Error>;

fn is_media_type(media: &str) -> bool {
    media.starts_with("audio/") || media.starts_with("video/")
}

fn cover_media(media: &str) -> bool {
    matches!(media, "image/png" | "image/jpeg" | "image/gif" | "image/webp")
}

trait ReadSeek: Read + Seek + Send {}
impl<T: Read + Seek + Send> ReadSeek for T {}

type Archive = zip::ZipArchive<Box<dyn ReadSeek>>;

/// A parsed EPUB.
#[derive(Default)]
pub struct Publication {
    pub title: String,
    pub author: String,
    pub language: String,
    /// Archive paths of the spine items in reading order.
    pub spine: Vec<String>,
    pub spine_items: Vec<SpineItem>,
    pub toc: Vec<TocEntry>,
    pub landmarks: Vec<TocEntry>,
    pub page_list: Vec<TocEntry>,
    pub metadata: Metadata,
    pub rendition: Rendition,
    pub manifest: Vec<ManifestItem>,
    cover: String,
    root: String,
    /// Archive entry name -> index in the zip.
    files: HashMap<String, usize>,
    archive: Mutex<Option<Archive>>,
    /// Manifest path -> media type.
    media: HashMap<String, String>,
    obfuscated: HashMap<String, Obfuscation>,
    overlays: Mutex<HashMap<usize, Result<Option<MediaOverlay>>>>,
}

impl std::fmt::Debug for Publication {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Publication")
            .field("title", &self.title)
            .field("author", &self.author)
            .field("spine", &self.spine)
            .field("toc", &self.toc)
            .finish_non_exhaustive()
    }
}

impl Publication {
    /// Opens an EPUB from a seekable reader of `size` bytes. The archive is
    /// read into memory so the publication owns its data.
    pub fn open<R: Read + Seek>(mut reader: R, size: u64) -> Result<Publication> {
        reader
            .seek(SeekFrom::Start(0))
            .map_err(|e| Error::msg(format!("open EPUB: {e}")))?;
        let mut buf = Vec::new();
        reader
            .take(size)
            .read_to_end(&mut buf)
            .map_err(|e| Error::msg(format!("open EPUB: {e}")))?;
        Self::open_bytes(buf)
    }

    /// Opens an EPUB held in memory.
    pub fn open_bytes(data: Vec<u8>) -> Result<Publication> {
        let src: Box<dyn ReadSeek> = Box::new(Cursor::new(data));
        Self::open_archive(src)
    }

    /// Opens an EPUB from a file without loading it into memory.
    pub fn open_file(file: std::fs::File) -> Result<Publication> {
        let src: Box<dyn ReadSeek> = Box::new(file);
        Self::open_archive(src)
    }

    fn open_archive(src: Box<dyn ReadSeek>) -> Result<Publication> {
        let mut archive =
            zip::ZipArchive::new(src).map_err(|e| Error::msg(format!("open EPUB: {e}")))?;
        if archive.len() > MAX_ENTRIES {
            return Err(Error::msg("EPUB contains too many entries"));
        }
        let mut book = Publication::default();
        let mut entries: Vec<(String, u64)> = Vec::with_capacity(archive.len());
        let mut expanded: u64 = 0;
        for i in 0..archive.len() {
            let (raw_name, size) = {
                let file = archive
                    .by_index_raw(i)
                    .map_err(|e| Error::msg(format!("open EPUB: {e}")))?;
                (file.name().to_string(), file.size())
            };
            let name = raw_name.strip_suffix('/').unwrap_or(&raw_name);
            if !gopath::valid_path(name) || name.contains(['\\', '\0']) {
                return Err(Error::msg("invalid EPUB resource path"));
            }
            if book.files.contains_key(&raw_name) {
                return Err(Error::msg("duplicate EPUB resource"));
            }
            // Media resources (audio/video declared in the manifest) may be
            // up to MAX_MEDIA_RESOURCE_BYTES; every other entry stays
            // bounded by MAX_RESOURCE_BYTES. Classification happens once
            // the manifest is read below, so only the absolute per-entry
            // ceiling is checked here.
            if size > MAX_MEDIA_RESOURCE_BYTES as u64 {
                return Err(Error::msg("EPUB resource exceeds size limit"));
            }
            expanded += size;
            if expanded > MAX_MEDIA_RESOURCE_BYTES as u64 + MAX_EXPANDED_BYTES {
                return Err(Error::msg("expanded EPUB exceeds size limit"));
            }
            entries.push((raw_name.clone(), size));
            book.files.insert(raw_name, i);
        }
        *book
            .archive
            .get_mut()
            .map_err(|_| Error::msg("archive lock poisoned"))? = Some(archive);

        match book.read_raw("mimetype") {
            Ok(m) if m == b"application/epub+zip" => {}
            _ => return Err(Error::msg("invalid EPUB mimetype")),
        }
        if obfuscation::has_rights_file(|n| book.files.contains_key(n)) {
            return Err(Error::drm("rights management file present"));
        }
        let data = book.read_raw("META-INF/container.xml")?;
        let container = xml::decode_xml(&data)
            .map_err(|e| Error::msg(format!("parse EPUB container: {e}")))?
            .ok_or_else(|| Error::msg("parse EPUB container: EOF"))?;
        let rootfiles = package::fill_container(&container)
            .map_err(|e| Error::msg(format!("parse EPUB container: {e}")))?;
        let root = rootfiles
            .iter()
            .find(|(_, typ)| typ == "application/oebps-package+xml")
            .map(|(p, _)| p.clone())
            .unwrap_or_default();
        if !gopath::valid_path(&root) || root.contains(['\\', '\0']) {
            return Err(Error::msg("missing or invalid EPUB package path"));
        }
        let data = book.read_raw(&root)?;
        let pkg_root = xml::decode_xml(&data)
            .map_err(|e| Error::msg(format!("parse EPUB package: {e}")))?
            .ok_or_else(|| Error::msg("parse EPUB package: EOF"))?;
        let doc: PackageDocument = package::fill_package(&pkg_root)
            .map_err(|e| Error::msg(format!("parse EPUB package: {e}")))?;
        let pkg_spine = package::parse_package_spine(&data).ok();
        book.root = root.clone();
        book.metadata = metadata::build_metadata(&doc);
        book.title = book.metadata.title.clone();
        book.author = book.metadata.author.clone();
        book.language = book.metadata.language.clone();

        let mut ids: HashMap<String, String> = HashMap::new();
        let mut items_by_id: HashMap<String, ManifestItem> = HashMap::new();
        let mut cover_id = String::new();
        let root_dir = gopath::dir(&root);
        for item in &doc.manifest {
            let properties: Vec<String> =
                item.properties.split_whitespace().map(str::to_string).collect();
            if properties.iter().any(|p| p == "cover-image") {
                cover_id = item.id.clone();
            }
            if item.id.is_empty() || ids.contains_key(&item.id) {
                return Err(Error::msg("missing or duplicate EPUB manifest ID"));
            }
            let bad_url = || Error::msg("invalid EPUB manifest URL");
            let url = gopath::parse_url(&item.href).ok_or_else(bad_url)?;
            if url.is_abs()
                || !url.host.is_empty()
                || !url.raw_query.is_empty()
                || url.path.starts_with('/')
                || url.path.contains(['\\', '\0'])
            {
                return Err(bad_url());
            }
            let name = gopath::join(&root_dir, &url.path);
            if !gopath::valid_path(&name) {
                return Err(Error::msg("EPUB manifest escapes publication"));
            }
            if !book.files.contains_key(&name) {
                return Err(Error::msg(format!("EPUB resource missing: {name}")));
            }
            ids.insert(item.id.clone(), name.clone());
            book.media.insert(name.clone(), item.media_type.clone());
            let mi = ManifestItem {
                id: item.id.clone(),
                href: item.href.clone(),
                path: name,
                media_type: item.media_type.clone(),
                properties,
                fallback: item.fallback.clone(),
                media_overlay: item.media_overlay.clone(),
            };
            book.manifest.push(mi.clone());
            items_by_id.insert(item.id.clone(), mi);
        }
        for item in &book.manifest {
            if !item.fallback.is_empty() && !items_by_id.contains_key(&item.fallback) {
                return Err(Error::msg("invalid EPUB manifest fallback"));
            }
            if !item.media_overlay.is_empty() {
                match items_by_id.get(&item.media_overlay) {
                    Some(o) if o.media_type == "application/smil+xml" => {}
                    _ => return Err(Error::msg("invalid EPUB media-overlay")),
                }
            }
        }
        book.check_resource_budgets(&entries)?;
        book.load_encryption()?;
        if cover_id.is_empty() {
            for meta in &doc.metadata.metas {
                if meta.name.trim() == "cover" {
                    cover_id = meta.content.trim().to_string();
                    break;
                }
            }
        }
        if let Some(name) = ids.get(&cover_id) {
            if book.media.get(name).is_some_and(|m| cover_media(m)) {
                book.cover = name.clone();
            }
        }
        book.rendition = rendition::parse_rendition(&doc);
        for (ref_index, r) in doc.spine.refs.iter().enumerate() {
            let item = items_by_id
                .get(&r.idref)
                .ok_or_else(|| Error::msg("invalid EPUB spine item"))?;
            let resolved = resolve_spine_fallback(item, &items_by_id)?;
            book.spine.push(resolved.path.clone());
            let linear = !r.linear.trim().eq_ignore_ascii_case("no");
            let properties: Vec<String> =
                r.properties.split_whitespace().map(str::to_string).collect();
            let mut spine_item = SpineItem {
                path: resolved.path.clone(),
                media_type: resolved.media_type.clone(),
                linear,
                properties: properties.clone(),
                layout: book.rendition.layout.clone(),
                orientation: book.rendition.orientation.clone(),
                spread: book.rendition.spread.clone(),
                flow: book.rendition.flow.clone(),
                viewport: book.rendition.viewport.clone(),
                page_spread: String::new(),
                spine_step: 6,
                item_ref_step: 2 * (ref_index + 1),
                item_ref_id: r.id.clone(),
            };
            if let Some(ps) = &pkg_spine {
                if let Some(pr) = ps.refs.get(ref_index) {
                    spine_item.spine_step = ps.spine_step;
                    spine_item.item_ref_step = pr.step;
                    if !pr.id.is_empty() {
                        spine_item.item_ref_id = pr.id.clone();
                    }
                }
            }
            rendition::apply_spine_properties(&mut spine_item, &properties);
            book.spine_items.push(spine_item);
        }
        if book.spine.is_empty() {
            return Err(Error::msg("EPUB has no readable chapters"));
        }
        book.build_toc(&doc, &ids);
        Ok(book)
    }

    /// Test helper: a publication with only a manifest media map.
    #[cfg(test)]
    pub(crate) fn with_media(media: &[(&str, &str)]) -> Publication {
        Publication {
            media: media
                .iter()
                .map(|(k, v)| (k.to_string(), v.to_string()))
                .collect(),
            ..Default::default()
        }
    }

    /// Number of spine items (chapters in reading order).
    pub fn spine_len(&self) -> usize {
        self.spine.len()
    }

    /// Media type of a manifest resource ("" when not in the manifest).
    pub fn media_type(&self, name: &str) -> &str {
        self.media.get(name).map(String::as_str).unwrap_or("")
    }

    // Per-class resource limits once the manifest is known: ordinary
    // resources stay at 16 MiB each and 512 MiB total, while manifest
    // audio/video items may be 512 MiB each (512 MiB total media).
    fn check_resource_budgets(&self, entries: &[(String, u64)]) -> Result<()> {
        let (mut ordinary, mut media) = (0u64, 0u64);
        for (raw, size) in entries {
            let name = raw.strip_suffix('/').unwrap_or(raw);
            if let Some(mt) = self.media.get(name) {
                if is_media_type(mt) {
                    if *size > MAX_MEDIA_RESOURCE_BYTES as u64 {
                        return Err(Error::msg("EPUB media resource exceeds size limit"));
                    }
                    media += size;
                    if media > MAX_MEDIA_RESOURCE_BYTES as u64 {
                        return Err(Error::msg(
                            "EPUB media resources exceed total size limit",
                        ));
                    }
                    continue;
                }
            }
            if *size > MAX_RESOURCE_BYTES as u64 {
                return Err(Error::msg("EPUB resource exceeds size limit"));
            }
            ordinary += size;
            if ordinary > MAX_EXPANDED_BYTES {
                return Err(Error::msg("expanded EPUB exceeds size limit"));
            }
        }
        Ok(())
    }

    /// The cover image bytes and media type, or `Error::NotExist`.
    pub fn cover(&self) -> Result<(Vec<u8>, String)> {
        if self.cover.is_empty() {
            return Err(Error::NotExist);
        }
        self.resource(&self.cover)
    }

    /// A manifest resource (de-obfuscated), capped at 16 MiB.
    pub fn resource(&self, name: &str) -> Result<(Vec<u8>, String)> {
        let media = self.media.get(name).ok_or(Error::NotExist)?;
        let data = self.read_with_limit(
            name,
            MAX_RESOURCE_BYTES,
            "EPUB resource exceeds size limit",
        )?;
        Ok((data, media.clone()))
    }

    /// A manifest audio/video resource up to 512 MiB.
    pub fn media_resource(&self, name: &str) -> Result<(Vec<u8>, String)> {
        let media = self
            .media
            .get(name)
            .filter(|m| is_media_type(m))
            .ok_or(Error::NotExist)?;
        let data = self.read_with_limit(
            name,
            MAX_MEDIA_RESOURCE_BYTES,
            "EPUB media resource exceeds size limit",
        )?;
        Ok((data, media.clone()))
    }

    /// Streams a manifest audio/video resource to `w`, enforcing the 512 MiB
    /// media ceiling without buffering the whole resource. Obfuscated
    /// prefixes are de-obfuscated as they pass.
    pub fn copy_media<W: Write>(&self, name: &str, w: &mut W) -> Result<String> {
        let media = self
            .media
            .get(name)
            .filter(|m| is_media_type(m))
            .ok_or(Error::NotExist)?;
        let idx = *self.files.get(name).ok_or(Error::NotExist)?;
        let mut guard = self
            .archive
            .lock()
            .map_err(|_| Error::msg("archive lock poisoned"))?;
        let archive = guard.as_mut().ok_or(Error::NotExist)?;
        let mut reader = archive
            .by_index(idx)
            .map_err(|e| Error::msg(e.to_string()))?;
        let obf = self.obfuscated.get(name);
        let obf_limit = obf.map(Obfuscation::length).unwrap_or(0) as u64;
        let mut total: u64 = 0;
        let mut buf = vec![0u8; 32 * 1024];
        loop {
            let n = reader
                .read(&mut buf)
                .map_err(|e| Error::msg(e.to_string()))?;
            if n == 0 {
                break;
            }
            total += n as u64;
            if total > MAX_MEDIA_RESOURCE_BYTES as u64 {
                return Err(Error::msg("EPUB media resource exceeds size limit"));
            }
            let chunk = &mut buf[..n];
            if let Some(o) = obf {
                if !o.key.is_empty() {
                    let start = total - n as u64;
                    for (i, b) in chunk.iter_mut().enumerate() {
                        let off = start + i as u64;
                        if off >= obf_limit {
                            break;
                        }
                        *b ^= o.key[(off % o.key.len() as u64) as usize];
                    }
                }
            }
            w.write_all(chunk)
                .map_err(|e| Error::msg(e.to_string()))?;
        }
        Ok(media.clone())
    }

    fn read(&self, name: &str) -> Result<Vec<u8>> {
        self.read_with_limit(name, MAX_RESOURCE_BYTES, "EPUB resource exceeds size limit")
    }

    fn read_with_limit(&self, name: &str, limit: usize, limit_err: &str) -> Result<Vec<u8>> {
        let mut data = self.read_raw_limit(name, limit, limit_err)?;
        if let Some(o) = self.obfuscated.get(name) {
            o.apply(&mut data);
        }
        Ok(data)
    }

    fn read_raw(&self, name: &str) -> Result<Vec<u8>> {
        self.read_raw_limit(name, MAX_RESOURCE_BYTES, "EPUB resource exceeds size limit")
    }

    fn read_raw_limit(&self, name: &str, limit: usize, limit_err: &str) -> Result<Vec<u8>> {
        let idx = *self.files.get(name).ok_or(Error::NotExist)?;
        let mut guard = self
            .archive
            .lock()
            .map_err(|_| Error::msg("archive lock poisoned"))?;
        let archive = guard.as_mut().ok_or(Error::NotExist)?;
        let file = archive
            .by_index(idx)
            .map_err(|e| Error::msg(e.to_string()))?;
        let mut data = Vec::new();
        file.take(limit as u64 + 1)
            .read_to_end(&mut data)
            .map_err(|e| Error::msg(e.to_string()))?;
        if data.len() > limit {
            return Err(Error::msg(limit_err));
        }
        Ok(data)
    }
}

fn resolve_spine_fallback(
    item: &ManifestItem,
    items: &HashMap<String, ManifestItem>,
) -> Result<ManifestItem> {
    let mut visited: std::collections::HashSet<String> = std::collections::HashSet::new();
    let mut item = item.clone();
    for _ in 0..=MAX_FALLBACK_DEPTH {
        if !visited.insert(item.id.clone()) {
            return Err(Error::msg("EPUB spine fallback cycle"));
        }
        if item.media_type == "application/xhtml+xml" || item.media_type == "image/svg+xml" {
            return Ok(item);
        }
        if item.fallback.is_empty() {
            return Err(Error::msg("invalid EPUB spine item"));
        }
        item = items
            .get(&item.fallback)
            .cloned()
            .ok_or_else(|| Error::msg("invalid EPUB spine fallback"))?;
    }
    Err(Error::msg("EPUB spine fallback chain is too deep"))
}
