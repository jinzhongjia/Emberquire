//! Presentation MathML parsing and linearization.
//!
//! Parses presentation MathML from an HTML DOM (html5ever / rcdom) into a
//! small tree and produces readable linear text. alttext and TeX/plain
//! annotations win; otherwise fractions, scripts, roots, fences, limits and
//! tables are linearized so unsupported constructs still read as text.

use markup5ever_rcdom::{Handle, NodeData};

const MAX_DEPTH: usize = 64;
const MAX_NODES: usize = 4096;

/// A presentation MathML node. `kind` is one of "row", "table", "mi", "mn",
/// "mo", "mtext", "ms", "mspace", "frac", "sup", "sub", "subsup", "sqrt",
/// "root", "fenced", "over", "under", "underover". `children` hold operands
/// in MathML order.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Node {
    pub kind: String,
    pub text: String,
    pub open: String,
    pub close: String,
    pub sep: String,
    pub children: Vec<Node>,
}

impl Node {
    fn new(kind: &str) -> Node {
        Node {
            kind: kind.to_string(),
            ..Node::default()
        }
    }

    fn with_children(kind: &str, children: Vec<Node>) -> Node {
        Node {
            kind: kind.to_string(),
            children,
            ..Node::default()
        }
    }
}

#[derive(Debug)]
enum ParseError {
    TooDeep,
    TooLarge,
}

#[derive(Default)]
struct Parser {
    nodes: usize,
}

impl Parser {
    fn count(&mut self) -> Result<(), ParseError> {
        self.nodes += 1;
        if self.nodes > MAX_NODES {
            return Err(ParseError::TooLarge);
        }
        Ok(())
    }
}

fn element_name(n: &Handle) -> Option<String> {
    match &n.data {
        NodeData::Element { name, .. } => Some(str::to_ascii_lowercase(&name.local)),
        _ => None,
    }
}

fn is_element(n: &Handle) -> bool {
    matches!(n.data, NodeData::Element { .. })
}

fn children_of(n: &Handle) -> Vec<Handle> {
    n.children.borrow().clone()
}

/// Returns the value of an HTML attribute matched by local name
/// (case-insensitive).
pub fn attr(n: &Handle, name: &str) -> Option<String> {
    if let NodeData::Element { attrs, .. } = &n.data {
        for a in attrs.borrow().iter() {
            if str::eq_ignore_ascii_case(&a.name.local, name) {
                return Some(a.value.to_string());
            }
        }
    }
    None
}

/// Reports whether the `<math>` root carries a non-empty alttext.
pub fn has_alt_text(n: &Handle) -> bool {
    attr(n, "alttext").is_some_and(|v| !v.trim().is_empty())
}

/// Returns the preferred `<annotation>` content under `n`:
/// application/x-tex first, then text/plain (including charset variants).
pub fn annotation(n: &Handle) -> Option<String> {
    fn walk(node: &Handle, depth: usize, best: &mut String, best_rank: &mut u8) {
        if depth > MAX_DEPTH {
            return;
        }
        if element_name(node).as_deref() == Some("annotation") {
            let encoding = attr(node, "encoding")
                .map(|v| v.trim().to_lowercase())
                .unwrap_or_default();
            let base = match encoding.find(';') {
                Some(i) => encoding[..i].trim(),
                None => encoding.as_str(),
            };
            let rank = match base {
                "application/x-tex" => 0,
                "text/plain" => 1,
                _ => 2,
            };
            if rank < 2 {
                let text = node_text(node).trim().to_string();
                if !text.is_empty() && rank < *best_rank {
                    *best = text;
                    *best_rank = rank;
                }
            }
            return;
        }
        for c in children_of(node) {
            walk(&c, depth + 1, best, best_rank);
        }
    }
    let mut best = String::new();
    let mut best_rank = 99u8;
    walk(n, 0, &mut best, &mut best_rank);
    if best_rank < 2 { Some(best) } else { None }
}

/// Returns readable text for a `<math>` element. Precedence: alttext
/// attribute, application/x-tex or text/plain `<annotation>`, then
/// linearization of the presentation MathML.
pub fn linearize(n: &Handle) -> String {
    if let Some(v) = attr(n, "alttext") {
        let v = v.trim();
        if !v.is_empty() {
            return v.to_string();
        }
    }
    if let Some(v) = annotation(n) {
        return v;
    }
    if let Some(tree) = parse(n) {
        let text = linearize_node(&tree);
        let text = text.trim();
        if !text.is_empty() {
            return text.to_string();
        }
    }
    fields_join(&node_text_without_annotations(n))
}

fn fields_join(s: &str) -> String {
    s.split_whitespace().collect::<Vec<_>>().join(" ")
}

/// Converts the presentation MathML under `n` into a tree. Annotations and
/// annotation-xml are skipped. Returns `None` when there is no presentational
/// content or when the input exceeds the defensiveness limits.
pub fn parse(n: &Handle) -> Option<Node> {
    if !is_element(n) {
        return None;
    }
    let mut p = Parser::default();
    let root = p.parse_element(n, 0).ok()??;
    if root.children.is_empty() && root.text.is_empty() && root.kind != "mspace" {
        return None;
    }
    Some(root)
}

impl Parser {
    fn parse_element(&mut self, n: &Handle, depth: usize) -> Result<Option<Node>, ParseError> {
        let Some(name) = element_name(n) else {
            return Ok(None);
        };
        if depth > MAX_DEPTH {
            return Err(ParseError::TooDeep);
        }
        self.count()?;
        match name.as_str() {
            "annotation" | "annotation-xml" => Ok(None),
            "mfenced" => {
                let open = attr(n, "open").unwrap_or_else(|| "(".to_string());
                let close = attr(n, "close").unwrap_or_else(|| ")".to_string());
                let sep = attr(n, "separators").unwrap_or_else(|| ",".to_string());
                let children = self.parse_children(n, depth)?;
                Ok(Some(Node {
                    kind: "fenced".to_string(),
                    open,
                    close,
                    sep,
                    children,
                    ..Node::default()
                }))
            }
            "maction" => {
                // Only the first child is the expression; the rest are actions.
                for c in children_of(n) {
                    if is_element(&c) && !is_annotation(&c) {
                        if let Some(child) = self.parse_element(&c, depth + 1)? {
                            return Ok(Some(child));
                        }
                    }
                }
                Ok(Some(Node::new("row")))
            }
            "math" | "mrow" | "mstyle" | "mpadded" | "menclose" | "merror" | "mphantom" => {
                let children = self.parse_children(n, depth)?;
                Ok(Some(Node::with_children("row", children)))
            }
            "mi" | "mn" | "mo" | "mtext" | "ms" => {
                self.count()?;
                let raw = node_text(n);
                let text = if name != "ms" {
                    fields_join(&raw)
                } else {
                    raw.trim().to_string()
                };
                Ok(Some(Node {
                    kind: name,
                    text,
                    ..Node::default()
                }))
            }
            "mspace" => {
                self.count()?;
                Ok(Some(Node {
                    kind: "mspace".to_string(),
                    text: " ".to_string(),
                    ..Node::default()
                }))
            }
            "mfrac" | "msup" | "msub" | "msubsup" | "msqrt" | "mroot" | "mover" | "munder"
            | "munderover" => {
                let children = self.parse_children(n, depth)?;
                let kind = match name.as_str() {
                    "mfrac" => "frac",
                    "msup" => "sup",
                    "msub" => "sub",
                    "msubsup" => "subsup",
                    "msqrt" => "sqrt",
                    "mroot" => "root",
                    "mover" => "over",
                    "munder" => "under",
                    _ => "underover",
                };
                if matches!(kind, "frac" | "sup" | "sub" | "root" | "over" | "under")
                    && children.len() < 2
                {
                    return Ok(Some(Node::with_children("row", children)));
                }
                if matches!(kind, "subsup" | "underover") && children.len() < 3 {
                    if children.len() == 2 {
                        let k = if kind == "subsup" { "sub" } else { "under" };
                        return Ok(Some(Node::with_children(k, children)));
                    }
                    return Ok(Some(Node::with_children("row", children)));
                }
                Ok(Some(Node::with_children(kind, children)))
            }
            "mtable" => {
                let mut rows = Vec::new();
                for c in children_of(n) {
                    let Some(cl) = element_name(&c) else { continue };
                    if is_annotation(&c) {
                        continue;
                    }
                    self.count()?;
                    if cl != "mtr" && cl != "mlabeledtr" {
                        continue;
                    }
                    let mut row = Node::new("row");
                    for cell in children_of(&c) {
                        let Some(cn) = element_name(&cell) else { continue };
                        if is_annotation(&cell) {
                            continue;
                        }
                        self.count()?;
                        if cn != "mtd" {
                            continue;
                        }
                        let children = self.parse_children(&cell, depth + 2)?;
                        row.children.push(Node::with_children("row", children));
                    }
                    rows.push(row);
                }
                Ok(Some(Node::with_children("table", rows)))
            }
            "semantics" => {
                for c in children_of(n) {
                    if !is_element(&c) || is_annotation(&c) {
                        continue;
                    }
                    return self.parse_element(&c, depth + 1);
                }
                Ok(Some(Node::new("row")))
            }
            // Includes mtr, mtd and unknown elements.
            _ => {
                let children = self.parse_children(n, depth)?;
                Ok(Some(Node::with_children("row", children)))
            }
        }
    }

    fn parse_children(&mut self, n: &Handle, depth: usize) -> Result<Vec<Node>, ParseError> {
        let mut out = Vec::new();
        for c in children_of(n) {
            if !is_element(&c) || is_annotation(&c) {
                continue;
            }
            if let Some(node) = self.parse_element(&c, depth + 1)? {
                out.push(node);
            }
        }
        Ok(out)
    }
}

fn is_annotation(n: &Handle) -> bool {
    matches!(element_name(n).as_deref(), Some("annotation" | "annotation-xml"))
}

/// Renders a parsed tree as readable linear text.
pub fn linearize_node(n: &Node) -> String {
    let child = |i: usize| -> String {
        n.children.get(i).map(linearize_node).unwrap_or_default()
    };
    let join = || -> String { n.children.iter().map(linearize_node).collect() };
    match n.kind.as_str() {
        "mi" | "mn" | "mo" | "mtext" => n.text.clone(),
        "ms" => format!("\"{}\"", n.text),
        "mspace" => " ".to_string(),
        "frac" => format!("({})/({})", child(0), child(1)),
        "sup" => format!("{}^{}", child(0), child(1)),
        "sub" => format!("{}_{}", child(0), child(1)),
        "subsup" => format!("{}_{}^{}", child(0), child(1), child(2)),
        "sqrt" => format!("√({})", join()),
        "root" => format!("√[{}]({})", child(1), child(0)),
        "fenced" => {
            let sep = if n.sep.is_empty() { "," } else { n.sep.as_str() };
            let parts: Vec<String> = n.children.iter().map(linearize_node).collect();
            format!("{}{}{}", n.open, parts.join(sep), n.close)
        }
        "under" => format!("{}_({})", child(0), child(1)),
        "over" => format!("{}^({})", child(0), child(1)),
        "underover" => format!("{}_({})^({})", child(0), child(1), child(2)),
        "table" => {
            let rows: Vec<String> = n
                .children
                .iter()
                .map(|row| {
                    let cells: Vec<String> = row.children.iter().map(linearize_node).collect();
                    cells.join(" | ")
                })
                .collect();
            rows.join("\n")
        }
        _ => join(),
    }
}

fn node_text(n: &Handle) -> String {
    fn walk(node: &Handle, depth: usize, out: &mut String) {
        if depth > MAX_DEPTH {
            return;
        }
        if let NodeData::Text { contents } = &node.data {
            out.push_str(&contents.borrow());
        }
        for c in node.children.borrow().iter() {
            walk(c, depth + 1, out);
        }
    }
    let mut out = String::new();
    walk(n, 0, &mut out);
    out
}

fn node_text_without_annotations(n: &Handle) -> String {
    let mut out = String::new();
    let mut stack = vec![n.clone()];
    while let Some(node) = stack.pop() {
        if let Some(name) = element_name(&node) {
            if matches!(
                name.as_str(),
                "annotation" | "annotation-xml" | "script" | "style"
            ) {
                continue;
            }
        }
        if let NodeData::Text { contents } = &node.data {
            out.push_str(&contents.borrow());
            out.push(' ');
        }
        for c in node.children.borrow().iter().rev() {
            stack.push(c.clone());
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;
    use html5ever::tendril::TendrilSink;
    use html5ever::{ParseOpts, parse_document};
    use markup5ever_rcdom::RcDom;

    fn find_math(n: &Handle) -> Option<Handle> {
        if element_name(n).as_deref() == Some("math") {
            return Some(n.clone());
        }
        for c in n.children.borrow().iter() {
            if let Some(f) = find_math(c) {
                return Some(f);
            }
        }
        None
    }

    /// The returned dom must stay alive: dropping it strips descendants' children.
    fn parse_math_fragment(fragment: &str) -> (RcDom, Handle) {
        let src = format!("<html><body>{fragment}</body></html>");
        let dom = parse_document(RcDom::default(), ParseOpts::default())
            .from_utf8()
            .one(src.as_bytes());
        let m = find_math(&dom.document).unwrap_or_else(|| panic!("no <math> in {fragment:?}"));
        (dom, m)
    }

    #[test]
    fn linearize_math_elements() {
        let cases: &[(&str, &str, &str)] = &[
            ("mi", r#"<mi>x</mi>"#, "x"),
            ("mn", r#"<mn>42</mn>"#, "42"),
            ("mo", r#"<mo>+</mo>"#, "+"),
            ("mtext", r#"<mtext>hello   world</mtext>"#, "hello world"),
            ("ms", r#"<ms>abc</ms>"#, r#""abc""#),
            ("mspace", r#"<mrow><mi>a</mi><mspace width="1em"/><mi>b</mi></mrow>"#, "a b"),
            ("mfrac", r#"<mfrac><mi>a</mi><mi>b</mi></mfrac>"#, "(a)/(b)"),
            ("msup", r#"<msup><mi>x</mi><mn>2</mn></msup>"#, "x^2"),
            ("msub", r#"<msub><mi>x</mi><mi>i</mi></msub>"#, "x_i"),
            ("msubsup", r#"<msubsup><mi>x</mi><mi>i</mi><mn>2</mn></msubsup>"#, "x_i^2"),
            ("msqrt", r#"<msqrt><mi>x</mi></msqrt>"#, "√(x)"),
            ("mroot", r#"<mroot><mi>x</mi><mi>n</mi></mroot>"#, "√[n](x)"),
            ("mfenced default", r#"<mfenced><mi>a</mi><mi>b</mi></mfenced>"#, "(a,b)"),
            ("mfenced attrs", r#"<mfenced open="[" close="]" separators=";"><mi>a</mi><mi>b</mi></mfenced>"#, "[a;b]"),
            ("mfenced empty delimiters", r#"<mfenced open="" close=""><mi>a</mi></mfenced>"#, "a"),
            ("munder", r#"<munder><mo>∑</mo><mrow><mi>n</mi><mo>=</mo><mn>1</mn></mrow></munder>"#, "∑_(n=1)"),
            ("mover", r#"<mover><mi>x</mi><mn>2</mn></mover>"#, "x^(2)"),
            ("munderover", r#"<munderover><mo>∑</mo><mrow><mi>n</mi><mo>=</mo><mn>1</mn></mrow><mi>∞</mi></munderover>"#, "∑_(n=1)^(∞)"),
            ("mtable", r#"<mtable><mtr><mtd><mi>a</mi></mtd><mtd><mi>b</mi></mtd></mtr><mtr><mtd><mi>c</mi></mtd><mtd><mi>d</mi></mtd></mtr></mtable>"#, "a | b\nc | d"),
            ("mrow", r#"<mrow><mi>a</mi><mo>+</mo><mi>b</mi></mrow>"#, "a+b"),
            ("nested frac sqrt", r#"<mfrac><mrow><mi>a</mi><mo>+</mo><mi>b</mi></mrow><msqrt><mi>c</mi></msqrt></mfrac>"#, "(a+b)/(√(c))"),
            ("nested scripts", r#"<msup><msub><mi>x</mi><mn>0</mn></msub><mn>2</mn></msup>"#, "x_0^2"),
            ("semantics presentation", r#"<semantics><mfrac><mn>1</mn><mn>2</mn></mfrac><annotation encoding="application/mathml+xml">ignored</annotation></semantics>"#, "(1)/(2)"),
            ("semantics annotation only", r#"<semantics><annotation encoding="application/x-tex">a^2+b^2</annotation></semantics>"#, "a^2+b^2"),
        ];
        for (name, body, want) in cases {
            let (_d, n) = parse_math_fragment(&format!("<math>{body}</math>"));
            assert_eq!(linearize(&n), *want, "case {name}");
        }
    }

    #[test]
    fn alt_text_and_annotation_precedence() {
        let (_d, n) = parse_math_fragment(r#"<math alttext="E = mc^2"><semantics><mrow><mi>x</mi><mo>+</mo><mn>1</mn></mrow><annotation encoding="application/x-tex">x+1</annotation></semantics></math>"#);
        assert_eq!(linearize(&n), "E = mc^2");
        assert!(has_alt_text(&n));
        let tree = parse(&n).expect("tree");
        assert_eq!(linearize_node(&tree), "x+1");

        let (_d, n) = parse_math_fragment(r#"<math><semantics><mrow><mi>a</mi></mrow><annotation encoding="text/plain">plain</annotation><annotation encoding="application/x-tex">tex</annotation></semantics></math>"#);
        assert_eq!(linearize(&n), "tex");

        let (_d, n) = parse_math_fragment(r#"<math><semantics><mrow><mi>a</mi></mrow><annotation encoding="text/plain; charset=utf-8">plain text</annotation></semantics></math>"#);
        assert_eq!(linearize(&n), "plain text");

        let (_d, n) = parse_math_fragment(r#"<math><semantics><mfrac><mn>3</mn><mn>4</mn></mfrac><annotation encoding="application/mathml+xml"><mfrac/></annotation></semantics></math>"#);
        assert_eq!(linearize(&n), "(3)/(4)");
    }

    #[test]
    fn parse_tree_kinds_and_defensive_limits() {
        let (_d, n) = parse_math_fragment(r#"<math><mfrac><mi>a</mi><msqrt><mn>4</mn></msqrt></mfrac></math>"#);
        let tree = parse(&n).expect("tree");
        assert_eq!(tree.kind, "row");
        assert_eq!(tree.children.len(), 1);
        let frac = &tree.children[0];
        assert_eq!(frac.kind, "frac");
        assert_eq!(frac.children.len(), 2);
        assert_eq!(frac.children[1].kind, "sqrt");

        let (_d, n) = parse_math_fragment(r#"<math><mfrac><mi>a</mi></mfrac></math>"#);
        assert_eq!(linearize(&n), "a");

        let deep = format!("{}<mi>x</mi>{}", "<mrow>".repeat(200), "</mrow>".repeat(200));
        let (_d, n) = parse_math_fragment(&format!(r#"<math alttext="safe">{deep}</math>"#));
        assert_eq!(linearize(&n), "safe");
        let (_d, n) = parse_math_fragment(&format!("<math>{deep}</math>"));
        assert!(parse(&n).is_none(), "over-deep MathML should not parse into a tree");
        assert!(linearize(&n).contains('x'));
    }
}
