//! SMIL media overlays (port of `smil.go`).

use std::time::Duration;

use super::gopath;
use super::xml::{Attr, Decoder, MAX_XML_TOKENS, Token, check_xml};
use super::{Error, Publication};

pub const MAX_SMIL_DEPTH: usize = 64;

/// A parsed EPUB media overlay SMIL document.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SmilDocument {
    pub version: String,
    pub text_ref: String,
    pub pars: Vec<SmilPar>,
    pub duration: Duration,
}

/// One par (text + audio pair) flattened in document order.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SmilPar {
    pub text_src: String,
    pub text_path: String,
    pub fragment: String,
    pub audio_src: String,
    pub audio_path: String,
    pub audio_media_type: String,
    pub clip_begin: Duration,
    pub clip_end: Duration,
    pub has_clip_begin: bool,
    pub has_clip_end: bool,
}

fn bad_clock(raw: &str) -> Error {
    Error::msg(format!("invalid SMIL clock value {raw:?}"))
}

fn out_of_range(raw: &str) -> Error {
    Error::msg(format!("SMIL clock value out of range {raw:?}"))
}

fn dur_from_nanos(n: i64) -> Duration {
    Duration::from_nanos(n.max(0) as u64)
}

fn parse_clock_int(part: &str) -> Option<i64> {
    if part.is_empty() || !part.bytes().all(|b| b.is_ascii_digit()) {
        return None;
    }
    part.parse::<i64>().ok().filter(|v| *v >= 0)
}

fn parse_clock_seconds(part: &str) -> Option<(i64, f64)> {
    if part.is_empty() {
        return None;
    }
    let (mut whole, mut frac_part) = (part, "");
    if let Some(dot) = part.find('.') {
        if part[dot + 1..].contains('.') {
            return None;
        }
        whole = &part[..dot];
        frac_part = &part[dot + 1..];
        if whole.is_empty() {
            whole = "0";
        }
        if frac_part.is_empty() || !frac_part.bytes().all(|b| b.is_ascii_digit()) {
            return None;
        }
    }
    let sec = parse_clock_int(whole)?;
    if frac_part.is_empty() {
        return Some((sec, 0.0));
    }
    let frac: f64 = format!("0.{frac_part}").parse().ok()?;
    if frac.is_nan() || frac.is_infinite() {
        return None;
    }
    Some((sec, frac))
}

/// Parses SMIL clock values: hh:mm:ss(.fff), mm:ss(.fff), pure seconds
/// numbers, and timecounts with s, ms, min or h units.
pub fn parse_clock_value(raw: &str) -> Result<Duration, Error> {
    let s = raw.trim();
    if s.is_empty() {
        return Err(Error::msg("empty SMIL clock value"));
    }
    const SECOND: f64 = 1e9;
    if s.contains(':') {
        let parts: Vec<&str> = s.split(':').collect();
        if parts.len() != 2 && parts.len() != 3 {
            return Err(bad_clock(raw));
        }
        let (hours, minutes, seconds_part);
        if parts.len() == 3 {
            let h = parse_clock_int(parts[0]).ok_or_else(|| bad_clock(raw))?;
            let m = parse_clock_int(parts[1])
                .filter(|m| *m < 60)
                .ok_or_else(|| bad_clock(raw))?;
            (hours, minutes, seconds_part) = (h, m, parts[2]);
        } else {
            let m = parse_clock_int(parts[0]).ok_or_else(|| bad_clock(raw))?;
            (hours, minutes, seconds_part) = (0, m, parts[1]);
        }
        let (sec, frac) = parse_clock_seconds(seconds_part)
            .filter(|(sec, _)| *sec < 60)
            .ok_or_else(|| bad_clock(raw))?;
        // Go's int64 arithmetic wraps on overflow.
        let whole = hours
            .wrapping_mul(3600)
            .wrapping_add(minutes.wrapping_mul(60))
            .wrapping_add(sec);
        let total = whole as f64 + frac;
        if total < 0.0 || total > i64::MAX as f64 / SECOND {
            return Err(out_of_range(raw));
        }
        return Ok(dur_from_nanos((total * SECOND).round() as i64));
    }
    // Timecount: unsigned decimal with an optional metric suffix.
    let bytes = s.as_bytes();
    let mut i = 0;
    let mut seen_dot = false;
    while i < bytes.len() {
        let c = bytes[i];
        if c.is_ascii_digit() {
            i += 1;
            continue;
        }
        if c == b'.' && !seen_dot {
            seen_dot = true;
            i += 1;
            continue;
        }
        break;
    }
    if i == 0 || &s[..i] == "." {
        return Err(bad_clock(raw));
    }
    let number: f64 = s[..i].parse().map_err(|_| bad_clock(raw))?;
    if number.is_nan() || number.is_infinite() || number < 0.0 {
        return Err(bad_clock(raw));
    }
    let scale = match s[i..].trim().to_lowercase().as_str() {
        "" | "s" => SECOND,
        "ms" => 1e6,
        "min" => 6e10,
        "h" => 3.6e12,
        _ => {
            return Err(Error::msg(format!("invalid SMIL clock unit {raw:?}")));
        }
    };
    let nanos = number * scale;
    if nanos.is_nan() || nanos.is_infinite() || nanos > i64::MAX as f64 {
        return Err(out_of_range(raw));
    }
    Ok(dur_from_nanos(nanos.round() as i64))
}

fn param(attrs: &[Attr], local: &str) -> Option<String> {
    attrs
        .iter()
        .find(|a| a.local.eq_ignore_ascii_case(local))
        .map(|a| a.value.trim().to_string())
}

struct Frame {
    text_ref: String,
    par_index: Option<usize>,
}

/// Parses a SMIL 3.0 media overlay document and resolves its text and
/// audio references against the publication manifest. References outside
/// the manifest, non-text text sources and non-audio audio sources are
/// rejected. Nesting and token budgets are bounded.
pub fn parse_smil(data: &[u8], smil_path: &str, pub_: &Publication) -> Result<SmilDocument, Error> {
    check_xml(data).map_err(|e| Error::msg(e.to_string()))?;
    let mut dec = Decoder::new(data, true);
    let mut doc = SmilDocument::default();
    let mut stack: Vec<Frame> = Vec::new();
    let (mut depth, mut tokens) = (0usize, 0usize);
    let mut saw_root = false;
    loop {
        let token = dec
            .token()
            .map_err(|e| Error::msg(format!("parse SMIL: {e}")))?;
        let Some(token) = token else { break };
        tokens += 1;
        if tokens > MAX_XML_TOKENS {
            return Err(Error::msg("SMIL document is too complex"));
        }
        match token {
            Token::Start { local, attrs, .. } => {
                depth += 1;
                if depth > MAX_SMIL_DEPTH {
                    return Err(Error::msg("SMIL nesting is too deep"));
                }
                let name = local.to_lowercase();
                let (parent_text_ref, parent_par) = match stack.last() {
                    Some(f) => (f.text_ref.clone(), f.par_index),
                    None => (String::new(), None),
                };
                let mut f = Frame {
                    text_ref: parent_text_ref.clone(),
                    par_index: parent_par,
                };
                match name.as_str() {
                    "smil" => {
                        if let Some(v) = param(&attrs, "version") {
                            doc.version = v;
                        }
                        if stack.is_empty() {
                            saw_root = true;
                        }
                    }
                    "body" | "seq" | "par" => {
                        if let Some(raw) = param(&attrs, "textref").filter(|r| !r.is_empty()) {
                            let (resolved, _) =
                                resolve_smil_href(smil_path, &parent_text_ref, &raw).ok_or_else(
                                    || Error::msg(format!("invalid SMIL textref {raw:?}")),
                                )?;
                            pub_.smil_text_resource(&resolved)?;
                            f.text_ref = resolved.clone();
                            if doc.text_ref.is_empty() {
                                doc.text_ref = resolved;
                            }
                        }
                        if name == "par" {
                            doc.pars.push(SmilPar::default());
                            f.par_index = Some(doc.pars.len() - 1);
                        }
                    }
                    "text" => {
                        if let Some(pi) = parent_par.filter(|p| *p < doc.pars.len()) {
                            let raw = param(&attrs, "src")
                                .filter(|r| !r.is_empty())
                                .ok_or_else(|| Error::msg("SMIL text is missing src"))?;
                            let (resolved, fragment) =
                                resolve_smil_href(smil_path, &parent_text_ref, &raw).ok_or_else(
                                    || Error::msg(format!("invalid SMIL text src {raw:?}")),
                                )?;
                            pub_.smil_text_resource(&resolved)?;
                            let par = &mut doc.pars[pi];
                            if par.text_path.is_empty() {
                                par.text_src = raw;
                                par.text_path = resolved;
                                par.fragment = fragment;
                            }
                        }
                    }
                    "audio" => {
                        if let Some(pi) = parent_par.filter(|p| *p < doc.pars.len()) {
                            let raw = param(&attrs, "src")
                                .filter(|r| !r.is_empty())
                                .ok_or_else(|| Error::msg("SMIL audio is missing src"))?;
                            let (resolved, _) =
                                resolve_smil_href(smil_path, &parent_text_ref, &raw).ok_or_else(
                                    || Error::msg(format!("invalid SMIL audio src {raw:?}")),
                                )?;
                            let media_type = pub_.smil_media_resource(&resolved)?;
                            let par = &mut doc.pars[pi];
                            if par.audio_path.is_empty() {
                                par.audio_src = raw;
                                par.audio_path = resolved;
                                par.audio_media_type = media_type;
                                if let Some(b) = param(&attrs, "clipBegin") {
                                    let d = parse_clock_value(&b).map_err(|e| {
                                        Error::msg(format!("SMIL clipBegin: {e}"))
                                    })?;
                                    par.clip_begin = d;
                                    par.has_clip_begin = true;
                                }
                                if let Some(e) = param(&attrs, "clipEnd") {
                                    let d = parse_clock_value(&e)
                                        .map_err(|e| Error::msg(format!("SMIL clipEnd: {e}")))?;
                                    par.clip_end = d;
                                    par.has_clip_end = true;
                                }
                                if par.has_clip_end && par.clip_end < par.clip_begin {
                                    return Err(Error::msg("SMIL clipEnd precedes clipBegin"));
                                }
                                if par.has_clip_end && par.clip_end > doc.duration {
                                    doc.duration = par.clip_end;
                                }
                            }
                        }
                    }
                    _ => {}
                }
                stack.push(f);
            }
            Token::End { .. } => {
                depth = depth
                    .checked_sub(1)
                    .ok_or_else(|| Error::msg("malformed SMIL document"))?;
                stack.pop();
            }
            _ => {}
        }
    }
    if !saw_root {
        return Err(Error::msg("SMIL document has no smil root"));
    }
    if depth != 0 {
        return Err(Error::msg("malformed SMIL document"));
    }
    doc.pars
        .retain(|p| !(p.text_path.is_empty() && p.audio_path.is_empty()));
    Ok(doc)
}

fn resolve_smil_href(smil_path: &str, text_ref: &str, raw: &str) -> Option<(String, String)> {
    let raw = raw.trim();
    if raw.is_empty() || raw.contains(['\\', '\0']) {
        return None;
    }
    let r = gopath::parse_url(raw)?;
    if !r.scheme.is_empty() || !r.host.is_empty() || !r.raw_query.is_empty() {
        return None;
    }
    if r.path.is_empty() {
        if text_ref.is_empty() {
            return None;
        }
        return Some((text_ref.to_string(), r.fragment));
    }
    let mut p = r.path;
    if let Some(unescaped) = gopath::path_unescape(&p) {
        p = unescaped;
    }
    if p.is_empty() || p.starts_with('/') || p.contains(['\\', '\0']) {
        return None;
    }
    let mut base_dir = gopath::dir(smil_path);
    if base_dir == "." {
        base_dir.clear();
    }
    let name = gopath::clean(&gopath::join(&base_dir, &p));
    if !gopath::valid_path(&name) || name == "." || name.starts_with("..") {
        return None;
    }
    Some((name, r.fragment))
}

impl Publication {
    pub(super) fn smil_text_resource(&self, name: &str) -> Result<String, Error> {
        let media = self.media.get(name).ok_or_else(|| {
            Error::msg(format!("SMIL text resource is not in manifest: {name}"))
        })?;
        if media != "application/xhtml+xml" && media != "text/html" {
            return Err(Error::msg(format!(
                "SMIL text resource is not HTML: {name}"
            )));
        }
        Ok(media.clone())
    }

    pub(super) fn smil_media_resource(&self, name: &str) -> Result<String, Error> {
        let media = self.media.get(name).ok_or_else(|| {
            Error::msg(format!("SMIL audio resource is not in manifest: {name}"))
        })?;
        if !media.starts_with("audio/") {
            return Err(Error::msg(format!(
                "SMIL audio resource is not audio: {name}"
            )));
        }
        Ok(media.clone())
    }

    /// Returns the parsed media overlay for spine item `index`, or
    /// `Ok(None)` when the item has no media-overlay attribute.
    pub fn media_overlay_for_spine(&self, index: usize) -> Result<Option<MediaOverlay>, Error> {
        if index >= self.spine.len() {
            return Err(Error::msg(format!("spine index out of range: {index}")));
        }
        let mut cache = self
            .overlays
            .lock()
            .map_err(|_| Error::msg("media overlay cache poisoned"))?;
        if let Some(cached) = cache.get(&index) {
            return cached.clone();
        }
        let result = self.load_overlay(index);
        cache.insert(index, result.clone());
        result
    }

    fn load_overlay(&self, index: usize) -> Result<Option<MediaOverlay>, Error> {
        let spine_path = &self.spine[index];
        let item = self.manifest.iter().find(|m| &m.path == spine_path);
        let Some(item) = item.filter(|i| !i.media_overlay.is_empty()) else {
            return Ok(None);
        };
        let overlay_item = self
            .manifest
            .iter()
            .find(|m| m.id == item.media_overlay)
            .filter(|m| m.media_type == "application/smil+xml")
            .ok_or_else(|| Error::msg("invalid EPUB media-overlay"))?;
        let (data, media_type) = self.resource(&overlay_item.path)?;
        let doc = parse_smil(&data, &overlay_item.path, self)?;
        Ok(Some(MediaOverlay {
            smil_path: overlay_item.path.clone(),
            media_type,
            text_ref: doc.text_ref.clone(),
            active_class: self.metadata.media_active_class.clone(),
            pars: doc.pars.clone(),
            document: doc,
        }))
    }
}

/// The parsed SMIL media overlay associated with one spine item, with the
/// publication's media:active-class styling hint.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct MediaOverlay {
    pub smil_path: String,
    pub media_type: String,
    pub text_ref: String,
    pub active_class: String,
    pub pars: Vec<SmilPar>,
    pub document: SmilDocument,
}
