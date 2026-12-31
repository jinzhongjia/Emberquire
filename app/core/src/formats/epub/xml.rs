//! A small XML tokenizer that mirrors Go's `encoding/xml` Decoder (both
//! `Strict: true` and `Strict: false`) closely enough that the EPUB parser
//! accepts and rejects the same documents, plus a tiny DOM used in place of
//! `xml.Unmarshal`.

use std::fmt;

pub const MAX_XML_DEPTH: usize = 128;
pub const MAX_XML_TOKENS: usize = 200_000;

/// Tokenizer / limit error. `Display` matches Go's messages.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct XmlError(pub String);

impl fmt::Display for XmlError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl std::error::Error for XmlError {}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Attr {
    pub prefix: String,
    pub local: String,
    pub value: String,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Token {
    Start {
        prefix: String,
        local: String,
        attrs: Vec<Attr>,
    },
    End {
        prefix: String,
        local: String,
    },
    Text(String),
    Comment,
    ProcInst,
    Directive,
}

type Name = (String, String);

pub struct Decoder<'a> {
    data: &'a [u8],
    pos: usize,
    strict: bool,
    stack: Vec<Name>,
    need_close: Option<Name>,
    err: Option<XmlError>,
    line: usize,
    buf: Vec<u8>,
}

fn is_name_byte(c: u8) -> bool {
    c.is_ascii_alphanumeric() || matches!(c, b'_' | b':' | b'.' | b'-')
}

fn is_first(c: char) -> bool {
    c == ':' || c == '_' || c.is_alphabetic()
}

fn is_second(c: char) -> bool {
    is_first(c)
        || c == '.'
        || c == '-'
        || c == '\u{b7}'
        || c.is_numeric()
        || matches!(c as u32, 0x0300..=0x036F | 0x0483..=0x0486 | 0x0591..=0x05C4 | 0x064B..=0x0652 | 0x0E31..=0x0E4E | 0x3099..=0x309A)
}

fn is_name(b: &[u8]) -> bool {
    let Ok(s) = std::str::from_utf8(b) else {
        return false;
    };
    let mut it = s.chars();
    match it.next() {
        Some(c) if is_first(c) => {}
        _ => return false,
    }
    it.all(|c| is_first(c) || is_second(c))
}

fn in_char_range(c: char) -> bool {
    let r = c as u32;
    r == 0x09
        || r == 0x0A
        || r == 0x0D
        || (0x20..=0xD7FF).contains(&r)
        || (0xE000..=0xFFFD).contains(&r)
        || (0x10000..=0x10FFFF).contains(&r)
}

fn split_name(s: &str) -> Option<Name> {
    if s.matches(':').count() > 1 {
        return None;
    }
    match s.split_once(':') {
        Some((space, local)) if !space.is_empty() && !local.is_empty() => {
            Some((space.to_string(), local.to_string()))
        }
        _ => Some((String::new(), s.to_string())),
    }
}

/// Go `encoding/xml.procInst`: byte-oriented on purpose, so a multi-byte
/// UTF-8 character in the pseudo-instruction can never split a `str` slice.
fn proc_inst(param: &str, s: &str) -> String {
    let param = format!("{param}=");
    let lenp = param.len();
    let pb = param.as_bytes();
    let sb = s.as_bytes();
    let mut i = 0usize;
    let mut sep = 0u8;
    while i < sb.len() {
        let sub = &sb[i..];
        let Some(k) = sub.windows(pb.len()).position(|w| w == pb) else {
            return String::new();
        };
        if lenp + k >= sub.len() {
            return String::new();
        }
        i += lenp + k + 1;
        let c = sub[lenp + k];
        if c == b'\'' || c == b'"' {
            sep = c;
            break;
        }
    }
    if sep == 0 {
        return String::new();
    }
    match sb[i..].iter().position(|&b| b == sep) {
        Some(j) => String::from_utf8_lossy(&sb[i..i + j]).into_owned(),
        None => String::new(),
    }
}

impl<'a> Decoder<'a> {
    pub fn new(data: &'a [u8], strict: bool) -> Self {
        Decoder {
            data,
            pos: 0,
            strict,
            stack: Vec::new(),
            need_close: None,
            err: None,
            line: 1,
            buf: Vec::new(),
        }
    }

    fn syntax(&self, msg: &str) -> XmlError {
        XmlError(format!("XML syntax error on line {}: {}", self.line, msg))
    }

    fn fail<T>(&mut self, e: XmlError) -> Result<T, XmlError> {
        self.err = Some(e.clone());
        Err(e)
    }

    /// Next byte or None at EOF.
    fn getc(&mut self) -> Option<u8> {
        let b = *self.data.get(self.pos)?;
        self.pos += 1;
        if b == b'\n' {
            self.line += 1;
        }
        Some(b)
    }

    fn ungetc(&mut self, b: u8) {
        if b == b'\n' {
            self.line -= 1;
        }
        self.pos -= 1;
    }

    fn mustgetc(&mut self) -> Result<u8, XmlError> {
        match self.getc() {
            Some(b) => Ok(b),
            None => {
                let e = self.syntax("unexpected EOF");
                self.fail(e)
            }
        }
    }

    fn space(&mut self) {
        while let Some(b) = self.getc() {
            if !matches!(b, b' ' | b'\r' | b'\n' | b'\t') {
                self.ungetc(b);
                return;
            }
        }
    }

    /// Reads name bytes into `self.buf`. Ok(false) when no name starts here.
    fn read_name(&mut self) -> Result<bool, XmlError> {
        let b = self.mustgetc()?;
        if b < 0x80 && !is_name_byte(b) {
            self.ungetc(b);
            return Ok(false);
        }
        self.buf.push(b);
        loop {
            let b = self.mustgetc()?;
            if b < 0x80 && !is_name_byte(b) {
                self.ungetc(b);
                break;
            }
            self.buf.push(b);
        }
        Ok(true)
    }

    /// Returns Ok(None) when there is no name (caller reports the context).
    fn name(&mut self) -> Result<Option<String>, XmlError> {
        self.buf.clear();
        if !self.read_name()? {
            return Ok(None);
        }
        if !is_name(&self.buf) {
            let e = self.syntax(&format!(
                "invalid XML name: {}",
                String::from_utf8_lossy(&self.buf)
            ));
            return self.fail(e);
        }
        Ok(Some(String::from_utf8_lossy(&self.buf).into_owned()))
    }

    fn nsname(&mut self) -> Result<Option<Name>, XmlError> {
        match self.name()? {
            None => Ok(None),
            Some(s) => Ok(split_name(&s)),
        }
    }

    fn attrval(&mut self) -> Result<String, XmlError> {
        let b = self.mustgetc()?;
        if b == b'"' || b == b'\'' {
            return self.text(Some(b), false);
        }
        if self.strict {
            let e = self.syntax("unquoted or missing attribute value in element");
            return self.fail(e);
        }
        self.ungetc(b);
        let mut out = Vec::new();
        loop {
            let b = self.mustgetc()?;
            if b.is_ascii_alphanumeric() || matches!(b, b'_' | b':' | b'-') {
                out.push(b);
            } else {
                self.ungetc(b);
                break;
            }
        }
        Ok(String::from_utf8_lossy(&out).into_owned())
    }

    /// Port of Decoder.text: plain text, quoted attribute values (quote is
    /// Some) and CDATA sections (cdata true).
    fn text(&mut self, quote: Option<u8>, cdata: bool) -> Result<String, XmlError> {
        let (mut b0, mut b1) = (0u8, 0u8);
        let mut trunc = 0usize;
        self.buf.clear();
        'input: loop {
            let Some(b) = self.getc() else {
                if cdata {
                    let e = self.syntax("unexpected EOF in CDATA section");
                    return self.fail(e);
                }
                break 'input;
            };
            if quote.is_none() && b0 == b']' && b1 == b']' && b == b'>' {
                if cdata {
                    trunc = 2;
                    break 'input;
                }
                let e = self.syntax("unescaped ]]> not in CDATA section");
                return self.fail(e);
            }
            if b == b'<' && !cdata {
                if quote.is_some() {
                    let e = self.syntax("unescaped < inside quoted string");
                    return self.fail(e);
                }
                self.ungetc(b'<');
                break 'input;
            }
            if let Some(q) = quote {
                if b == q {
                    break 'input;
                }
            }
            if b == b'&' && !cdata {
                let before = self.buf.len();
                self.buf.push(b'&');
                let mut text: Option<String> = None;
                let mut b = self.mustgetc()?;
                if b == b'#' {
                    self.buf.push(b);
                    b = self.mustgetc()?;
                    let mut base = 10u32;
                    if b == b'x' {
                        base = 16;
                        self.buf.push(b);
                        b = self.mustgetc()?;
                    }
                    let start = self.buf.len();
                    while b.is_ascii_digit()
                        || (base == 16 && matches!(b, b'a'..=b'f' | b'A'..=b'F'))
                    {
                        self.buf.push(b);
                        b = self.mustgetc()?;
                    }
                    if b != b';' {
                        self.ungetc(b);
                    } else {
                        let s = String::from_utf8_lossy(&self.buf[start..]).into_owned();
                        self.buf.push(b';');
                        if let Ok(n) = u64::from_str_radix(&s, base) {
                            if n <= 0x10FFFF {
                                // Go's string(rune(n)) yields U+FFFD for
                                // surrogates.
                                text = Some(
                                    char::from_u32(n as u32).unwrap_or('\u{FFFD}').to_string(),
                                );
                            }
                        }
                    }
                } else {
                    self.ungetc(b);
                    // readName appends to buf after the '&'.
                    self.read_name()?;
                    let b = self.mustgetc()?;
                    if b != b';' {
                        self.ungetc(b);
                    } else {
                        let name = self.buf[before + 1..].to_vec();
                        self.buf.push(b';');
                        if is_name(&name) {
                            text = match name.as_slice() {
                                b"lt" => Some("<".into()),
                                b"gt" => Some(">".into()),
                                b"amp" => Some("&".into()),
                                b"apos" => Some("'".into()),
                                b"quot" => Some("\"".into()),
                                _ => None,
                            };
                        }
                    }
                }
                if let Some(t) = text {
                    self.buf.truncate(before);
                    self.buf.extend_from_slice(t.as_bytes());
                    b0 = 0;
                    b1 = 0;
                    continue 'input;
                }
                if !self.strict {
                    b0 = 0;
                    b1 = 0;
                    continue 'input;
                }
                let mut ent = String::from_utf8_lossy(&self.buf[before..]).into_owned();
                if !ent.ends_with(';') {
                    ent.push_str(" (no semicolon)");
                }
                let e = self.syntax(&format!("invalid character entity {ent}"));
                return self.fail(e);
            }
            if b == b'\r' {
                self.buf.push(b'\n');
            } else if b1 == b'\r' && b == b'\n' {
                // \r\n: the \n was already written.
            } else {
                self.buf.push(b);
            }
            b0 = b1;
            b1 = b;
        }
        let end = self.buf.len().saturating_sub(trunc);
        let data = &self.buf[..end];
        match std::str::from_utf8(data) {
            Err(_) => {
                let e = self.syntax("invalid UTF-8");
                self.fail(e)
            }
            Ok(s) => {
                if let Some(c) = s.chars().find(|&c| !in_char_range(c)) {
                    let e = self.syntax(&format!("illegal character code U+{:04X}", c as u32));
                    return self.fail(e);
                }
                Ok(s.to_string())
            }
        }
    }

    /// Returns Ok(None) at clean EOF.
    fn raw_token(&mut self) -> Result<Option<Token>, XmlError> {
        if let Some(e) = &self.err {
            return Err(e.clone());
        }
        if let Some((p, l)) = self.need_close.take() {
            return Ok(Some(Token::End {
                prefix: p,
                local: l,
            }));
        }
        let Some(b) = self.getc() else {
            return Ok(None);
        };
        if b != b'<' {
            self.ungetc(b);
            let t = self.text(None, false)?;
            return Ok(Some(Token::Text(t)));
        }
        let b = self.mustgetc()?;
        match b {
            b'/' => {
                let Some((prefix, local)) = self.nsname()? else {
                    let e = self.syntax("expected element name after </");
                    return self.fail(e);
                };
                self.space();
                let b = self.mustgetc()?;
                if b != b'>' {
                    let e = self.syntax(&format!("invalid characters between </{local} and >"));
                    return self.fail(e);
                }
                Ok(Some(Token::End { prefix, local }))
            }
            b'?' => {
                let Some(target) = self.name()? else {
                    let e = self.syntax("expected target name after <?");
                    return self.fail(e);
                };
                self.space();
                self.buf.clear();
                let mut b0 = 0u8;
                loop {
                    let b = self.mustgetc()?;
                    self.buf.push(b);
                    if b0 == b'?' && b == b'>' {
                        break;
                    }
                    b0 = b;
                }
                let content = String::from_utf8_lossy(&self.buf[..self.buf.len() - 2]).into_owned();
                if target == "xml" {
                    let ver = proc_inst("version", &content);
                    if !ver.is_empty() && ver != "1.0" {
                        let e = XmlError(format!(
                            "xml: unsupported version {ver:?}; only version 1.0 is supported"
                        ));
                        return self.fail(e);
                    }
                    let enc = proc_inst("encoding", &content);
                    if !enc.is_empty() && !enc.eq_ignore_ascii_case("utf-8") {
                        let e = XmlError(format!(
                            "xml: encoding {enc:?} declared but Decoder.CharsetReader is nil"
                        ));
                        return self.fail(e);
                    }
                }
                Ok(Some(Token::ProcInst))
            }
            b'!' => {
                let b = self.mustgetc()?;
                match b {
                    b'-' => {
                        let b = self.mustgetc()?;
                        if b != b'-' {
                            let e = self.syntax("invalid sequence <!- not part of <!--");
                            return self.fail(e);
                        }
                        let (mut b0, mut b1) = (0u8, 0u8);
                        loop {
                            let b = self.mustgetc()?;
                            if b0 == b'-' && b1 == b'-' {
                                if b != b'>' {
                                    let e = self.syntax("invalid sequence \"--\" not allowed in comments");
                                    return self.fail(e);
                                }
                                break;
                            }
                            b0 = b1;
                            b1 = b;
                        }
                        Ok(Some(Token::Comment))
                    }
                    b'[' => {
                        for expect in b"CDATA[" {
                            let b = self.mustgetc()?;
                            if b != *expect {
                                let e = self.syntax("invalid <![ sequence");
                                return self.fail(e);
                            }
                        }
                        let t = self.text(None, true)?;
                        Ok(Some(Token::Text(t)))
                    }
                    _ => {
                        self.skip_directive(b)?;
                        Ok(Some(Token::Directive))
                    }
                }
            }
            _ => {
                self.ungetc(b);
                let Some((prefix, local)) = self.nsname()? else {
                    let e = self.syntax("expected element name after <");
                    return self.fail(e);
                };
                let mut attrs = Vec::new();
                let mut empty = false;
                loop {
                    self.space();
                    let b = self.mustgetc()?;
                    if b == b'/' {
                        empty = true;
                        let b = self.mustgetc()?;
                        if b != b'>' {
                            let e = self.syntax("expected /> in element");
                            return self.fail(e);
                        }
                        break;
                    }
                    if b == b'>' {
                        break;
                    }
                    self.ungetc(b);
                    let Some((aprefix, alocal)) = self.nsname()? else {
                        let e = self.syntax("expected attribute name in element");
                        return self.fail(e);
                    };
                    self.space();
                    let b = self.mustgetc()?;
                    let value;
                    if b != b'=' {
                        if self.strict {
                            let e = self.syntax("attribute name without = in element");
                            return self.fail(e);
                        }
                        self.ungetc(b);
                        value = alocal.clone();
                    } else {
                        self.space();
                        value = self.attrval()?;
                    }
                    attrs.push(Attr {
                        prefix: aprefix,
                        local: alocal,
                        value,
                    });
                }
                if empty {
                    self.need_close = Some((prefix.clone(), local.clone()));
                }
                Ok(Some(Token::Start {
                    prefix,
                    local,
                    attrs,
                }))
            }
        }
    }

    /// Directive body after `<!` whose first byte is `first`.
    fn skip_directive(&mut self, first: u8) -> Result<(), XmlError> {
        let _ = first;
        let mut inquote = 0u8;
        let mut depth = 0i64;
        loop {
            let mut b = self.mustgetc()?;
            if inquote == 0 && b == b'>' && depth == 0 {
                return Ok(());
            }
            'handle: loop {
                if b == inquote {
                    inquote = 0;
                } else if inquote != 0 {
                    // in quotes
                } else if b == b'\'' || b == b'"' {
                    inquote = b;
                } else if b == b'>' {
                    depth -= 1;
                } else if b == b'<' {
                    let s = b"!--";
                    for (i, expect) in s.iter().enumerate() {
                        b = self.mustgetc()?;
                        if b != *expect {
                            let _ = i;
                            depth += 1;
                            continue 'handle;
                        }
                    }
                    let (mut b0, mut b1) = (0u8, 0u8);
                    loop {
                        let b = self.mustgetc()?;
                        if b0 == b'-' && b1 == b'-' && b == b'>' {
                            break;
                        }
                        b0 = b1;
                        b1 = b;
                    }
                }
                break;
            }
        }
    }

    fn pop_element(&mut self, prefix: String, local: String) -> Result<Token, XmlError> {
        let Some((sp, sl)) = self.stack.pop() else {
            let e = self.syntax(&format!("unexpected end element </{local}>"));
            return self.fail(e);
        };
        if sl != local {
            if !self.strict {
                self.need_close = Some((prefix, local));
                return Ok(Token::End {
                    prefix: sp,
                    local: sl,
                });
            }
            let e = self.syntax(&format!("element <{sl}> closed by </{local}>"));
            return self.fail(e);
        }
        if sp != prefix {
            let ns = if prefix.is_empty() {
                "\"\"".to_string()
            } else {
                prefix.clone()
            };
            let e = self.syntax(&format!(
                "element <{sl}> in space {sp} closed by </{local}> in space {ns}"
            ));
            return self.fail(e);
        }
        Ok(Token::End { prefix, local })
    }

    /// Port of Decoder.Token: Ok(None) at clean EOF.
    pub fn token(&mut self) -> Result<Option<Token>, XmlError> {
        let t = match self.raw_token()? {
            Some(t) => t,
            None => {
                if !self.stack.is_empty() {
                    let e = self.syntax("unexpected EOF");
                    return self.fail(e);
                }
                return Ok(None);
            }
        };
        match t {
            Token::Start {
                prefix,
                local,
                attrs,
            } => {
                self.stack.push((prefix.clone(), local.clone()));
                Ok(Some(Token::Start {
                    prefix,
                    local,
                    attrs,
                }))
            }
            Token::End { prefix, local } => Ok(Some(self.pop_element(prefix, local)?)),
            other => Ok(Some(other)),
        }
    }
}

// ---- DOM -----------------------------------------------------------------

#[derive(Debug, Clone, Default)]
#[allow(dead_code)]
pub struct Element {
    pub prefix: String,
    pub local: String,
    pub attrs: Vec<Attr>,
    pub children: Vec<Node>,
}

#[derive(Debug, Clone)]
pub enum Node {
    Element(Element),
    Text(String),
}

impl Element {
    /// Value of the last attribute whose local name matches (what
    /// `xml.Unmarshal` leaves in a struct field).
    pub fn attr(&self, local: &str) -> Option<&str> {
        self.attrs
            .iter()
            .rev()
            .find(|a| a.local == local)
            .map(|a| a.value.as_str())
    }

    /// Value of the first attribute whose local name matches (Go
    /// `attrValue`), or "".
    #[allow(dead_code)]
    pub fn attr_first(&self, local: &str) -> String {
        attr_value(&self.attrs, local)
    }

    /// Concatenated direct character data (`,chardata`).
    pub fn text(&self) -> String {
        let mut out = String::new();
        for c in &self.children {
            if let Node::Text(t) = c {
                out.push_str(t);
            }
        }
        out
    }

    pub fn elements<'a>(&'a self, local: &'a str) -> impl Iterator<Item = &'a Element> + 'a {
        self.children.iter().filter_map(move |c| match c {
            Node::Element(e) if e.local == local => Some(e),
            _ => None,
        })
    }
}

/// Go `attrValue`: first attribute with the given local name, else "".
pub fn attr_value(attrs: &[Attr], local: &str) -> String {
    attrs
        .iter()
        .find(|a| a.local == local)
        .map(|a| a.value.clone())
        .unwrap_or_default()
}

/// Port of `checkXML`: tokenizes the document, enforcing depth and token
/// budgets.
pub fn check_xml(data: &[u8]) -> Result<(), XmlError> {
    scan(data, false).map(|_| ())
}

/// Port of `decodeXML` up to the point of struct filling: validates the whole
/// document and returns the first root element (None when there is none,
/// which `xml.Unmarshal` reports as EOF).
pub fn decode_xml(data: &[u8]) -> Result<Option<Element>, XmlError> {
    scan(data, true)
}

fn scan(data: &[u8], build: bool) -> Result<Option<Element>, XmlError> {
    let mut dec = Decoder::new(data, true);
    let (mut depth, mut tokens) = (0usize, 0usize);
    let mut stack: Vec<Element> = Vec::new();
    let mut root: Option<Element> = None;
    loop {
        let Some(token) = dec.token()? else {
            return Ok(root);
        };
        tokens += 1;
        if tokens > MAX_XML_TOKENS {
            return Err(XmlError("XML document is too complex".into()));
        }
        match token {
            Token::Start {
                prefix,
                local,
                attrs,
            } => {
                depth += 1;
                if depth > MAX_XML_DEPTH {
                    return Err(XmlError("XML nesting is too deep".into()));
                }
                if build && root.is_none() {
                    stack.push(Element {
                        prefix,
                        local,
                        attrs,
                        children: Vec::new(),
                    });
                }
            }
            Token::End { .. } => {
                depth = depth.saturating_sub(1);
                if build && root.is_none() {
                    if let Some(done) = stack.pop() {
                        match stack.last_mut() {
                            Some(parent) => parent.children.push(Node::Element(done)),
                            None => root = Some(done),
                        }
                    }
                }
            }
            Token::Text(t) => {
                if build && root.is_none() {
                    if let Some(parent) = stack.last_mut() {
                        parent.children.push(Node::Text(t));
                    }
                }
            }
            _ => {}
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn strict_rejects_unclosed_and_mismatched() {
        assert!(check_xml(b"<a><b>").is_err());
        assert!(check_xml(b"<a></b>").is_err());
        assert!(check_xml(b"<a>&bogus;</a>").is_err());
        assert!(check_xml(b"<a x=1/>").is_err());
        assert!(check_xml(b"<a x='1'>&amp;&#x41;</a>").is_ok());
        assert!(check_xml(b"<?xml version=\"1.0\" encoding=\"latin1\"?><a/>").is_err());
        assert!(check_xml(b"").is_ok());
    }

    #[test]
    fn lenient_mode_recovers() {
        let mut d = Decoder::new(b"<a><b x=1>&bogus;</a>", false);
        let mut n = 0;
        while let Ok(Some(_)) = d.token() {
            n += 1;
        }
        assert!(n >= 5);
    }

    #[test]
    fn dom_collects_direct_text_only() {
        let e = decode_xml("<a>x<b>y</b>z<!-- c --><![CDATA[w]]></a>".as_bytes())
            .unwrap()
            .unwrap();
        assert_eq!(e.text(), "xzw");
    }

    #[test]
    fn depth_and_tokens_limits() {
        let deep = format!("{}{}", "<x>".repeat(300), "</x>".repeat(300));
        assert!(check_xml(deep.as_bytes()).is_err());
    }

    #[test]
    fn non_ascii_pseudo_instruction_does_not_panic() {
        // Byte slicing inside a multi-byte char used to panic in procInst.
        assert_eq!(proc_inst("version", "version=\"1.0\" encoding=é"), "1.0");
        assert_eq!(proc_inst("version", "version=é"), "");
        assert_eq!(proc_inst("encoding", "encoding=é"), "");
        assert!(check_xml("<?xml version=é?><a/>".as_bytes()).is_ok());
        assert!(check_xml("<?xml encoding=é?><a/>".as_bytes()).is_ok());
        assert!(decode_xml("<?xml version=é encoding=é?><a>x</a>".as_bytes()).unwrap().is_some());
        let mut d = Decoder::new("<?xml version=\"1.0\" encoding=é?><a/>".as_bytes(), true);
        let mut n = 0;
        let mut hit_proc = false;
        while let Ok(Some(tok)) = d.token() {
            n += 1;
            if matches!(tok, Token::ProcInst) {
                hit_proc = true;
            }
        }
        assert!(n > 0 && hit_proc);
    }
}
