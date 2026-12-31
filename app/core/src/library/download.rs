use std::fs;
use std::io::{self, Read};

use super::{BookStore, Cancel, Error, Library, MAX_BOOK_BYTES, Result, copy_hashed, create_dir_private, other};

/// Source of cloud book bytes (Go `sync.Client.DownloadBook`).
pub trait BookDownloader {
    fn download_book(&self, hash: &str) -> Result<Box<dyn Read>>;
}

/// Minimal HTTP client for `GET <base>/books/<hash>` with a bearer token.
/// (Token refresh belongs to the sync port.)
pub struct SyncClient {
    pub base_url: String,
    pub token: String,
}

impl BookDownloader for SyncClient {
    fn download_book(&self, hash: &str) -> Result<Box<dyn Read>> {
        let lower = self.base_url.to_ascii_lowercase();
        if !(lower.starts_with("http://") || lower.starts_with("https://")) {
            return other("sync server URL must be http(s)");
        }
        let agent: ureq::Agent = ureq::Agent::config_builder().http_status_as_error(false).build().into();
        let url = format!("{}/books/{}", self.base_url.trim_end_matches('/'), hash);
        let resp = agent
            .get(&url)
            .header("Authorization", format!("Bearer {}", self.token))
            .call()
            .map_err(|e| Error::Other(e.to_string()))?;
        let status = resp.status().as_u16();
        if status != 200 {
            let mut body = Vec::new();
            let _ = resp.into_body().into_reader().take(1 << 20).read_to_end(&mut body);
            return other(format!("HTTP {status}: {}", String::from_utf8_lossy(&body)));
        }
        Ok(Box::new(resp.into_body().into_reader()))
    }
}

impl<S: BookStore> Library<S> {
    /// Fetches a cloud-only book (empty path), verifies its SHA-256 against
    /// the catalog hash, links it into the library and marks the row local.
    pub fn download(&mut self, client: Option<&dyn BookDownloader>, book_id: &str) -> Result<()> {
        let book = self.store.book(book_id)?;
        if !book.path.is_empty() {
            return Ok(());
        }
        let Some(client) = client else {
            return other("sync is not configured");
        };
        // Must be 64 ASCII hex digits: the hash is used as a path component
        // (`books/<hh>/...`) and compared against the lowercase hex digest.
        if book.hash.len() != 64 || !book.hash.bytes().all(|b| b.is_ascii_hexdigit()) {
            return other("book hash is not a verifiable sha256");
        }
        let body = client.download_book(&book.hash)?;
        let books_dir = self.root.join("books");
        create_dir_private(&books_dir)?;
        let mut temp = tempfile::Builder::new().prefix(".download-").tempfile_in(&books_dir)?;
        let (size, digest) = copy_hashed(body, temp.as_file_mut(), &Cancel::none())?;
        if size == 0 || size > MAX_BOOK_BYTES {
            return other("downloaded book size outside supported range");
        }
        if digest != book.hash {
            return other("downloaded book hash mismatch");
        }
        let ext = format!(".{}", book.format);
        let relative = format!("books/{}/{}{}", &book.hash[..2], book.hash, ext);
        let target = self.root.join(&relative);
        if let Some(dir) = target.parent() {
            create_dir_private(dir)?;
        }
        match fs::hard_link(temp.path(), &target) {
            Ok(()) => {}
            Err(e) if e.kind() == io::ErrorKind::AlreadyExists => {}
            Err(e) => return Err(e.into()),
        }
        Ok(self.store.mark_book_local(book_id, &relative, size as i64)?)
    }
}
