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
                        let text = crate::mathml::linearize(&node);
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
