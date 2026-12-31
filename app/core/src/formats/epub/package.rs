//! Raw OPF / container structures (the Go `packageDocument` and friends),
//! filled from the DOM the way `xml.Unmarshal` fills them.

use super::xml::{Attr, Decoder, Element, Token};

#[derive(Debug, Default, Clone)]
pub struct RawTitle {
    pub id: String,
    pub value: String,
}

#[derive(Debug, Default, Clone)]
pub struct RawCreator {
    pub id: String,
    pub value: String,
}

#[derive(Debug, Default, Clone)]
pub struct RawIdentifier {
    pub id: String,
    pub scheme: String,
    pub value: String,
}

#[derive(Debug, Default, Clone)]
pub struct RawMeta {
    pub id: String,
    pub refines: String,
    pub property: String,
    pub scheme: String,
    pub name: String,
    pub content: String,
    pub value: String,
}

#[derive(Debug, Default, Clone)]
pub struct RawMetadata {
    pub titles: Vec<RawTitle>,
    pub creators: Vec<RawCreator>,
    pub languages: Vec<String>,
    pub identifiers: Vec<RawIdentifier>,
    pub publishers: Vec<String>,
    pub descriptions: Vec<String>,
    pub subjects: Vec<String>,
    pub dates: Vec<String>,
    pub metas: Vec<RawMeta>,
}

#[derive(Debug, Default, Clone)]
pub struct RawManifestItem {
    pub id: String,
    pub href: String,
    pub media_type: String,
    pub properties: String,
    pub fallback: String,
    pub media_overlay: String,
}

#[derive(Debug, Default, Clone)]
pub struct RawSpineRef {
    pub id: String,
    pub idref: String,
    pub linear: String,
    pub properties: String,
}

#[derive(Debug, Default, Clone)]
pub struct RawGuideRef {
    pub typ: String,
    pub title: String,
    pub href: String,
}

#[derive(Debug, Default, Clone)]
pub struct RawSpine {
    pub toc: String,
    pub page_progression_direction: String,
    pub refs: Vec<RawSpineRef>,
}

#[derive(Debug, Default, Clone)]
pub struct PackageDocument {
    pub unique_identifier: String,
    pub metadata: RawMetadata,
    pub manifest: Vec<RawManifestItem>,
    pub spine: RawSpine,
    pub guide: Vec<RawGuideRef>,
}

/// Sets `dst` when the attribute is present (xml.Unmarshal only assigns
/// attributes that exist).
fn set_attr(dst: &mut String, el: &Element, local: &str) {
    if let Some(v) = el.attr(local) {
        *dst = v.to_string();
    }
}

pub fn fill_package(root: &Element) -> Result<PackageDocument, String> {
    if root.local != "package" {
        return Err(format!(
            "expected element type <package> but have <{}>",
            root.local
        ));
    }
    let mut doc = PackageDocument::default();
    set_attr(&mut doc.unique_identifier, root, "unique-identifier");
    for child in root.children.iter().filter_map(|n| match n {
        super::xml::Node::Element(e) => Some(e),
        _ => None,
    }) {
        match child.local.as_str() {
            "metadata" => fill_metadata(&mut doc.metadata, child),
            "manifest" => {
                for item in child.elements("item") {
                    let mut it = RawManifestItem::default();
                    set_attr(&mut it.id, item, "id");
                    set_attr(&mut it.href, item, "href");
                    set_attr(&mut it.media_type, item, "media-type");
                    set_attr(&mut it.properties, item, "properties");
                    set_attr(&mut it.fallback, item, "fallback");
                    set_attr(&mut it.media_overlay, item, "media-overlay");
                    doc.manifest.push(it);
                }
            }
            "spine" => {
                set_attr(&mut doc.spine.toc, child, "toc");
                set_attr(
                    &mut doc.spine.page_progression_direction,
                    child,
                    "page-progression-direction",
                );
                for r in child.elements("itemref") {
                    let mut x = RawSpineRef::default();
                    set_attr(&mut x.id, r, "id");
                    set_attr(&mut x.idref, r, "idref");
                    set_attr(&mut x.linear, r, "linear");
                    set_attr(&mut x.properties, r, "properties");
                    doc.spine.refs.push(x);
                }
            }
            "guide" => {
                for r in child.elements("reference") {
                    let mut x = RawGuideRef::default();
                    set_attr(&mut x.typ, r, "type");
                    set_attr(&mut x.title, r, "title");
                    set_attr(&mut x.href, r, "href");
                    doc.guide.push(x);
                }
            }
            _ => {}
        }
    }
    Ok(doc)
}

fn fill_metadata(md: &mut RawMetadata, el: &Element) {
    for child in el.children.iter().filter_map(|n| match n {
        super::xml::Node::Element(e) => Some(e),
        _ => None,
    }) {
        match child.local.as_str() {
            "title" => {
                let mut t = RawTitle::default();
                set_attr(&mut t.id, child, "id");
                t.value = child.text();
                md.titles.push(t);
            }
            "creator" => {
                let mut t = RawCreator::default();
                set_attr(&mut t.id, child, "id");
                t.value = child.text();
                md.creators.push(t);
            }
            "language" => md.languages.push(child.text()),
            "identifier" => {
                let mut t = RawIdentifier::default();
                set_attr(&mut t.id, child, "id");
                set_attr(&mut t.scheme, child, "scheme");
                t.value = child.text();
                md.identifiers.push(t);
            }
            "publisher" => md.publishers.push(child.text()),
            "description" => md.descriptions.push(child.text()),
            "subject" => md.subjects.push(child.text()),
            "date" => md.dates.push(child.text()),
            "meta" => {
                let mut m = RawMeta::default();
                set_attr(&mut m.id, child, "id");
                set_attr(&mut m.refines, child, "refines");
                set_attr(&mut m.property, child, "property");
                set_attr(&mut m.scheme, child, "scheme");
                set_attr(&mut m.name, child, "name");
                set_attr(&mut m.content, child, "content");
                m.value = child.text();
                md.metas.push(m);
            }
            _ => {}
        }
    }
}

/// `container.xml` rootfile entries: (full-path, media-type).
pub fn fill_container(root: &Element) -> Result<Vec<(String, String)>, String> {
    if root.local != "container" {
        return Err(format!(
            "expected element type <container> but have <{}>",
            root.local
        ));
    }
    let mut out = Vec::new();
    for rootfiles in root.elements("rootfiles") {
        for rf in rootfiles.elements("rootfile") {
            let mut path = String::new();
            let mut typ = String::new();
            set_attr(&mut path, rf, "full-path");
            set_attr(&mut typ, rf, "media-type");
            out.push((path, typ));
        }
    }
    Ok(out)
}

/// CFI-relevant structure of the OPF spine (port of Go
/// `epubcfi.ParsePackageXML`, which uses a non-strict decoder).
#[derive(Debug, Clone, Default)]
pub struct PackageSpine {
    pub spine_step: usize,
    pub refs: Vec<PackageRef>,
}

#[derive(Debug, Clone, Default)]
pub struct PackageRef {
    pub step: usize,
    pub id: String,
}

pub fn parse_package_spine(data: &[u8]) -> Result<PackageSpine, String> {
    let mut dec = Decoder::new(data, false);
    // (local name, child count)
    let mut stack: Vec<(String, usize)> = Vec::new();
    let mut pkg: Option<PackageSpine> = None;
    let mut root_seen = false;
    loop {
        let tok = dec.token().map_err(|e| format!("parse OPF package: {e}"))?;
        let Some(tok) = tok else { break };
        match tok {
            Token::Start { local, attrs, .. } => {

                if !stack.is_empty() {
                    let n = stack.len();
                    stack[n - 1].1 += 1;
                    let ordinal = stack[n - 1].1;
                    if n == 1 && local == "spine" {
                        if let Some(p) = pkg.as_mut() {
                            p.spine_step = ordinal * 2;
                        }
                    }
                    if n == 2 && stack[0].0 == "package" && stack[1].0 == "spine" && local == "itemref" {
                        if let Some(p) = pkg.as_mut() {
                            p.refs.push(PackageRef {
                                step: ordinal * 2,
                                id: last_attr(&attrs, "id"),
                            });
                        }
                    }
                } else if !root_seen && local == "package" {
                    root_seen = true;
                    pkg = Some(PackageSpine::default());
                } else {
                    return Err(format!("expected package root, got {local:?}"));
                }
                stack.push((local, 0));
            }
            Token::End { .. } => {
                stack.pop();
            }
            _ => {}
        }
    }
    let Some(pkg) = pkg else {
        return Err("missing package element".into());
    };
    if pkg.spine_step == 0 {
        return Err("missing spine element".into());
    }
    if pkg.refs.is_empty() {
        return Err("spine has no itemref".into());
    }
    Ok(pkg)
}

/// Last attribute with this local name (Go's switch assigns on every match).
fn last_attr(attrs: &[Attr], local: &str) -> String {
    attrs
        .iter()
        .rev()
        .find(|a| a.local == local)
        .map(|a| a.value.clone())
        .unwrap_or_default()
}
