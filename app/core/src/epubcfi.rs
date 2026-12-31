//! EPUB Canonical Fragment Identifiers 1.1: parsing, serialization,
//! comparison, and mapping between CFI paths and html5ever DOM trees.
//!
//! This is a port of the Go `internal/epubcfi` package. Numeric offsets and
//! step indexes are `i64` (Go's 64-bit `int`) so that the same range checks
//! apply; offsets into text are UTF-16 code units.
//!
//! Deviations from the Go implementation:
//! * indirection nesting is capped at [`MAX_INDIRECTION_DEPTH`] (recursion
//!   safety on hostile input; real CFIs nest once or twice);
//! * `<template>` contents are not part of the DOM child list (html5ever keeps
//!   them in a separate fragment, x/net/html keeps them as ordinary children).

use std::cmp::Ordering;
use std::fmt;
use std::rc::Rc;

use html5ever::driver::{ParseOpts, parse_document};
use html5ever::tendril::TendrilSink;
use markup5ever_rcdom::{Handle, NodeData, RcDom};
use quick_xml::Reader;
use quick_xml::events::{BytesStart, Event};

/// Maximum number of chained `!` indirections accepted by [`parse`].
pub const MAX_INDIRECTION_DEPTH: usize = 512;

/// Error type for CFI parsing and DOM mapping.
#[derive(Debug, Clone, PartialEq, thiserror::Error)]
pub enum Error {
    /// Syntax error in a CFI string.
    #[error("{0}")]
    Parse(ParseError),
    /// Any other failure (DOM mapping, OPF parsing, ...).
    #[error("{0}")]
    Msg(String),
}

/// A CFI syntax error with position information.
#[derive(Debug, Clone, PartialEq)]
pub struct ParseError {
    pub input: String,
    pub pos: usize,
    pub msg: String,
}

impl fmt::Display for ParseError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "epubcfi: {} at offset {} in {:?}",
            self.msg, self.pos, self.input
        )
    }
}

impl std::error::Error for ParseError {}

fn parse_err<T>(input: &str, pos: usize, msg: &str) -> Result<T, Error> {
    Err(Error::Parse(ParseError {
        input: input.to_string(),
        pos,
        msg: msg.to_string(),
    }))
}

fn msg_err<T>(msg: impl Into<String>) -> Result<T, Error> {
    Err(Error::Msg(msg.into()))
}

/// A parsed EPUB CFI point or simple range.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct Cfi {
    pub path: Path,
    pub range: bool,
    /// Range start local path (relative to `path`).
    pub start: Path,
    /// Range end local path (relative to `path`).
    pub end: Path,
}

/// A sequence of child steps followed optionally by an offset or an
/// indirection (`!`).
#[derive(Debug, Clone, PartialEq, Default)]
pub struct Path {
    pub steps: Vec<Step>,
    pub offset: Option<Offset>,
    pub indirection: Option<Box<Indirection>>,
}

/// The part after `!`: either a relative offset or another path in the
/// referenced document.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct Indirection {
    pub path: Option<Box<Path>>,
    pub offset: Option<Offset>,
}

/// One `/N` child selection with an optional assertion.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct Step {
    pub index: i64,
    pub assertion: Option<Assertion>,
}

/// The content of a bracketed `[..]` assertion. `text` holds a single value
/// for ID assertions or `[pre, post]` for text location assertions.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct Assertion {
    pub text: Vec<String>,
    pub params: Vec<Param>,
}

/// One `;name=csv` assertion parameter.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct Param {
    pub name: String,
    pub values: Vec<String>,
}

/// A trailing location inside the final step: character (`:N`), temporal
/// (`~seconds`) or spatial (`@x:y`) offset, with an optional assertion.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct Offset {
    pub char: Option<i64>,
    pub temporal: Option<f64>,
    pub spatial: Option<Spatial>,
    pub assertion: Option<Assertion>,
}

/// A percentage spatial point (0..100 in both axes).
#[derive(Debug, Clone, Copy, PartialEq, Default)]
pub struct Spatial {
    pub x: f64,
    pub y: f64,
}

impl fmt::Display for Spatial {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}:{}", format_number(self.x), format_number(self.y))
    }
}

fn format_number(v: f64) -> String {
    if v == 0.0 || v.is_nan() || v.is_infinite() {
        return "0".to_string();
    }
    format!("{v}")
}

impl fmt::Display for Cfi {
    /// Renders the CFI in canonical form.
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "epubcfi({}", self.path)?;
        if self.range {
            write!(f, ",{},{}", self.start, self.end)?;
        }
        f.write_str(")")
    }
}

impl fmt::Display for Path {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        for step in &self.steps {
            write!(f, "/{}", step.index)?;
            if let Some(a) = &step.assertion {
                write!(f, "[{a}]")?;
            }
        }
        if self.indirection.is_none()
            && let Some(o) = &self.offset
        {
            write!(f, "{o}")?;
        }
        if let Some(ind) = &self.indirection {
            f.write_str("!")?;
            if let Some(o) = &ind.offset {
                write!(f, "{o}")?;
            } else if let Some(p) = &ind.path {
                write!(f, "{p}")?;
            }
        }
        Ok(())
    }
}

impl fmt::Display for Offset {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        if let Some(c) = self.char {
            write!(f, ":{c}")?;
        } else {
            if let Some(t) = self.temporal {
                write!(f, "~{}", format_number(t))?;
            }
            if let Some(s) = &self.spatial {
                write!(f, "@{s}")?;
            }
        }
        if let Some(a) = &self.assertion {
            write!(f, "[{a}]")?;
        }
        Ok(())
    }
}

impl fmt::Display for Assertion {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self.text.as_slice() {
            [] => {}
            [one] => f.write_str(&escape_value(one))?,
            [a, b, ..] => write!(f, "{},{}", escape_value(a), escape_value(b))?,
        }
        for param in &self.params {
            write!(f, ";{}=", escape_value(&param.name))?;
            for (i, v) in param.values.iter().enumerate() {
                if i > 0 {
                    f.write_str(",")?;
                }
                f.write_str(&escape_value(v))?;
            }
        }
        Ok(())
    }
}

const SPECIAL_CHARS: &str = "^[](),;=";

fn is_special(c: char) -> bool {
    c.is_ascii() && SPECIAL_CHARS.contains(c)
}

fn escape_value(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        if is_special(c) {
            out.push('^');
        }
        out.push(c);
    }
    out
}

impl Assertion {
    /// The first assertion text value (an element ID for step assertions) or "".
    pub fn assertion_id(&self) -> &str {
        self.text.first().map(String::as_str).unwrap_or("")
    }

    /// The value of the `s` parameter ("a" or "b"), if present, else "".
    pub fn side_bias(&self) -> &str {
        for param in &self.params {
            if param.name == "s"
                && let Some(v) = param.values.first()
            {
                return v;
            }
        }
        ""
    }
}

impl Step {
    /// The step's ID assertion, or "".
    pub fn id(&self) -> &str {
        self.assertion
            .as_ref()
            .map(Assertion::assertion_id)
            .unwrap_or("")
    }
}

impl Path {
    /// True when the path has no steps, offset or indirection.
    pub fn empty(&self) -> bool {
        self.steps.is_empty() && self.offset.is_none() && self.indirection.is_none()
    }
}

impl Cfi {
    /// The point path at the start of a point or range CFI (for a range this is
    /// the parent concatenated with the start subpath).
    pub fn start_location(&self) -> Path {
        if !self.range {
            return self.path.clone();
        }
        concat(&self.path, &self.start)
    }

    /// The point path at the end of a range (or the point path of a non-range).
    pub fn end_location(&self) -> Path {
        if !self.range {
            return self.path.clone();
        }
        concat(&self.path, &self.end)
    }
}

/// Parses an `epubcfi(...)` string, including simple ranges.
pub fn parse(input: &str) -> Result<Cfi, Error> {
    const PREFIX: &str = "epubcfi(";
    if !input.starts_with(PREFIX) || !input.ends_with(')') {
        return parse_err(input, 0, "missing epubcfi(...) wrapper");
    }
    let Some(inner) = input.get(PREFIX.len()..input.len() - 1) else {
        return parse_err(input, 0, "missing epubcfi(...) wrapper");
    };
    if inner.is_empty() {
        return parse_err(inner, 0, "empty CFI");
    }
    let mut p = Parser { s: inner, pos: 0 };
    let path = p.parse_path(true, 0)?;
    let mut cfi = Cfi {
        path,
        ..Cfi::default()
    };
    if p.peek() == b',' {
        p.pos += 1;
        cfi.range = true;
        cfi.start = p.parse_local_path()?;
        if p.peek() != b',' {
            return parse_err(inner, p.pos, "expected ',' in range");
        }
        p.pos += 1;
        let end = p.parse_local_path()?;
        if end.empty() {
            return parse_err(inner, p.pos, "empty range end");
        }
        cfi.end = end;
    }
    if p.pos != p.s.len() {
        return parse_err(inner, p.pos, "unexpected trailing characters");
    }
    Ok(cfi)
}

/// Parses `s`, panicking on error (for constants and tests).
pub fn must_parse(s: &str) -> Cfi {
    match parse(s) {
        Ok(c) => c,
        Err(e) => panic!("{e}"),
    }
}

struct Parser<'a> {
    s: &'a str,
    pos: usize,
}

impl Parser<'_> {
    fn peek(&self) -> u8 {
        self.s.as_bytes().get(self.pos).copied().unwrap_or(0)
    }

    fn is_offset_start(&self) -> bool {
        matches!(self.peek(), b':' | b'~' | b'@')
    }

    fn parse_path(&mut self, require_step: bool, depth: usize) -> Result<Path, Error> {
        let mut out = Path::default();
        while self.peek() == b'/' {
            let step = self.parse_step()?;
            out.steps.push(step);
        }
        if self.peek() == b'!' {
            self.pos += 1;
            if self.is_offset_start() {
                let off = self.parse_offset()?;
                out.indirection = Some(Box::new(Indirection {
                    path: None,
                    offset: Some(off),
                }));
                return Ok(out);
            }
            if self.peek() != b'/' {
                return parse_err(self.s, self.pos, "expected offset or path after '!'");
            }
            if depth >= MAX_INDIRECTION_DEPTH {
                return parse_err(self.s, self.pos, "indirection nested too deeply");
            }
            let nested = self.parse_path(true, depth + 1)?;
            out.indirection = Some(Box::new(Indirection {
                path: Some(Box::new(nested)),
                offset: None,
            }));
            return Ok(out);
        }
        if self.is_offset_start() {
            out.offset = Some(self.parse_offset()?);
        }
        if require_step && out.steps.is_empty() {
            return parse_err(self.s, self.pos, "path requires at least one step");
        }
        Ok(out)
    }

    fn parse_local_path(&mut self) -> Result<Path, Error> {
        if self.peek() == b',' || self.peek() == 0 {
            return Ok(Path::default());
        }
        self.parse_path(false, 0)
    }

    fn parse_step(&mut self) -> Result<Step, Error> {
        if self.peek() != b'/' {
            return parse_err(self.s, self.pos, "expected '/'");
        }
        self.pos += 1;
        let index = self.parse_integer()?;
        let mut step = Step {
            index,
            assertion: None,
        };
        if self.peek() == b'[' {
            step.assertion = Some(self.parse_assertion()?);
        }
        Ok(step)
    }

    fn parse_integer(&mut self) -> Result<i64, Error> {
        let start = self.pos;
        while self.peek().is_ascii_digit() {
            self.pos += 1;
        }
        let raw = &self.s[start..self.pos];
        if raw.is_empty() {
            return parse_err(self.s, start, "expected integer");
        }
        if raw.len() > 1 && raw.starts_with('0') {
            return parse_err(self.s, start, "leading zeros are not allowed");
        }
        match raw.parse::<i64>() {
            Ok(v) if v >= 0 => Ok(v),
            _ => parse_err(self.s, start, "invalid integer"),
        }
    }

    fn parse_number(&mut self) -> Result<f64, Error> {
        let start = self.pos;
        while self.peek().is_ascii_digit() || self.peek() == b'.' {
            self.pos += 1;
        }
        let raw = &self.s[start..self.pos];
        if raw.is_empty() {
            return parse_err(self.s, start, "expected number");
        }
        let (int_part, frac_part) = match raw.find('.') {
        None => (raw, ""),
        Some(dot) => (&raw[..dot], &raw[dot + 1..]),
        };
        if let Some(_dot) = raw.find('.') {
            if raw.matches('.').count() != 1 {
                return parse_err(self.s, start, "invalid number");
            }
            if frac_part.is_empty() || frac_part.ends_with('0') {
                return parse_err(self.s, start, "trailing zeros in number");
            }
        }
        if int_part.is_empty() {
            return parse_err(self.s, start, "number requires leading digit");
        }
        if int_part.len() > 1 && int_part.starts_with('0') {
            return parse_err(self.s, start, "leading zeros are not allowed");
        }
        match raw.parse::<f64>() {
            Ok(v) if v.is_finite() && v >= 0.0 => Ok(v),
            _ => parse_err(self.s, start, "invalid number"),
        }
    }

    fn parse_offset(&mut self) -> Result<Offset, Error> {
        let mut off = Offset::default();
        match self.peek() {
            b':' => {
                self.pos += 1;
                off.char = Some(self.parse_integer()?);
            }
            b'~' => {
                self.pos += 1;
                off.temporal = Some(self.parse_number()?);
                if self.peek() == b'@' {
                    off.spatial = Some(self.parse_spatial()?);
                }
            }
            b'@' => off.spatial = Some(self.parse_spatial()?),
            _ => return parse_err(self.s, self.pos, "expected offset"),
        }
        if self.peek() == b'[' {
            off.assertion = Some(self.parse_assertion()?);
        }
        Ok(off)
    }

    fn parse_spatial(&mut self) -> Result<Spatial, Error> {
        if self.peek() != b'@' {
            return parse_err(self.s, self.pos, "expected '@'");
        }
        self.pos += 1;
        let x = self.parse_number()?;
        if self.peek() != b':' {
            return parse_err(self.s, self.pos, "expected ':' in spatial offset");
        }
        self.pos += 1;
        let y = self.parse_number()?;
        if !(0.0..=100.0).contains(&x) || !(0.0..=100.0).contains(&y) {
            return parse_err(self.s, self.pos, "spatial offset out of 0..100");
        }
        Ok(Spatial { x, y })
    }

    fn parse_assertion(&mut self) -> Result<Assertion, Error> {
        if self.peek() != b'[' {
            return parse_err(self.s, self.pos, "expected '['");
        }
        let start = self.pos;
        self.pos += 1;
        let raw_start = self.pos;
        let mut escaped = false;
        let bytes = self.s.as_bytes();
        while self.pos < bytes.len() {
            let c = bytes[self.pos];
            if escaped {
                escaped = false;
                self.pos += 1;
                continue;
            }
            if c == b'^' {
                escaped = true;
                self.pos += 1;
                continue;
            }
            if c == b']' {
                let raw = &self.s[raw_start..self.pos];
                self.pos += 1;
                return parse_assertion_raw(raw);
            }
            if c == b'[' {
                return parse_err(self.s, self.pos, "unescaped '[' in assertion");
            }
            self.pos += 1;
        }
        parse_err(self.s, start, "unterminated assertion")
    }
}

fn parse_assertion_raw(raw: &str) -> Result<Assertion, Error> {
    let parts = split_unescaped(raw, b';');
    let text_part = parts.first().copied().unwrap_or("");
    let param_parts = parts.get(1..).unwrap_or(&[]);
    if text_part.is_empty() && param_parts.is_empty() {
        return parse_err(raw, 0, "empty assertion");
    }
    let mut out = Assertion::default();
    if !text_part.is_empty() {
        let fields = split_unescaped(text_part, b',');
        if fields.len() > 2 {
            return parse_err(raw, 0, "too many assertion text values");
        }
        for field in fields {
            out.text.push(unescape_value(field)?);
        }
    }
    for raw_param in param_parts {
        let Some(eq) = index_unescaped(raw_param, b'=') else {
            return parse_err(raw_param, 0, "parameter missing '='");
        };
        let name = unescape_value(&raw_param[..eq])?;
        if name.is_empty() {
            return parse_err(raw_param, 0, "empty parameter name");
        }
        let mut param = Param {
            name,
            values: Vec::new(),
        };
        for rv in split_unescaped(&raw_param[eq + 1..], b',') {
            param.values.push(unescape_value(rv)?);
        }
        if param.values.is_empty() {
            param.values.push(String::new());
        }
        out.params.push(param);
    }
    Ok(out)
}

/// Splits on an ASCII separator that is not preceded by `^`. Split points are
/// ASCII bytes so every slice is on a char boundary.
fn split_unescaped(raw: &str, sep: u8) -> Vec<&str> {
    let mut parts = Vec::new();
    let mut start = 0;
    let mut escaped = false;
    for (i, &c) in raw.as_bytes().iter().enumerate() {
        if escaped {
            escaped = false;
            continue;
        }
        if c == b'^' {
            escaped = true;
            continue;
        }
        if c == sep {
            parts.push(&raw[start..i]);
            start = i + 1;
        }
    }
    parts.push(&raw[start..]);
    parts
}

fn index_unescaped(raw: &str, sep: u8) -> Option<usize> {
    let mut escaped = false;
    for (i, &c) in raw.as_bytes().iter().enumerate() {
        if escaped {
            escaped = false;
            continue;
        }
        if c == b'^' {
            escaped = true;
            continue;
        }
        if c == sep {
            return Some(i);
        }
    }
    None
}

fn unescape_value(raw: &str) -> Result<String, Error> {
    let mut out: Vec<u8> = Vec::with_capacity(raw.len());
    let mut escaped = false;
    for (i, &c) in raw.as_bytes().iter().enumerate() {
        if escaped {
            if c >= 128 || !SPECIAL_CHARS.as_bytes().contains(&c) {
                return parse_err(raw, i, "invalid escape sequence");
            }
            out.push(c);
            escaped = false;
            continue;
        }
        if c == b'^' {
            escaped = true;
            continue;
        }
        if c < 128 && SPECIAL_CHARS.as_bytes().contains(&c) {
            return parse_err(raw, i, "unescaped special character");
        }
        out.push(c);
    }
    if escaped {
        return parse_err(raw, raw.len(), "trailing escape character");
    }
    // Only ASCII bytes were dropped from valid UTF-8, so this cannot fail.
    String::from_utf8(out).or_else(|_| parse_err(raw, 0, "invalid UTF-8"))
}

/// Appends a relative local path to the tail of `parent`.
pub fn concat(parent: &Path, local: &Path) -> Path {
    let mut out = parent.clone();
    if local.empty() {
        return out;
    }
    let mut depth = 0usize;
    {
        let mut cur = &out;
        while let Some(next) = cur.indirection.as_ref().and_then(|i| i.path.as_deref()) {
            depth += 1;
            cur = next;
        }
    }
    let mut tail = &mut out;
    for _ in 0..depth {
        match tail.indirection.as_mut().and_then(|i| i.path.as_deref_mut()) {
            Some(next) => tail = next,
            None => return out,
        }
    }
    // If parent ended in an indirection with an offset, local cannot extend it.
    if matches!(&tail.indirection, Some(i) if i.offset.is_some()) {
        return out;
    }
    tail.steps.extend(local.steps.iter().cloned());
    if let Some(o) = &local.offset {
        tail.offset = Some(o.clone());
    }
    if let Some(ind) = &local.indirection {
        tail.indirection = Some(ind.clone());
    }
    out
}

/// Orders two CFIs according to the EPUB CFI sorting rules (assertions
/// stripped, parent-prefix order, character offsets, steps, temporal/spatial
/// offsets and indirection ranked in that order). Ranges compare start then end.
pub fn compare(a: &Cfi, b: &Cfi) -> Ordering {
    if a.range || b.range {
        let c = compare_path(&a.start_location(), &b.start_location());
        if c != Ordering::Equal {
            return c;
        }
        if a.range && b.range {
            return compare_path(&a.end_location(), &b.end_location());
        }
        if a.range {
            return Ordering::Greater;
        }
        return Ordering::Less;
    }
    compare_path(&a.path, &b.path)
}

#[derive(Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
enum TokenKind {
    Char,
    Step,
    Temporal,
    Spatial,
    Indirect,
}

struct CmpToken {
    kind: TokenKind,
    val: f64,
    val2: f64,
}

fn path_tokens(p: &Path) -> Vec<CmpToken> {
    let mut out = Vec::new();
    let mut cur = Some(p);
    while let Some(path) = cur {
        cur = None;
        for step in &path.steps {
            out.push(CmpToken {
                kind: TokenKind::Step,
                val: step.index as f64,
                val2: 0.0,
            });
        }
        if let Some(o) = &path.offset {
            append_offset_tokens(&mut out, o);
        }
        if let Some(ind) = &path.indirection {
            out.push(CmpToken {
                kind: TokenKind::Indirect,
                val: 0.0,
                val2: 0.0,
            });
            if let Some(o) = &ind.offset {
                append_offset_tokens(&mut out, o);
            } else if let Some(next) = &ind.path {
                cur = Some(next);
            }
        }
    }
    out
}

fn append_offset_tokens(out: &mut Vec<CmpToken>, off: &Offset) {
    if let Some(c) = off.char {
        out.push(CmpToken {
            kind: TokenKind::Char,
            val: c as f64,
            val2: 0.0,
        });
    }
    if let Some(t) = off.temporal {
        out.push(CmpToken {
            kind: TokenKind::Temporal,
            val: t,
            val2: 0.0,
        });
    }
    if let Some(s) = &off.spatial {
        // y position is more important than x.
        out.push(CmpToken {
            kind: TokenKind::Spatial,
            val: s.y,
            val2: s.x,
        });
    }
}

/// Go-style float ordering: unequal means less-than, otherwise greater.
fn float_cmp(a: f64, b: f64) -> Ordering {
    if a != b {
        if a < b {
            Ordering::Less
        } else {
            Ordering::Greater
        }
    } else {
        Ordering::Equal
    }
}

fn compare_path(a: &Path, b: &Path) -> Ordering {
    let (ta, tb) = (path_tokens(a), path_tokens(b));
    for (x, y) in ta.iter().zip(tb.iter()) {
        if x.kind != y.kind {
            return x.kind.cmp(&y.kind);
        }
        let c = float_cmp(x.val, y.val);
        if c != Ordering::Equal {
            return c;
        }
        let c = float_cmp(x.val2, y.val2);
        if c != Ordering::Equal {
            return c;
        }
    }
    ta.len().cmp(&tb.len())
}

fn units_of(c: char) -> i64 {
    if (c as u32) > 0xFFFF { 2 } else { 1 }
}

/// Number of UTF-16 code units in `s`.
pub fn utf16_len(s: &str) -> i64 {
    s.chars().map(units_of).sum()
}

/// Converts a UTF-16 code unit offset in `s` to a rune (char) offset. An offset
/// in the middle of a surrogate pair maps to the rune containing it.
pub fn rune_index_at_utf16(s: &str, u16: i64) -> (i64, bool) {
    if u16 < 0 {
        return (0, false);
    }
    if u16 == 0 {
        return (0, true);
    }
    let (mut units, mut runes) = (0i64, 0i64);
    for c in s.chars() {
        let w = units_of(c);
        if u16 < units + w {
            return (runes, true);
        }
        if u16 == units + w {
            return (runes + 1, true);
        }
        units += w;
        runes += 1;
    }
    if u16 == units {
        return (runes, true);
    }
    (runes, false)
}

/// Converts a rune (char) offset in `s` to a UTF-16 code unit offset.
pub fn utf16_offset_at_rune(s: &str, runes: i64) -> i64 {
    if runes <= 0 {
        return 0;
    }
    let mut n = 0;
    for (idx, c) in s.chars().enumerate() {
        if idx as i64 >= runes {
            return n;
        }
        n += units_of(c);
    }
    n
}

/// Byte offset in `s` for a UTF-16 code unit offset.
fn byte_offset_at_utf16(s: &str, u16: i64) -> (usize, bool) {
    if u16 < 0 {
        return (0, false);
    }
    if u16 == 0 {
        return (0, true);
    }
    let mut units = 0i64;
    for (i, c) in s.char_indices() {
        let w = units_of(c);
        if u16 < units + w {
            return (i, true); // middle of surrogate pair rounds to rune start
        }
        if u16 == units + w {
            return (i + c.len_utf8(), true);
        }
        units += w;
    }
    if u16 == units {
        return (s.len(), true);
    }
    (s.len(), false)
}

// ---------------------------------------------------------------------------
// OPF package handling

/// One itemref within the OPF spine.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct PackageRef {
    pub step: i64,
    pub id: String,
    pub idref: String,
}

/// The CFI-relevant structure of an OPF package document: the child step of
/// `<spine>` and each `<itemref>` within it.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct Package {
    pub spine_step: i64,
    pub refs: Vec<PackageRef>,
}

struct XmlFrame {
    name: String,
    count: i64,
}

fn local_name_of(start: &BytesStart<'_>) -> String {
    start.local_name().into_inner().to_string()
}

/// Parses an OPF package document far enough to compute CFI package paths
/// (element step positions are counted per XML element children; comments and
/// character data are ignored). Parsing is lenient about mismatched end tags.
pub fn parse_package_xml(data: &[u8]) -> Result<Package, Error> {
    let text = match std::str::from_utf8(data) {
        Ok(t) => t,
        Err(e) => return msg_err(format!("parse OPF package: {e}")),
    };
    let mut reader = Reader::from_str(text);
    reader.config_mut().check_end_names = false;
    let mut stack: Vec<XmlFrame> = Vec::new();
    let mut pkg: Option<Package> = None;
    let mut root_seen = false;
    loop {
        let event = match reader.read_event() {
            Ok(ev) => ev,
            Err(e) => return msg_err(format!("parse OPF package: {e}")),
        };
        let (start, empty) = match &event {
            Event::Eof => break,
            Event::Start(s) => (Some(s), false),
            Event::Empty(s) => (Some(s), true),
            Event::End(_) => {
                stack.pop();
                continue;
            }
            _ => continue,
        };
        let Some(t) = start else { continue };
        let local = local_name_of(t);
        if let Some(parent) = stack.last_mut() {
            parent.count += 1;
            let ordinal = parent.count;
            let depth = stack.len();
            if depth == 1
                && local == "spine"
                && let Some(p) = pkg.as_mut()
            {
                p.spine_step = ordinal * 2;
            }
            if depth == 2
                && stack[0].name == "package"
                && stack[1].name == "spine"
                && local == "itemref"
                && let Some(p) = pkg.as_mut()
            {
                let (mut id, mut idref) = (String::new(), String::new());
                for attr in t.attributes().with_checks(false).flatten() {
                    let key = attr.key.local_name().into_inner().to_string();
                    let value = match attr.normalized_value(quick_xml::XmlVersion::Implicit1_0) {
                        Ok(v) => v.into_owned(),
                        Err(_) => attr.value.to_string(),
                    };
                    match key.as_str() {
                        "id" => id = value,
                        "idref" => idref = value,
                        _ => {}
                    }
                }
                p.refs.push(PackageRef {
                    step: ordinal * 2,
                    id,
                    idref,
                });
            }
        } else if !root_seen && local == "package" {
            root_seen = true;
            pkg = Some(Package::default());
        } else {
            return msg_err(format!("expected package root, got {local:?}"));
        }
        if !empty {
            stack.push(XmlFrame {
                name: local,
                count: 0,
            });
        }
    }
    if !stack.is_empty() {
        return msg_err("parse OPF package: unexpected EOF");
    }
    let Some(pkg) = pkg else {
        return msg_err("missing package element");
    };
    if pkg.spine_step <= 0 {
        return msg_err("missing spine element");
    }
    if pkg.refs.is_empty() {
        return msg_err("spine has no itemref");
    }
    Ok(pkg)
}

impl Package {
    /// The package-side path (`/<spine>/<itemref>`) for spine `index`,
    /// including an ID assertion when the itemref has an id.
    pub fn spine_path(&self, index: i64) -> Result<Path, Error> {
        let Some(r) = usize::try_from(index).ok().and_then(|i| self.refs.get(i)) else {
            return msg_err(format!("spine index {index} out of range"));
        };
        Ok(spine_prefix(self.spine_step, r.step, &r.id))
    }
}

/// Constructs a package path from explicit step values.
pub fn spine_prefix(spine_step: i64, item_step: i64, item_id: &str) -> Path {
    let mut item = Step {
        index: item_step,
        assertion: None,
    };
    if !item_id.is_empty() {
        item.assertion = Some(Assertion {
            text: vec![item_id.to_string()],
            params: Vec::new(),
        });
    }
    Path {
        steps: vec![
            Step {
                index: spine_step,
                assertion: None,
            },
            item,
        ],
        ..Path::default()
    }
}

/// Combines a package spine prefix with an optional content path.
pub fn fragment(prefix: &Path, content: Option<&Path>) -> Cfi {
    let mut p = prefix.clone();
    if let Some(c) = content {
        p.indirection = Some(Box::new(Indirection {
            path: Some(Box::new(c.clone())),
            offset: None,
        }));
    }
    Cfi {
        path: p,
        ..Cfi::default()
    }
}

// ---------------------------------------------------------------------------
// DOM mapping

/// Parses an (X)HTML document with html5 semantics and returns the document
/// node (the Rust analogue of `html.Parse`).
pub fn parse_html(src: &str) -> Handle {
    parse_document(RcDom::default(), ParseOpts::default())
        .one(src)
        .document
}

fn parent_of(n: &Handle) -> Option<Handle> {
    let weak = n.parent.take();
    n.parent.set(weak.clone());
    weak.and_then(|w| w.upgrade())
}

fn children_of(n: &Handle) -> Vec<Handle> {
    n.children.borrow().clone()
}

fn is_element(n: &Handle) -> bool {
    matches!(n.data, NodeData::Element { .. })
}

fn tag_name(n: &Handle) -> Option<String> {
    match &n.data {
        NodeData::Element { name, .. } => Some(name.local.to_string()),
        _ => None,
    }
}

fn attr_value(n: &Handle, pred: impl Fn(&str) -> bool) -> Option<String> {
    match &n.data {
        NodeData::Element { attrs, .. } => attrs
            .borrow()
            .iter()
            .find(|a| pred(&a.name.local))
            .map(|a| a.value.to_string()),
        _ => None,
    }
}

/// The element's `id` (or `xml:id`) attribute value, or "".
pub fn node_id(n: &Handle) -> String {
    attr_value(n, |k| k.eq_ignore_ascii_case("id") || k.eq_ignore_ascii_case("xml:id"))
        .unwrap_or_default()
}

/// First element in document order (the node itself if it is an element).
fn root_element(doc: &Handle) -> Option<Handle> {
    let mut stack = vec![doc.clone()];
    while let Some(n) = stack.pop() {
        if is_element(&n) {
            return Some(n);
        }
        stack.extend(children_of(&n).into_iter().rev());
    }
    None
}

fn element_children(parent: &Handle) -> Vec<Handle> {
    children_of(parent).into_iter().filter(is_element).collect()
}

fn element_index_in(parent: &Handle, child: &Handle) -> i64 {
    let mut idx = 0;
    for c in parent.children.borrow().iter() {
        if is_element(c) {
            idx += 1;
            if Rc::ptr_eq(c, child) {
                return idx;
            }
        }
    }
    0
}

fn step_for_element(parent: &Handle, child: &Handle) -> Step {
    let id = node_id(child);
    Step {
        index: element_index_in(parent, child) * 2,
        assertion: (!id.is_empty()).then(|| Assertion {
            text: vec![id],
            params: Vec::new(),
        }),
    }
}

fn is_ancestor(ancestor: &Handle, node: &Handle) -> bool {
    let mut cur = Some(node.clone());
    while let Some(n) = cur {
        if Rc::ptr_eq(&n, ancestor) {
            return true;
        }
        cur = parent_of(&n);
    }
    false
}

fn element_path(doc: &Handle, target: &Handle) -> Result<Path, Error> {
    let Some(root) = root_element(doc) else {
        return msg_err("document has no root element");
    };
    if !is_ancestor(&root, target) {
        return msg_err("node is not in document");
    }
    let mut rev = Vec::new();
    let mut n = target.clone();
    while !Rc::ptr_eq(&n, &root) {
        let parent = match parent_of(&n) {
            Some(p) if !matches!(p.data, NodeData::Document) => p,
            _ => return msg_err("node is outside root element"),
        };
        let step = step_for_element(&parent, &n);
        if step.index <= 0 {
            return msg_err("failed to index element");
        }
        rev.push(step);
        n = parent;
    }
    rev.reverse();
    Ok(Path {
        steps: rev,
        ..Path::default()
    })
}

struct TextSpan {
    node: Handle,
    text: String,
    utf16_start: i64,
}

struct TextChunk {
    step: i64,
    text: String,
    spans: Vec<TextSpan>,
}

fn text_data(n: &Handle) -> Option<String> {
    match &n.data {
        NodeData::Text { contents } => Some(contents.borrow().to_string()),
        _ => None,
    }
}

/// Lists the odd text chunks of `parent` (n+1 chunks for n element children)
/// and their constituent text nodes, concatenating adjacent text nodes while
/// ignoring comments and other non text/element nodes.
fn text_chunks(parent: &Handle) -> Vec<TextChunk> {
    let kids = children_of(parent);
    let elems = kids.iter().filter(|c| is_element(c)).count();
    let mut chunks: Vec<TextChunk> = (0..=elems)
        .map(|i| TextChunk {
            step: 2 * i as i64 + 1,
            text: String::new(),
            spans: Vec::new(),
        })
        .collect();
    let mut cur = 0usize;
    for c in &kids {
        if is_element(c) {
            cur += 1;
        } else if let Some(data) = text_data(c) {
            let idx = cur.min(chunks.len() - 1);
            let ch = &mut chunks[idx];
            let start = utf16_len(&ch.text);
            ch.text.push_str(&data);
            ch.spans.push(TextSpan {
                node: c.clone(),
                text: data,
                utf16_start: start,
            });
        }
    }
    chunks
}

/// Builds a content-document-relative [`Path`] pointing at `target`. For a text
/// node `offset` is a UTF-16 offset within that node; for an element node it is
/// an optional character offset applied to that element (e.g. img alt text),
/// zero meaning no offset.
pub fn node_path(doc: &Handle, target: &Handle, offset: i64) -> Result<Path, Error> {
    if offset < 0 {
        return msg_err("negative character offset");
    }
    match &target.data {
        NodeData::Element { .. } => {
            let mut p = element_path(doc, target)?;
            if offset > 0 {
                p.offset = Some(Offset {
                    char: Some(offset),
                    ..Offset::default()
                });
            }
            Ok(p)
        }
        NodeData::Text { .. } => {
            let Some(parent) = parent_of(target) else {
                return msg_err("text node has no parent");
            };
            let mut parent_path = element_path(doc, &parent)?;
            for ch in text_chunks(&parent) {
                for sp in &ch.spans {
                    if !Rc::ptr_eq(&sp.node, target) {
                        continue;
                    }
                    if offset > utf16_len(&sp.text) {
                        return msg_err("character offset exceeds text length");
                    }
                    parent_path.steps.push(Step {
                        index: ch.step,
                        assertion: None,
                    });
                    parent_path.offset = Some(Offset {
                        char: Some(sp.utf16_start + offset),
                        ..Offset::default()
                    });
                    return Ok(parent_path);
                }
            }
            msg_err("text node not found in parent")
        }
        _ => msg_err("unsupported target node type"),
    }
}

/// Element path of `n` in `doc`; the same as `node_path(doc, n, 0)`.
pub fn node_path_for_element(doc: &Handle, n: &Handle) -> Result<Path, Error> {
    node_path(doc, n, 0)
}

/// The result of resolving a CFI content path in a DOM document.
#[derive(Debug, Clone)]
pub struct Location {
    /// Element or text node.
    pub node: Handle,
    /// UTF-16 offset within `node` for text targets; element offset otherwise.
    pub offset: i64,
    /// Full text chunk when `is_text`.
    pub text: String,
    /// UTF-16 offset within the text chunk.
    pub chunk_offset: i64,
    pub is_text: bool,
    /// Go's `Virtual`: the path ended on a virtual (before first / after last) step.
    pub is_virtual: bool,
    pub temporal: Option<f64>,
    pub spatial: Option<Spatial>,
}

impl Location {
    fn new(node: Handle) -> Self {
        Location {
            node,
            offset: 0,
            text: String::new(),
            chunk_offset: 0,
            is_text: false,
            is_virtual: false,
            temporal: None,
            spatial: None,
        }
    }
}

fn collapse_space(s: &str) -> String {
    s.split_whitespace().collect::<Vec<_>>().join(" ")
}

/// Resolves a content-document-relative path into a DOM node and offset. It
/// returns the corrected path (using ID assertions to relocate elements after
/// document edits) and an error if the target cannot be found.
pub fn resolve_point(doc: &Handle, path: &Path) -> Result<(Location, Path), Error> {
    let Some(root) = root_element(doc) else {
        return msg_err("document has no root element");
    };
    if path.indirection.is_some() {
        return msg_err("content path cannot contain indirection");
    }
    let mut cur = root.clone();
    let mut corrected = Path::default();
    let mut chunk: Option<TextChunk> = None;
    let n_steps = path.steps.len();
    for (i, step) in path.steps.iter().enumerate() {
        if step.index < 0 {
            return msg_err("negative step index");
        }
        if chunk.is_some() {
            return msg_err("steps after text chunk");
        }
        if step.index % 2 == 0 {
            if step.index == 0 {
                corrected.steps.push(step.clone());
                if i != n_steps - 1 {
                    return msg_err("cannot descend from virtual step 0");
                }
                let mut loc = Location::new(cur);
                loc.is_virtual = true;
                return Ok((loc, corrected));
            }
            let elems = element_children(&cur);
            let last_even = elems.len() as i64 * 2;
            if step.index == last_even + 2 {
                corrected.steps.push(step.clone());
                if i != n_steps - 1 {
                    return msg_err("cannot descend from virtual final step");
                }
                let mut loc = Location::new(cur);
                loc.is_virtual = true;
                return Ok((loc, corrected));
            }
            let n = step.index / 2;
            let candidate = if n >= 1 && n <= elems.len() as i64 {
                elems.get(n as usize - 1).cloned()
            } else {
                None
            };
            let want_id = step.id();
            if !want_id.is_empty() {
                if let Some(c) = &candidate
                    && node_id(c) == want_id
                {
                    cur = c.clone();
                    corrected.steps.push(step.clone());
                    continue;
                }
                let Some(found) = find_element_by_id(&root, want_id) else {
                    return msg_err(format!("ID assertion {want_id:?} not found"));
                };
                corrected = element_path(doc, &found)?;
                cur = found;
                continue;
            }
            let Some(c) = candidate else {
                return msg_err(format!("element step /{} out of range", step.index));
            };
            cur = c;
            corrected.steps.push(step.clone());
            continue;
        }
        let mut chunks = text_chunks(&cur);
        let chunk_idx = (step.index - 1) / 2;
        if chunk_idx < 0 || chunk_idx >= chunks.len() as i64 {
            return msg_err(format!("text step /{} out of range", step.index));
        }
        chunk = Some(chunks.swap_remove(chunk_idx as usize));
        corrected.steps.push(step.clone());
    }

    let off = path.offset.as_ref();
    if let Some(chunk) = chunk {
        let mut char_offset = 0;
        if let Some(o) = off {
            match o.char {
                Some(c) if o.temporal.is_none() && o.spatial.is_none() => char_offset = c,
                _ => return msg_err("text step requires character offset"),
            }
        }
        if char_offset < 0 || char_offset > utf16_len(&chunk.text) {
            return msg_err("character offset out of range");
        }
        match off {
            Some(o) if o.assertion.as_ref().is_some_and(|a| !a.text.is_empty()) => {
                let a = o.assertion.as_ref().cloned().unwrap_or_default();
                let pre = a.text[0].as_str();
                let post = a.text.get(1).map(String::as_str).unwrap_or("");
                if !text_assertion_matches(&chunk.text, char_offset, pre, post) {
                    match find_text_assertion(&chunk.text, pre, post) {
                        Some(adjusted) => {
                            char_offset = adjusted;
                            corrected.offset = Some(Offset {
                                char: Some(char_offset),
                                assertion: Some(a.clone()),
                                ..Offset::default()
                            });
                        }
                        None => return msg_err("text location assertion mismatch"),
                    }
                } else {
                    let mut cp = o.clone();
                    cp.char = Some(char_offset);
                    corrected.offset = Some(cp);
                }
            }
            Some(o) => {
                let mut cp = o.clone();
                cp.char = Some(char_offset);
                corrected.offset = Some(cp);
            }
            None => {
                corrected.offset = Some(Offset {
                    char: Some(char_offset),
                    ..Offset::default()
                });
            }
        }
        let Some((node, local)) = text_node_at_chunk_offset(&chunk, char_offset) else {
            return msg_err("character offset out of range");
        };
        let loc = Location {
            node,
            offset: local,
            text: chunk.text,
            chunk_offset: char_offset,
            is_text: true,
            is_virtual: false,
            temporal: None,
            spatial: None,
        };
        return Ok((loc, corrected));
    }

    let mut loc = Location::new(cur.clone());
    if let Some(o) = off {
        if let Some(c) = o.char {
            if tag_name(&cur).is_some_and(|t| t.eq_ignore_ascii_case("img")) {
                let alt = attr_value(&cur, |k| k.eq_ignore_ascii_case("alt")).unwrap_or_default();
                if c > utf16_len(&alt) {
                    return msg_err("img alt offset out of range");
                }
            }
            loc.offset = c;
        }
        loc.temporal = o.temporal;
        loc.spatial = o.spatial;
        corrected.offset = Some(o.clone());
    }
    Ok((loc, corrected))
}

fn text_node_at_chunk_offset(ch: &TextChunk, offset: i64) -> Option<(Handle, i64)> {
    let last = ch.spans.last()?;
    for (i, sp) in ch.spans.iter().enumerate() {
        let start = sp.utf16_start;
        let len = utf16_len(&sp.text);
        let end = start + len;
        if offset < end || (offset == end && i == ch.spans.len() - 1) {
            let local = (offset - start).clamp(0, len);
            return Some((sp.node.clone(), local));
        }
    }
    Some((last.node.clone(), utf16_len(&last.text)))
}

fn find_element_by_id(root: &Handle, id: &str) -> Option<Handle> {
    if id.is_empty() {
        return None;
    }
    let mut stack = vec![root.clone()];
    while let Some(n) = stack.pop() {
        if is_element(&n) && node_id(&n) == id {
            return Some(n);
        }
        stack.extend(children_of(&n).into_iter().rev());
    }
    None
}

fn text_assertion_matches(text: &str, char_offset: i64, pre: &str, post: &str) -> bool {
    let (bo, ok) = byte_offset_at_utf16(text, char_offset);
    if !ok {
        return false;
    }
    if !pre.is_empty() && !collapse_space(&text[..bo]).ends_with(&collapse_space(pre)) {
        return false;
    }
    if !post.is_empty() && !collapse_space(&text[bo..]).starts_with(&collapse_space(post)) {
        return false;
    }
    true
}

fn find_text_assertion(text: &str, pre: &str, post: &str) -> Option<i64> {
    let needle = format!("{pre}{post}");
    if needle.is_empty() {
        return Some(0);
    }
    let idx = text.find(&needle)?;
    Some(utf16_len(&text[..idx + pre.len()]))
}

#[cfg(test)]
mod tests;
