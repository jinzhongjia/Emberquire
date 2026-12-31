use std::fs::File;
use std::io::Write;
use std::path::Path;
use std::time::Duration;

use super::{BookStore, Cancel, Error, Library, MAX_BOOK_BYTES, Result, copy_hashed, go_base, go_ext, other};

const BAD_SCHEME: &str = "只支持 http/https 链接";

/// Percent-decodes `s`; `None` on a malformed escape (Go `url.Parse` fails).
fn unescape(s: &str) -> Option<String> {
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'%' {
            let hex = b.get(i + 1..i + 3)?;
            let v = u8::from_str_radix(std::str::from_utf8(hex).ok()?, 16).ok()?;
            out.push(v);
            i += 3;
        } else {
            out.push(b[i]);
            i += 1;
        }
    }
    Some(String::from_utf8_lossy(&out).into_owned())
}

/// True when every `%` in `s` starts a two-hex-digit escape.
fn escapes_valid(s: &str) -> bool {
    let b = s.as_bytes();
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'%' {
            let ok = b.get(i + 1).is_some_and(u8::is_ascii_hexdigit)
                && b.get(i + 2).is_some_and(u8::is_ascii_hexdigit);
            if !ok {
                return false;
            }
            i += 3;
        } else {
            i += 1;
        }
    }
    true
}

/// Returns the decoded URL path when `raw` is a valid http(s) URL with a host
/// (mirrors the parts of Go `url.Parse` that `ImportURL` observes: control
/// characters, whitespace in the authority, and bad escapes in path/fragment
/// are rejected; spaces in the path and raw query strings are accepted).
pub(crate) fn parse_http_path(raw: &str) -> Option<String> {
    if raw.chars().any(|c| c.is_control()) {
        return None;
    }
    let lower = raw.to_ascii_lowercase();
    let rest = if lower.starts_with("https://") {
        &raw[8..]
    } else if lower.starts_with("http://") {
        &raw[7..]
    } else {
        return None;
    };
    let end = rest.find(['/', '?', '#']).unwrap_or(rest.len());
    let authority = &rest[..end];
    if authority.chars().any(char::is_whitespace) {
        return None;
    }
    let host = authority.rsplit('@').next().unwrap_or("");
    if host.is_empty() || host.starts_with(':') {
        return None;
    }
    let tail = &rest[end..];
    let path_end = tail.find(['?', '#']).unwrap_or(tail.len());
    if let Some(frag) = tail.find('#').map(|i| &tail[i + 1..]) {
        if !escapes_valid(frag) {
            return None;
        }
    }
    unescape(&tail[..path_end])
}

/// Percent-encodes bytes a request URI cannot carry (non-ASCII, spaces...).
pub(crate) fn encode_for_request(raw: &str) -> String {
    let mut out = String::with_capacity(raw.len());
    for &b in raw.as_bytes() {
        if b >= 0x80 || b <= 0x20 || b"\"<>\\^`{|}".contains(&b) {
            out.push_str(&format!("%{b:02X}"));
        } else {
            out.push(b as char);
        }
    }
    out
}

/// `filename` parameter of a Content-Disposition value (Go
/// `mime.ParseMediaType`; `None` where Go returns an error).
pub(crate) fn content_disposition_filename(header: &str) -> Option<String> {
    let mut parts = split_params(header).into_iter();
    let media = parts.next()?;
    let media = media.trim();
    if media.is_empty() || media.chars().any(|c| c.is_whitespace() || "()<>@,;:\\\"[]?=".contains(c)) {
        return None;
    }
    let mut plain: Option<String> = None;
    let mut extended: Option<String> = None;
    for p in parts {
        let p = p.trim();
        if p.is_empty() {
            continue;
        }
        let (k, v) = p.split_once('=')?;
        let k = k.trim().to_ascii_lowercase();
        let v = v.trim();
        let value = if let Some(q) = v.strip_prefix('"') {
            let mut s = String::new();
            let mut chars = q.chars();
            loop {
                match chars.next()? {
                    '"' => break,
                    '\\' => s.push(chars.next()?),
                    c => s.push(c),
                }
            }
            s
        } else {
            v.to_string()
        };
        match k.as_str() {
            "filename" => plain = Some(value),
            "filename*" => {
                let mut it = value.splitn(3, '\'');
                let (cs, _lang, data) = (it.next()?, it.next()?, it.next()?);
                if cs.eq_ignore_ascii_case("utf-8") || cs.eq_ignore_ascii_case("us-ascii") {
                    extended = unescape(data);
                }
            }
            _ => {}
        }
    }
    extended.or(plain)
}

fn split_params(s: &str) -> Vec<String> {
    let (mut out, mut cur, mut quoted, mut esc) = (vec![], String::new(), false, false);
    for c in s.chars() {
        if esc {
            esc = false;
        } else if quoted && c == '\\' {
            esc = true;
        } else if c == '"' {
            quoted = !quoted;
        } else if c == ';' && !quoted {
            out.push(std::mem::take(&mut cur));
            continue;
        }
        cur.push(c);
    }
    out.push(cur);
    out
}

impl<S: BookStore> Library<S> {
    /// Downloads a book over HTTP(S) and feeds it through the validated
    /// [`Library::import`] path. The URL must end in a supported extension or
    /// provide one via Content-Disposition.
    pub fn import_url(&mut self, cancel: &Cancel, raw_url: &str) -> Result<bool> {
        let Some(path) = parse_http_path(raw_url) else {
            return other(BAD_SCHEME);
        };
        let mut ext = go_ext(&path).to_lowercase();
        let agent: ureq::Agent = ureq::Agent::config_builder()
            .http_status_as_error(false)
            .timeout_global(Some(Duration::from_secs(5 * 60)))
            .build()
            .into();
        cancel.check()?;
        let resp = agent.get(&encode_for_request(raw_url)).call().map_err(|e| Error::Other(e.to_string()))?;
        let status = resp.status().as_u16();
        if status != 200 {
            return other(format!("下载失败：HTTP {status}"));
        }
        if ext.is_empty() {
            let header = resp.headers().get("content-disposition").and_then(|v| v.to_str().ok()).unwrap_or("");
            if let Some(name) = content_disposition_filename(header) {
                ext = go_ext(&name).to_lowercase();
            }
        }
        if ext.is_empty() {
            return other("无法从链接判断文件格式");
        }
        // Keep the URL basename so the imported title stays meaningful.
        let mut name: String = go_base(&path).chars().filter(|&c| c != '/' && c != '\0').collect();
        if go_ext(&name).is_empty() {
            name = format!("download{ext}");
        }
        let dir = tempfile::Builder::new().prefix("emberquire-url-").tempdir()?;
        let file_path = dir.path().join(&name);
        let mut source = File::create(&file_path)?;
        let (size, _) = copy_hashed(resp.into_body().into_reader(), &mut source, cancel)?;
        source.flush()?;
        drop(source);
        if size == 0 || size > MAX_BOOK_BYTES {
            return other("book size outside supported range");
        }
        self.import(cancel, Path::new(&file_path))
    }
}
