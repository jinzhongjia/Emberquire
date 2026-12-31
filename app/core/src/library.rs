//! The on-disk library: import, download, open, cover and info (port of Go
//! `internal/library`).
//!
//! Layout: `<root>/books/<hh>/<sha256><ext>` for book files and
//! `<root>/covers/<sha256><ext>` for covers. The book ID is the content hash.
//!
//! Differences from Go worth knowing:
//! * `context.Context` becomes [`Cancel`], a cloneable cancellation flag.
//! * The store is abstracted by [`BookStore`] (implemented for
//!   [`crate::store::Store`]) so the library does not depend on store
//!   internals that are still being aligned.
//! * Formats other than EPUB go through the [`FormatImporter`] hook.

mod download;
mod info;
mod open;
mod url;

#[cfg(test)]
mod fixtures;
#[cfg(test)]
mod tests;

use std::fs::{self, File};
use std::io::{self, Read, Seek, SeekFrom, Write};
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use sha2::{Digest, Sha256};

use crate::formats::epub;
use crate::model::Book;
use crate::store::{self, Store};

pub use download::{BookDownloader, SyncClient};
pub use info::{AccessibilityInfo, BookInfo};

pub const MAX_BOOK_BYTES: u64 = 200 * 1024 * 1024;

/// `(chunk_id, title_path, text)` as accepted by [`Store::add_book`].
pub type Chunk = (String, String, String);

#[derive(Debug, thiserror::Error)]
pub enum Error {
    #[error("{0}")]
    Io(#[from] io::Error),
    #[error("{0}")]
    Store(#[from] store::Error),
    #[error("{0}")]
    Epub(#[from] epub::Error),
    #[error("operation cancelled")]
    Cancelled,
    #[error("{0}")]
    Other(String),
}

pub type Result<T> = std::result::Result<T, Error>;

pub(crate) fn other<T>(msg: impl Into<String>) -> Result<T> {
    Err(Error::Other(msg.into()))
}

/// Equivalent of the Go `context.Context` cancellation used by import.
#[derive(Debug, Clone, Default)]
pub struct Cancel(Option<Arc<AtomicBool>>);

impl Cancel {
    /// A token that can never be cancelled (`context.Background()`).
    pub fn none() -> Self {
        Cancel(None)
    }
    pub fn new() -> Self {
        Cancel(Some(Arc::new(AtomicBool::new(false))))
    }
    pub fn cancel(&self) {
        if let Some(flag) = &self.0 {
            flag.store(true, Ordering::SeqCst);
        }
    }
    pub fn is_cancelled(&self) -> bool {
        self.0.as_ref().is_some_and(|f| f.load(Ordering::SeqCst))
    }
    /// `ctx.Err()`.
    pub fn check(&self) -> Result<()> {
        if self.is_cancelled() { Err(Error::Cancelled) } else { Ok(()) }
    }
}

/// The store operations the library needs.
pub trait BookStore {
    fn book(&self, id: &str) -> store::Result<Book>;
    /// `false` when a book with the same hash already exists.
    fn add_book(&mut self, book: &Book, chunks: &[Chunk]) -> store::Result<bool>;
    /// Records that a cloud-only book now has its file on this device.
    fn mark_book_local(&mut self, id: &str, path: &str, size: i64) -> store::Result<()>;
}

impl BookStore for Store {
    fn book(&self, id: &str) -> store::Result<Book> {
        Store::book(self, id)
    }
    fn add_book(&mut self, book: &Book, chunks: &[Chunk]) -> store::Result<bool> {
        Store::add_book(self, book, chunks)
    }
    fn mark_book_local(&mut self, _id: &str, _path: &str, _size: i64) -> store::Result<()> {
        // TODO(store alignment): Store has no `mark_book_local` yet (Go
        // `MarkBookLocal`: UPDATE books SET path=?, size=? WHERE id=?). Wire
        // it here once store.rs exposes it.
        Err(store::Error::Sqlite(rusqlite::Error::InvalidParameterName("Store::mark_book_local is not available yet".into())))
    }
}

/// Result of importing a non-EPUB format.
#[derive(Debug, Default, Clone)]
pub struct Imported {
    pub title: String,
    pub author: String,
    pub cover: Vec<u8>,
    /// With leading dot (".png"); empty means no cover.
    pub cover_ext: String,
    pub chunks: Vec<Chunk>,
}

/// Hook for formats other than EPUB (PDF, TXT, MD, HTML, MOBI/AZW3, CBZ,
/// CBR, FB2). `ext` is the lowercased extension with the dot, `file` is
/// positioned at offset 0, `default_title` is the file name stem.
pub trait FormatImporter: Send + Sync {
    fn import(&self, ext: &str, file: &mut File, size: u64, default_title: &str, cancel: &Cancel) -> Result<Imported>;
}

/// Default importer until the other format ports land.
pub struct Unsupported;

impl FormatImporter for Unsupported {
    fn import(&self, ext: &str, _: &mut File, _: u64, _: &str, _: &Cancel) -> Result<Imported> {
        other(format!("importing {ext} files is not supported yet"))
    }
}

pub struct Library<S: BookStore = Store> {
    pub(crate) root: PathBuf,
    pub store: S,
    importer: Box<dyn FormatImporter>,
}

const SUPPORTED: [&str; 12] =
    [".epub", ".pdf", ".txt", ".mobi", ".azw3", ".cbz", ".cbr", ".fb2", ".md", ".markdown", ".html", ".htm"];

fn cover_extension(media: &str) -> &'static str {
    match media {
        "image/png" => ".png",
        "image/jpeg" => ".jpg",
        "image/gif" => ".gif",
        "image/webp" => ".webp",
        _ => "",
    }
}

/// Go `filepath.Ext` (unix separators).
pub(crate) fn go_ext(p: &str) -> &str {
    for (i, c) in p.char_indices().rev() {
        if c == '/' {
            break;
        }
        if c == '.' {
            return &p[i..];
        }
    }
    ""
}

/// Go `filepath.Base` (unix separators).
pub(crate) fn go_base(p: &str) -> &str {
    if p.is_empty() {
        return ".";
    }
    let t = p.trim_end_matches('/');
    if t.is_empty() {
        return "/";
    }
    t.rsplit('/').next().unwrap_or(t)
}

pub(crate) fn create_dir_private(path: &Path) -> io::Result<()> {
    let mut b = fs::DirBuilder::new();
    b.recursive(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::DirBuilderExt;
        b.mode(0o700);
    }
    b.create(path)
}

fn write_private(path: &Path, data: &[u8]) -> io::Result<()> {
    let mut o = fs::OpenOptions::new();
    o.write(true).create(true).truncate(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        o.mode(0o600);
    }
    o.open(path)?.write_all(data)
}

/// Copies at most `MAX_BOOK_BYTES + 1` bytes while hashing, checking `cancel`
/// before every read. Returns (size, hex sha256).
pub(crate) fn copy_hashed(src: impl Read, dst: &mut impl Write, cancel: &Cancel) -> Result<(u64, String)> {
    let mut src = src.take(MAX_BOOK_BYTES + 1);
    let mut hash = Sha256::new();
    let mut buf = vec![0u8; 64 * 1024];
    let mut size = 0u64;
    loop {
        cancel.check()?;
        let n = match src.read(&mut buf) {
            Ok(0) => break,
            Ok(n) => n,
            Err(e) if e.kind() == io::ErrorKind::Interrupted => continue,
            Err(e) => return Err(e.into()),
        };
        hash.update(&buf[..n]);
        dst.write_all(&buf[..n])?;
        size += n as u64;
    }
    Ok((size, hex::encode(hash.finalize())))
}

fn now_ms() -> i64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_millis() as i64)
        .unwrap_or(0)
}

impl<S: BookStore> Library<S> {
    pub fn new(root: impl Into<PathBuf>, store: S) -> Self {
        Library { root: root.into(), store, importer: Box::new(Unsupported) }
    }

    /// Plugs in the importer for non-EPUB formats.
    pub fn with_importer(mut self, importer: impl FormatImporter + 'static) -> Self {
        self.importer = Box::new(importer);
        self
    }

    /// Imports a local book; `Ok(false)` when it was already in the library.
    pub fn import(&mut self, cancel: &Cancel, path: &Path) -> Result<bool> {
        let path_str = path.to_string_lossy();
        let ext = go_ext(&path_str).to_lowercase();
        if !SUPPORTED.contains(&ext.as_str()) {
            return other("import supports EPUB, PDF, TXT, MD, HTML, MOBI, AZW3, CBZ, CBR and FB2 only");
        }
        let source = File::open(path)?;
        let meta = source.metadata()?;
        if !meta.is_file() || meta.len() == 0 || meta.len() > MAX_BOOK_BYTES {
            return other("book must be a regular nonempty file of at most 200 MiB");
        }
        let books_dir = self.root.join("books");
        create_dir_private(&books_dir)?;
        // Dropped (and therefore removed) on every exit path.
        let mut temp = tempfile::Builder::new().prefix(".import-").tempfile_in(&books_dir)?;
        let (size, digest) = copy_hashed(source, temp.as_file_mut(), cancel)?;
        if size == 0 || size > MAX_BOOK_BYTES {
            return other("book size outside supported range");
        }
        let base = go_base(&path_str);
        let default_title = base[..base.len() - go_ext(base).len()].to_string();
        temp.as_file_mut().seek(SeekFrom::Start(0))?;
        let imported = if ext == ".epub" {
            import_epub(temp.as_file_mut(), size, &default_title, cancel)?
        } else {
            self.importer.import(&ext, temp.as_file_mut(), size, &default_title, cancel)?
        };
        temp.as_file().sync_all()?;

        let format = match ext.trim_start_matches('.') {
            "azw3" => "mobi",
            "markdown" => "md",
            "htm" => "html",
            f => f,
        }
        .to_string();
        let relative = format!("books/{}/{}{}", &digest[..2], digest, ext);
        let target = self.root.join(&relative);
        if let Some(dir) = target.parent() {
            create_dir_private(dir)?;
        }
        match fs::hard_link(temp.path(), &target) {
            Ok(()) => {}
            Err(e) if e.kind() == io::ErrorKind::AlreadyExists => {}
            Err(e) => return Err(e.into()),
        }
        let mut cover_path = String::new();
        if !imported.cover.is_empty() && !imported.cover_ext.is_empty() {
            cover_path = format!("covers/{digest}{}", imported.cover_ext);
            create_dir_private(&self.root.join("covers"))?;
            write_private(&self.root.join(&cover_path), &imported.cover)?;
        }
        // The book ID is its content hash: every device that imports the
        // same file derives the same entity ID, so synced progress, marks
        // and memberships converge instead of orphaning under remote IDs.
        let book = Book {
            id: digest.clone(),
            hash: digest,
            format,
            path: relative,
            size: size as i64,
            title: imported.title,
            author: imported.author,
            cover: cover_path,
            added_at: now_ms(),
        };
        Ok(self.store.add_book(&book, &imported.chunks)?)
    }
}

fn import_epub(file: &mut File, size: u64, default_title: &str, cancel: &Cancel) -> Result<Imported> {
    let publication = epub::Publication::open(&*file, size)?;
    let mut out = Imported { title: default_title.to_string(), ..Default::default() };
    if !publication.metadata.title.is_empty() {
        out.title = publication.metadata.title.clone();
    } else if !publication.title.is_empty() {
        out.title = publication.title.clone();
    }
    out.author = publication.metadata.author.clone();
    if out.author.is_empty() {
        out.author = publication.author.clone();
    }
    if let Ok((data, media)) = publication.cover() {
        out.cover = data;
        out.cover_ext = cover_extension(&media).to_string();
    }
    let mut labels = std::collections::HashMap::new();
    for entry in &publication.toc {
        if !labels.contains_key(&entry.index) {
            let label = entry.label.trim();
            if !label.is_empty() {
                labels.insert(entry.index, label.to_string());
            }
        }
    }
    for (i, name) in publication.spine.iter().enumerate() {
        cancel.check()?;
        if let Ok(text) = publication.text(name) {
            if !text.is_empty() {
                let label = labels.get(&i).cloned().unwrap_or_else(|| name.clone());
                out.chunks.push((i.to_string(), label, text));
            }
        }
    }
    Ok(out)
}
