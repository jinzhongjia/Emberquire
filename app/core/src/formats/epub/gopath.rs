//! Ports of the small Go standard-library pieces the EPUB code relies on:
//! `path`, `io/fs.ValidPath` and the subset of `net/url` we need.

/// Go `fs.ValidPath`.
pub fn valid_path(name: &str) -> bool {
    if name == "." {
        return true;
    }
    if name.is_empty() {
        return false;
    }
    for elem in name.split('/') {
        if elem.is_empty() || elem == "." || elem == ".." {
            return false;
        }
    }
    true
}

/// Go `path.Clean`.
pub fn clean(p: &str) -> String {
    if p.is_empty() {
        return ".".into();
    }
    let rooted = p.starts_with('/');
    let mut out: Vec<&str> = Vec::new();
    for seg in p.split('/') {
        match seg {
            "" | "." => {}
            ".." => {
                if let Some(last) = out.last() {
                    if *last != ".." {
                        out.pop();
                        continue;
                    }
                }
                if !rooted {
                    out.push("..");
                }
            }
            s => out.push(s),
        }
    }
    let joined = out.join("/");
    if rooted {
        format!("/{joined}")
    } else if joined.is_empty() {
        ".".into()
    } else {
        joined
    }
}

/// Go `path.Dir`.
pub fn dir(p: &str) -> String {
    let i = p.rfind('/').map(|i| i + 1).unwrap_or(0);
    clean(&p[..i])
}

/// Go `path.Join` with two elements.
pub fn join(a: &str, b: &str) -> String {
    let parts: Vec<&str> = [a, b].into_iter().filter(|s| !s.is_empty()).collect();
    if parts.is_empty() {
        return String::new();
    }
    clean(&parts.join("/"))
}

/// Result of Go `url.Parse` (only the fields EPUB code reads).
#[derive(Debug, Default, Clone)]
pub struct Url {
    pub scheme: String,
    pub host: String,
    /// Decoded path.
    pub path: String,
    pub raw_query: String,
    /// Decoded fragment.
    pub fragment: String,
}

impl Url {
    pub fn is_abs(&self) -> bool {
        !self.scheme.is_empty()
    }
}

fn unhex(c: u8) -> Option<u8> {
    match c {
        b'0'..=b'9' => Some(c - b'0'),
        b'a'..=b'f' => Some(c - b'a' + 10),
        b'A'..=b'F' => Some(c - b'A' + 10),
        _ => None,
    }
}

/// Go `url.unescape` for path / fragment (no '+' handling). None on a bad
/// escape.
fn unescape(s: &str) -> Option<String> {
    if !s.contains('%') {
        return Some(s.to_string());
    }
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'%' {
            if i + 2 >= b.len() {
                return None;
            }
            let (h, l) = (unhex(b[i + 1])?, unhex(b[i + 2])?);
            out.push(h << 4 | l);
            i += 3;
        } else {
            out.push(b[i]);
            i += 1;
        }
    }
    Some(String::from_utf8_lossy(&out).into_owned())
}

/// Go `url.PathUnescape`.
pub fn path_unescape(s: &str) -> Option<String> {
    unescape(s)
}

fn get_scheme(raw: &str) -> Option<Result<(String, &str), ()>> {
    // Returns None for "no scheme" (caller keeps the whole string).
    for (i, c) in raw.char_indices() {
        match c {
            'a'..='z' | 'A'..='Z' => {}
            '0'..='9' | '+' | '-' | '.' => {
                if i == 0 {
                    return None;
                }
            }
            ':' => {
                if i == 0 {
                    return Some(Err(()));
                }
                return Some(Ok((raw[..i].to_ascii_lowercase(), &raw[i + 1..])));
            }
            _ => return None,
        }
    }
    None
}

/// Go `url.Parse` (non-request form). Returns None where Go returns an
/// error. Host parsing is simplified: any authority with a non-empty host
/// is reported through `host`; malformed hosts are errors in Go and are
/// rejected here as well (callers reject both).
pub fn parse_url(raw: &str) -> Option<Url> {
    if raw.bytes().any(|b| b < 0x20 || b == 0x7f) {
        return None;
    }
    let (rest, frag) = match raw.split_once('#') {
        Some((r, f)) => (r, Some(f)),
        None => (raw, None),
    };
    let mut url = Url::default();
    let mut rest = rest;
    match get_scheme(rest) {
        Some(Err(())) => return None,
        Some(Ok((scheme, r))) => {
            url.scheme = scheme;
            rest = r;
        }
        None => {}
    }
    if rest.ends_with('?') && rest.matches('?').count() == 1 {
        rest = &rest[..rest.len() - 1];
    } else if let Some((r, q)) = rest.split_once('?') {
        url.raw_query = q.to_string();
        rest = r;
    }
    if !rest.starts_with('/') {
        if !url.scheme.is_empty() {
            // Opaque URL: no path.
            if let Some(f) = frag {
                url.fragment = unescape(f)?;
            }
            return Some(url);
        }
        let seg = rest.split('/').next().unwrap_or("");
        if seg.contains(':') {
            return None;
        }
    }
    let mut path = rest;
    if (!url.scheme.is_empty() || !rest.starts_with("///")) && rest.starts_with("//") {
        let after = &rest[2..];
        let (authority, p) = match after.find('/') {
            Some(i) => (&after[..i], &after[i..]),
            None => (after, ""),
        };
        let host = match authority.rfind('@') {
            Some(i) => &authority[i + 1..],
            None => authority,
        };
        if let Some(i) = host.rfind(':') {
            let port = &host[i + 1..];
            if !port.bytes().all(|b| b.is_ascii_digit()) && !host.ends_with(']') {
                return None;
            }
        }
        url.host = host.to_string();
        path = p;
    }
    url.path = unescape(path)?;
    if let Some(f) = frag {
        url.fragment = unescape(f)?;
    }
    Some(url)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn path_ops() {
        assert_eq!(dir("OPS/book.opf"), "OPS");
        assert_eq!(dir("book.opf"), ".");
        assert_eq!(join(".", "a/b"), "a/b");
        assert_eq!(join("OPS", "../x"), "x");
        assert_eq!(join("OPS", ""), "OPS");
        assert_eq!(clean("a//b/./c/.."), "a/b");
        assert!(valid_path("a/b") && valid_path(".") && !valid_path("../a") && !valid_path("/a"));
        assert!(!valid_path("") && !valid_path("a//b") && !valid_path("a/"));
    }

    #[test]
    fn url_parse() {
        let u = parse_url("chapters/%E7%AC%AC.xhtml#frag%20x").unwrap();
        assert_eq!(u.path, "chapters/第.xhtml");
        assert_eq!(u.fragment, "frag x");
        assert!(parse_url("https://example.invalid/x").unwrap().is_abs());
        assert_eq!(parse_url("//host/x").unwrap().host, "host");
        assert!(parse_url("a:b/c").unwrap().is_abs());
        assert!(parse_url("1a:b").is_none());
        assert!(parse_url("a%zz").is_none());
        assert!(parse_url("a%2").is_none());
        assert_eq!(parse_url("a.xhtml?x=1").unwrap().raw_query, "x=1");
        assert_eq!(parse_url("a.xhtml?").unwrap().raw_query, "");
        assert_eq!(parse_url("#only").unwrap().path, "");
    }
}
