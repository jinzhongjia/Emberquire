//! Readable-text extraction (port of `text.go`).

use html5ever::{ParseOpts, parse_document, tendril::TendrilSink};
use markup5ever_rcdom::{Handle, NodeData, RcDom};

use super::{Error, Publication};

const MAX_CHAPTER_TEXT: usize = 1 << 20;

impl Publication {
    /// Returns the readable text of a manifest resource, skipping scripts,
    /// styles and markup, for indexing and search. MathML contributes its
    /// alttext/annotation or linearized form, never raw MathML tokens.
    pub fn text(&self, name: &str) -> Result<String, Error> {
        let data = self.read(name)?;
        Ok(html_text(&data))
    }
}

/// Extracts the text of an HTML document the way the Go walker does.
pub fn html_text(data: &[u8]) -> String {
    let dom = parse_document(RcDom::default(), ParseOpts::default())
        .from_utf8()
        .one(data);
    let mut out = String::new();
    // Iterative pre-order walk (hostile documents can nest very deeply).
    let mut stack: Vec<Handle> = vec![dom.document.clone()];
    while let Some(node) = stack.pop() {
        if out.len() >= MAX_CHAPTER_TEXT {
            continue;
        }
        match &node.data {
            NodeData::Element { name, .. } => {
                match &*name.local {
                    "script" | "style" | "head" | "noscript" | "template" | "audio" | "video"
                    | "source" => continue,
                    "math" => {
                        let text = linearize_math(&node);
                        if !text.is_empty() {
                            out.push_str(&text);
                            out.push(' ');
                        }
                        continue;
                    }
                    _ => {}
                }
            }
            NodeData::Text { contents } => {
                out.push_str(&contents.borrow());
                out.push(' ');
            }
            _ => {}
        }
        let children = node.children.borrow();
        for child in children.iter().rev() {
            stack.push(child.clone());
        }
    }
    out.split_whitespace().collect::<Vec<_>>().join(" ")
}

// ---- MathML linearization --------------------------------------------------
//
// The shared `mathml` module is ported separately; this is a compact local
// implementation of `mathml.Linearize` with the same precedence (alttext,
// TeX/plain annotation, presentation linearization) so Text works
// standalone. TODO: switch to `crate::mathml` once it lands.

const MATH_MAX_DEPTH: usize = 64;

fn attr(node: &Handle, name: &str) -> Option<String> {
    if let NodeData::Element { attrs, .. } = &node.data {
        for a in attrs.borrow().iter() {
            if (*a.name.local).eq_ignore_ascii_case(name) {
                return Some(a.value.to_string());
            }
        }
    }
    None
}

fn elem_name(node: &Handle) -> Option<String> {
    match &node.data {
        NodeData::Element { name, .. } => Some((*name.local).to_ascii_lowercase()),
        _ => None,
    }
}

fn node_text(node: &Handle, skip_annotations: bool, depth: usize, out: &mut String) {
    if depth > MATH_MAX_DEPTH {
        return;
    }
    match &node.data {
        NodeData::Text { contents } => out.push_str(&contents.borrow()),
        NodeData::Element { .. } => {
            if skip_annotations
                && matches!(elem_name(node).as_deref(), Some("annotation" | "annotation-xml"))
            {
                return;
            }
            for c in node.children.borrow().iter() {
                node_text(c, skip_annotations, depth + 1, out);
            }
        }
        _ => {}
    }
}

fn annotation(node: &Handle, depth: usize, best: &mut Option<(usize, String)>) {
    if depth > MATH_MAX_DEPTH {
        return;
    }
    if elem_name(node).as_deref() == Some("annotation") {
        let enc = attr(node, "encoding").unwrap_or_default().trim().to_lowercase();
        let base = enc.split(';').next().unwrap_or("").trim().to_string();
        let rank = match base.as_str() {
            "application/x-tex" => 0,
            "text/plain" => 1,
            _ => 2,
        };
        if rank < 2 {
            let mut t = String::new();
            node_text(node, false, 0, &mut t);
            let t = t.trim().to_string();
            if !t.is_empty() && best.as_ref().is_none_or(|(r, _)| rank < *r) {
                *best = Some((rank, t));
            }
        }
        return;
    }
    for c in node.children.borrow().iter() {
        annotation(c, depth + 1, best);
    }
}

fn math_children(node: &Handle) -> Vec<Handle> {
    node.children
        .borrow()
        .iter()
        .filter(|c| {
            matches!(&c.data, NodeData::Element { .. })
                && !matches!(elem_name(c).as_deref(), Some("annotation" | "annotation-xml"))
        })
        .cloned()
        .collect()
}

fn lin(node: &Handle, depth: usize) -> String {
    if depth > MATH_MAX_DEPTH {
        return String::new();
    }
    let name = elem_name(node).unwrap_or_default();
    let kids = math_children(node);
    let child = |i: usize| kids.get(i).map(|k| lin(k, depth + 1)).unwrap_or_default();
    let join = || kids.iter().map(|k| lin(k, depth + 1)).collect::<String>();
    match name.as_str() {
        "annotation" | "annotation-xml" => String::new(),
        "mi" | "mn" | "mo" | "mtext" => {
            let mut t = String::new();
            node_text(node, true, 0, &mut t);
            t.trim().to_string()
        }
        "ms" => {
            let mut t = String::new();
            node_text(node, true, 0, &mut t);
            format!("\"{}\"", t.trim())
        }
        "mspace" => " ".into(),
        "mfrac" => format!("({})/({})", child(0), child(1)),
        "msup" => format!("{}^{}", child(0), child(1)),
        "msub" => format!("{}_{}", child(0), child(1)),
        "msubsup" => format!("{}_{}^{}", child(0), child(1), child(2)),
        "msqrt" => format!("√({})", join()),
        "mroot" => format!("√[{}]({})", child(1), child(0)),
        "munder" => format!("{}_({})", child(0), child(1)),
        "mover" => format!("{}^({})", child(0), child(1)),
        "munderover" => format!("{}_({})^({})", child(0), child(1), child(2)),
        "mfenced" => {
            let open = attr(node, "open").unwrap_or_else(|| "(".into());
            let close = attr(node, "close").unwrap_or_else(|| ")".into());
            let sep = attr(node, "separators").unwrap_or_else(|| ",".into());
            let sep = if sep.is_empty() { ",".to_string() } else { sep };
            let parts: Vec<String> = kids.iter().map(|k| lin(k, depth + 1)).collect();
            format!("{open}{}{close}", parts.join(&sep))
        }
        _ => join(),
    }
}

/// Readable text for a `<math>` element.
fn linearize_math(node: &Handle) -> String {
    if let Some(v) = attr(node, "alttext") {
        let v = v.trim();
        if !v.is_empty() {
            return v.to_string();
        }
    }
    let mut best = None;
    annotation(node, 0, &mut best);
    if let Some((_, text)) = best {
        return text;
    }
    let text = lin(node, 0);
    let text = text.trim();
    if !text.is_empty() {
        return text.to_string();
    }
    let mut t = String::new();
    node_text(node, true, 0, &mut t);
    t.split_whitespace().collect::<Vec<_>>().join(" ")
}
