//! Font de-obfuscation and DRM detection (port of `obfuscation.go`).

use super::gopath;
use super::xml::{Decoder, Token, attr_value, MAX_XML_DEPTH, MAX_XML_TOKENS};
use super::{Error, Publication};

pub const IDPF_ALGORITHM: &str = "http://www.idpf.org/2008/embedding";
pub const ADOBE_ALGORITHM: &str = "http://ns.adobe.com/pdf/enc#RC";
pub const IDPF_XOR_BYTES: usize = 1040;
pub const ADOBE_XOR_BYTES: usize = 1024;
const ADOBE_KEY_BYTES: usize = 16;
const ENCRYPTION_XML: &str = "META-INF/encryption.xml";
const MAX_ENCRYPT_ENTRY: usize = 1000;

#[derive(Debug, Clone, Default)]
pub struct Obfuscation {
    pub algorithm: String,
    pub key: Vec<u8>,
}

impl Obfuscation {
    /// Number of leading bytes the algorithm obfuscates.
    pub fn length(&self) -> usize {
        match self.algorithm.as_str() {
            IDPF_ALGORITHM => IDPF_XOR_BYTES,
            ADOBE_ALGORITHM => ADOBE_XOR_BYTES,
            _ => 0,
        }
    }

    /// XORs the obfuscated prefix of `data` in place.
    pub fn apply(&self, data: &mut [u8]) {
        let limit = self.length().min(data.len());
        if self.length() == 0 || self.key.is_empty() {
            return;
        }
        for (i, b) in data.iter_mut().take(limit).enumerate() {
            *b ^= self.key[i % self.key.len()];
        }
    }
}

pub fn has_rights_file(has: impl Fn(&str) -> bool) -> bool {
    ["META-INF/rights.xml", "META-INF/license.lcpl", "license.lcpl"]
        .iter()
        .any(|n| has(n))
}

struct EncryptionEntry {
    algorithm: String,
    uri: String,
}

fn parse_encryption(data: &[u8]) -> Result<Vec<EncryptionEntry>, Error> {
    let mut dec = Decoder::new(data, true);
    let mut entries: Vec<EncryptionEntry> = Vec::new();
    let mut current: Option<EncryptionEntry> = None;
    let mut in_data = false;
    let (mut depth, mut tokens) = (0usize, 0usize);
    loop {
        let token = dec
            .token()
            .map_err(|e| Error::msg(format!("parse EPUB encryption: {e}")))?;
        let Some(token) = token else { break };
        tokens += 1;
        if tokens > MAX_XML_TOKENS {
            return Err(Error::msg("EPUB encryption.xml is too complex"));
        }
        match token {
            Token::Start { local, attrs, .. } => {
                depth += 1;
                if depth > MAX_XML_DEPTH {
                    return Err(Error::msg("EPUB encryption.xml nesting is too deep"));
                }
                match local.as_str() {
                    "EncryptedData" => {
                        if in_data {
                            return Err(Error::msg("malformed EPUB encryption.xml"));
                        }
                        if entries.len() >= MAX_ENCRYPT_ENTRY {
                            return Err(Error::msg("EPUB encryption.xml has too many entries"));
                        }
                        in_data = true;
                        current = Some(EncryptionEntry {
                            algorithm: String::new(),
                            uri: String::new(),
                        });
                    }
                    "EncryptionMethod" => {
                        let algorithm = attr_value(&attrs, "Algorithm").trim().to_string();
                        if algorithm != IDPF_ALGORITHM && algorithm != ADOBE_ALGORITHM {
                            return Err(Error::drm(format!(
                                "unsupported encryption algorithm {algorithm:?}"
                            )));
                        }
                        if in_data {
                            if let Some(c) = current.as_mut() {
                                c.algorithm = algorithm;
                            }
                        }
                    }
                    "CipherReference" => {
                        if in_data {
                            if let Some(c) = current.as_mut() {
                                c.uri = attr_value(&attrs, "URI");
                            }
                        }
                    }
                    _ => {}
                }
            }
            Token::End { local, .. } => {
                depth = depth.saturating_sub(1);
                if local == "EncryptedData" && in_data {
                    if let Some(c) = current.take() {
                        entries.push(c);
                    }
                    in_data = false;
                }
            }
            _ => {}
        }
    }
    for entry in &entries {
        if entry.algorithm.is_empty() {
            return Err(Error::drm("encrypted resource has no encryption method"));
        }
        if entry.uri.is_empty() {
            return Err(Error::msg("EPUB encryption entry is missing a resource"));
        }
    }
    Ok(entries)
}

fn resolve_container_path(raw: &str) -> Result<String, Error> {
    let bad = || Error::msg("invalid EPUB encryption resource path");
    let url = gopath::parse_url(raw).ok_or_else(bad)?;
    if url.is_abs()
        || !url.host.is_empty()
        || !url.raw_query.is_empty()
        || !url.fragment.is_empty()
        || url.path.starts_with('/')
        || url.path.contains(['\\', '\0'])
    {
        return Err(bad());
    }
    let unescaped = gopath::path_unescape(&url.path).ok_or_else(bad)?;
    if unescaped.starts_with('/') || unescaped.contains(['\\', '\0']) {
        return Err(bad());
    }
    let name = gopath::clean(&unescaped);
    if !gopath::valid_path(&name) {
        return Err(bad());
    }
    Ok(name)
}

fn strip_ws(s: &str) -> String {
    s.chars().filter(|c| !c.is_whitespace()).collect()
}

fn idpf_key(identifier: &str) -> Result<Vec<u8>, Error> {
    let cleaned = strip_ws(identifier);
    if cleaned.is_empty() {
        return Err(Error::msg(
            "EPUB font obfuscation requires a unique identifier",
        ));
    }
    Ok(sha1(cleaned.as_bytes()).to_vec())
}

fn adobe_key(identifier: &str) -> Result<Vec<u8>, Error> {
    let bad = || Error::msg("invalid EPUB unique identifier for Adobe font obfuscation");
    let mut value = strip_ws(identifier);
    if value.len() >= 9 && value.as_bytes()[..9].eq_ignore_ascii_case(b"urn:uuid:") {
        value = value[9..].to_string();
    }
    let value = value.replace('-', "");
    if value.len() != ADOBE_KEY_BYTES * 2 {
        return Err(bad());
    }
    let key = hex::decode(&value).map_err(|_| bad())?;
    if key.len() != ADOBE_KEY_BYTES {
        return Err(bad());
    }
    Ok(key)
}

impl Publication {
    pub(super) fn load_encryption(&mut self) -> Result<(), Error> {
        if !self.files.contains_key(ENCRYPTION_XML) {
            return Ok(());
        }
        let data = self.read_raw(ENCRYPTION_XML)?;
        let entries = parse_encryption(&data)?;
        for entry in entries {
            let name = resolve_container_path(&entry.uri)?;
            if !self.files.contains_key(&name) {
                return Err(Error::msg(format!(
                    "EPUB encrypted resource missing: {name}"
                )));
            }
            let key = match entry.algorithm.as_str() {
                IDPF_ALGORITHM => idpf_key(&self.metadata.identifier)?,
                ADOBE_ALGORITHM => adobe_key(&self.metadata.identifier)?,
                other => {
                    return Err(Error::drm(format!(
                        "unsupported encryption algorithm {other:?}"
                    )));
                }
            };
            self.obfuscated.insert(
                name,
                Obfuscation {
                    algorithm: entry.algorithm,
                    key,
                },
            );
        }
        Ok(())
    }
}

/// SHA-1 (RFC 3174); only used for IDPF font key derivation, as the crate
/// does not depend on a sha1 implementation.
pub fn sha1(data: &[u8]) -> [u8; 20] {
    let mut h: [u32; 5] = [0x6745_2301, 0xEFCD_AB89, 0x98BA_DCFE, 0x1032_5476, 0xC3D2_E1F0];
    let mut msg = data.to_vec();
    msg.push(0x80);
    while msg.len() % 64 != 56 {
        msg.push(0);
    }
    msg.extend_from_slice(&((data.len() as u64).wrapping_mul(8)).to_be_bytes());
    for chunk in msg.chunks(64) {
        let mut w = [0u32; 80];
        for (i, word) in chunk.chunks(4).enumerate() {
            w[i] = u32::from_be_bytes([word[0], word[1], word[2], word[3]]);
        }
        for i in 16..80 {
            w[i] = (w[i - 3] ^ w[i - 8] ^ w[i - 14] ^ w[i - 16]).rotate_left(1);
        }
        let [mut a, mut b, mut c, mut d, mut e] = h;
        for (i, wi) in w.iter().enumerate() {
            let (f, k) = match i {
                0..=19 => ((b & c) | (!b & d), 0x5A82_7999),
                20..=39 => (b ^ c ^ d, 0x6ED9_EBA1),
                40..=59 => ((b & c) | (b & d) | (c & d), 0x8F1B_BCDC),
                _ => (b ^ c ^ d, 0xCA62_C1D6u32),
            };
            let t = a
                .rotate_left(5)
                .wrapping_add(f)
                .wrapping_add(e)
                .wrapping_add(k)
                .wrapping_add(*wi);
            e = d;
            d = c;
            c = b.rotate_left(30);
            b = a;
            a = t;
        }
        h[0] = h[0].wrapping_add(a);
        h[1] = h[1].wrapping_add(b);
        h[2] = h[2].wrapping_add(c);
        h[3] = h[3].wrapping_add(d);
        h[4] = h[4].wrapping_add(e);
    }
    let mut out = [0u8; 20];
    for (i, v) in h.iter().enumerate() {
        out[i * 4..i * 4 + 4].copy_from_slice(&v.to_be_bytes());
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sha1_known_vectors() {
        assert_eq!(hex::encode(sha1(b"abc")), "a9993e364706816aba3e25717850c26c9cd0d89d");
        assert_eq!(hex::encode(sha1(b"")), "da39a3ee5e6b4b0d3255bfef95601890afd80709");
        assert_eq!(
            hex::encode(sha1(b"abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq")),
            "84983e441c3bd26ebaae4aa1f95129e5e54670f1"
        );
        assert_eq!(
            hex::encode(sha1(b"The quick brown fox jumps over the lazy dog")),
            "2fd4e1c67a2d28fced849ee1bb76e7391b93eb12"
        );
    }
}
