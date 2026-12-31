use std::fs::File;
use std::io::{self, Read};
use std::path::Path;

use super::{BookStore, Error, Library, MAX_BOOK_BYTES, Result, other};
use crate::model::Book;

pub(crate) const MAX_COVER_BYTES: u64 = 16 * 1024 * 1024;

/// Opens `rel` strictly inside `root` (Go `os.OpenRoot`): absolute paths,
/// `..` escapes and symlinks leaving the root are rejected.
pub(crate) fn open_confined(root: &Path, rel: &str) -> io::Result<File> {
    let denied = || io::Error::new(io::ErrorKind::PermissionDenied, "path escapes library root");
    if rel.is_empty() || Path::new(rel).has_root() || Path::new(rel).is_absolute() {
        return Err(denied());
    }
    let canon_root = root.canonicalize()?;
    let canon = root.join(rel).canonicalize()?;
    if !canon.starts_with(&canon_root) {
        return Err(denied());
    }
    File::open(canon)
}

impl<S: BookStore> Library<S> {
    pub fn open_book(&self, id: &str) -> Result<(Book, File)> {
        let book = self.store.book(id)?;
        let file = open_confined(&self.root, &book.path)?;
        let meta = file.metadata()?;
        if !meta.is_file() || meta.len() > MAX_BOOK_BYTES {
            return other("invalid library file");
        }
        Ok((book, file))
    }

    pub fn cover(&self, id: &str) -> Result<Vec<u8>> {
        let book = self.store.book(id)?;
        if book.cover.is_empty() {
            return Err(Error::Io(io::ErrorKind::NotFound.into()));
        }
        let file = open_confined(&self.root, &book.cover)?;
        let meta = file.metadata()?;
        if !meta.is_file() || meta.len() > MAX_COVER_BYTES {
            return other("invalid cover file");
        }
        let mut data = Vec::new();
        file.take(MAX_COVER_BYTES + 1).read_to_end(&mut data)?;
        if data.len() as u64 > MAX_COVER_BYTES {
            return other("cover file exceeds size limit");
        }
        Ok(data)
    }
}
