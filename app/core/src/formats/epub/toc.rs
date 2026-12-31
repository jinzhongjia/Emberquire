//! Navigation: nav document, NCX, EPUB2 guide (port of `toc.go`).

use std::collections::HashMap;

use super::gopath;
use super::package::{PackageDocument, RawGuideRef};
use super::xml::{
    Decoder, Element, MAX_XML_DEPTH, MAX_XML_TOKENS, Node, Token, attr_value, decode_xml,
};
use super::Publication;

pub const MAX_TOC_ENTRIES: usize = 2000;

/// One table-of-contents / landmark / page-list entry.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct TocEntry {
    pub label: String,
    /// Index into [`Publication::spine`].
    pub index: usize,
    pub depth: usize,
    pub fragment: String,
    /// epub:type (landmarks), page type or nav class; may be empty.
    pub kind: String,
}

type Index = HashMap<String, usize>;

fn cap_entries(mut entries: Vec<TocEntry>) -> Vec<TocEntry> {
    entries.truncate(MAX_TOC_ENTRIES);
    entries
}

fn nav_kind(value: &str) -> &'static str {
    for field in value.split_whitespace() {
        match field {
            "toc" => return "toc",
            "landmarks" => return "landmarks",
            "page-list" => return "page-list",
            _ => {}
        }
    }
    ""
}

#[derive(Clone, Copy, PartialEq)]
enum Target {
    Toc,
    Landmarks,
    PageList,
}

fn finish_toc(entries: Vec<TocEntry>) -> Vec<TocEntry> {
    cap_entries(entries.into_iter().filter(|e| !e.label.is_empty()).collect())
}

fn child_elements(el: &Element) -> impl Iterator<Item = &Element> {
    el.children.iter().filter_map(|n| match n {
        Node::Element(e) => Some(e),
        _ => None,
    })
}

impl Publication {
    pub(super) fn build_toc(&mut self, doc: &PackageDocument, ids: &HashMap<String, String>) {
        if self.spine.is_empty() {
            return;
        }
        let mut index: Index = HashMap::with_capacity(self.spine.len());
        for (i, name) in self.spine.iter().enumerate() {
            index.insert(name.clone(), i);
        }
        let mut nav = String::new();
        let mut ncx = String::new();
        let mut ncx_id = String::new();
        for item in &self.manifest {
            for property in &item.properties {
                if property == "nav" {
                    nav = item.path.clone();
                }
            }
            if item.media_type == "application/x-dtbncx+xml" && ncx_id.is_empty() {
                ncx_id = item.path.clone();
            }
        }
        if !doc.spine.toc.is_empty() {
            if let Some(name) = ids.get(&doc.spine.toc) {
                ncx = name.clone();
            }
        }
        if ncx.is_empty() {
            ncx = ncx_id;
        }
        if !nav.is_empty() {
            let (toc, landmarks, page_list) = self.parse_nav(&nav, &index);
            self.toc = toc;
            self.landmarks = landmarks;
            self.page_list = page_list;
        }
        if self.toc.is_empty() && !ncx.is_empty() {
            let (toc, landmarks, page_list) = self.parse_ncx(&ncx, &index);
            self.toc = toc;
            if self.landmarks.is_empty() {
                self.landmarks = landmarks;
            }
            if self.page_list.is_empty() {
                self.page_list = page_list;
            }
        }
        if self.landmarks.is_empty() && !doc.guide.is_empty() {
            self.landmarks = self.guide_landmarks(&doc.guide, &index);
        }
        self.toc = cap_entries(std::mem::take(&mut self.toc));
        self.landmarks = cap_entries(std::mem::take(&mut self.landmarks));
        self.page_list = cap_entries(std::mem::take(&mut self.page_list));
    }

    /// Resolves `href` relative to `base` to a spine index and fragment.
    fn resolve_spine(&self, base: &str, href: &str, index: &Index) -> Option<(usize, String)> {
        let url = gopath::parse_url(href)?;
        if url.is_abs() || !url.host.is_empty() || url.path.contains(['\\', '\0']) {
            return None;
        }
        let name = gopath::join(&gopath::dir(base), &url.path);
        let i = *index.get(&name)?;
        Some((i, url.fragment))
    }

    fn parse_nav(
        &self,
        nav: &str,
        index: &Index,
    ) -> (Vec<TocEntry>, Vec<TocEntry>, Vec<TocEntry>) {
        let Ok(data) = self.read(nav) else {
            return Default::default();
        };
        let mut dec = Decoder::new(&data, true);
        let mut toc: Vec<TocEntry> = Vec::new();
        let mut landmarks: Vec<TocEntry> = Vec::new();
        let mut page_list: Vec<TocEntry> = Vec::new();
        let mut in_nav = false;
        let mut kind = "";
        let mut depth = 0usize;
        let mut xml_depth = 0usize;
        let mut tokens = 0usize;
        // Active link: (target list, entry index, label so far).
        let mut link: Option<(Target, usize, String)> = None;

        fn list<'a>(
            t: Target,
            toc: &'a mut Vec<TocEntry>,
            lm: &'a mut Vec<TocEntry>,
            pl: &'a mut Vec<TocEntry>,
        ) -> &'a mut Vec<TocEntry> {
            match t {
                Target::Toc => toc,
                Target::Landmarks => lm,
                Target::PageList => pl,
            }
        }

        let mut stop = false;
        while !stop {
            let Ok(Some(token)) = dec.token() else { break };
            tokens += 1;
            if tokens > MAX_XML_TOKENS {
                break;
            }
            macro_rules! finish_link {
                () => {
                    if let Some((t, i, label)) = link.take() {
                        list(t, &mut toc, &mut landmarks, &mut page_list)[i].label =
                            label.trim().to_string();
                    }
                };
            }
            match token {
                Token::Start { local, attrs, .. } => {
                    xml_depth += 1;
                    if xml_depth > MAX_XML_DEPTH {
                        stop = true;
                    } else {
                        match local.as_str() {
                            "nav" => {
                                finish_link!();
                                kind = nav_kind(&attr_value(&attrs, "type"));
                                in_nav = !kind.is_empty();
                                depth = 0;
                            }
                            "ol" | "ul" => {
                                if in_nav {
                                    depth += 1;
                                }
                            }
                            "a" => {
                                if in_nav && link.is_none() {
                                    let href = attr_value(&attrs, "href");
                                    if let Some((i, fragment)) =
                                        self.resolve_spine(nav, &href, index)
                                    {
                                        let target = match kind {
                                            "toc" => Some(Target::Toc),
                                            "landmarks" => Some(Target::Landmarks),
                                            "page-list" => Some(Target::PageList),
                                            _ => None,
                                        };
                                        if let Some(t) = target {
                                            let l = list(t, &mut toc, &mut landmarks, &mut page_list);
                                            l.push(TocEntry {
                                                label: String::new(),
                                                index: i,
                                                depth: depth.saturating_sub(1),
                                                fragment,
                                                kind: attr_value(&attrs, "type").trim().to_string(),
                                            });
                                            link = Some((t, l.len() - 1, String::new()));
                                        }
                                    }
                                }
                            }
                            _ => {}
                        }
                    }
                }
                Token::Text(t) => {
                    if let Some((_, _, label)) = link.as_mut() {
                        label.push_str(&t);
                    }
                }
                Token::End { local, .. } => {
                    xml_depth = xml_depth.saturating_sub(1);
                    match local.as_str() {
                        "a" => finish_link!(),
                        "ol" | "ul" => {
                            if in_nav {
                                depth = depth.saturating_sub(1);
                            }
                        }
                        "nav" => {
                            finish_link!();
                            in_nav = false;
                            kind = "";
                            depth = 0;
                        }
                        _ => {}
                    }
                }
                _ => {}
            }
            if toc.len() > MAX_TOC_ENTRIES
                || landmarks.len() > MAX_TOC_ENTRIES
                || page_list.len() > MAX_TOC_ENTRIES
            {
                break;
            }
        }
        (finish_toc(toc), finish_toc(landmarks), finish_toc(page_list))
    }

    fn parse_ncx(
        &self,
        ncx: &str,
        index: &Index,
    ) -> (Vec<TocEntry>, Vec<TocEntry>, Vec<TocEntry>) {
        let Ok(data) = self.read(ncx) else {
            return Default::default();
        };
        let Ok(Some(root)) = decode_xml(&data) else {
            return Default::default();
        };
        let mut toc = Vec::new();
        let mut landmarks = Vec::new();
        let mut page_list = Vec::new();

        // Go's `navLabel>text` field keeps the last matching element.
        fn label_of(el: &Element) -> String {
            let mut label = String::new();
            for nl in el.elements("navLabel") {
                for t in nl.elements("text") {
                    label = t.text();
                }
            }
            label
        }
        fn src_of(el: &Element) -> String {
            let mut src = String::new();
            for c in el.elements("content") {
                if let Some(v) = c.attr("src") {
                    src = v.to_string();
                }
            }
            src
        }

        fn walk(
            p: &Publication,
            ncx: &str,
            index: &Index,
            points: &[&Element],
            depth: usize,
            toc: &mut Vec<TocEntry>,
        ) {
            for point in points {
                if toc.len() >= MAX_TOC_ENTRIES {
                    return;
                }
                if let Some((i, fragment)) = p.resolve_spine(ncx, &src_of(point), index) {
                    let text = label_of(point).trim().to_string();
                    if !text.is_empty() {
                        toc.push(TocEntry {
                            label: text,
                            index: i,
                            depth,
                            fragment,
                            kind: String::new(),
                        });
                    }
                }
                let kids: Vec<&Element> = point.elements("navPoint").collect();
                walk(p, ncx, index, &kids, depth + 1, toc);
            }
        }

        let top: Vec<&Element> = child_elements(&root)
            .filter(|e| e.local == "navMap")
            .flat_map(|m| m.elements("navPoint"))
            .collect();
        walk(self, ncx, index, &top, 0, &mut toc);

        for pl in child_elements(&root).filter(|e| e.local == "pageList") {
            for target in pl.elements("pageTarget") {
                if page_list.len() >= MAX_TOC_ENTRIES {
                    break;
                }
                if let Some((i, fragment)) = self.resolve_spine(ncx, &src_of(target), index) {
                    let text = label_of(target).trim().to_string();
                    if !text.is_empty() {
                        page_list.push(TocEntry {
                            label: text,
                            index: i,
                            depth: 0,
                            fragment,
                            kind: target.attr("type").unwrap_or("").trim().to_string(),
                        });
                    }
                }
            }
        }
        for nl in child_elements(&root).filter(|e| e.local == "navList") {
            for target in nl.elements("navTarget") {
                if landmarks.len() >= MAX_TOC_ENTRIES {
                    break;
                }
                if let Some((i, fragment)) = self.resolve_spine(ncx, &src_of(target), index) {
                    let text = label_of(target).trim().to_string();
                    if !text.is_empty() {
                        landmarks.push(TocEntry {
                            label: text,
                            index: i,
                            depth: 0,
                            fragment,
                            kind: target.attr("class").unwrap_or("").trim().to_string(),
                        });
                    }
                }
            }
        }
        (toc, landmarks, page_list)
    }

    fn guide_landmarks(&self, guide: &[RawGuideRef], index: &Index) -> Vec<TocEntry> {
        let mut entries = Vec::new();
        for r in guide {
            if entries.len() >= MAX_TOC_ENTRIES {
                break;
            }
            let Some((i, fragment)) = self.resolve_spine(&self.root, &r.href, index) else {
                continue;
            };
            let typ = r.typ.trim().to_string();
            let mut label = r.title.trim().to_string();
            if label.is_empty() {
                label = typ.clone();
            }
            if label.is_empty() {
                continue;
            }
            entries.push(TocEntry {
                label,
                index: i,
                depth: 0,
                fragment,
                kind: typ,
            });
        }
        entries
    }
}
