//! Bibliographic and accessibility metadata (port of `metadata.go`).

use super::package::PackageDocument;

/// Bibliographic metadata extracted from the package document.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Metadata {
    pub title: String,
    pub titles: Vec<TitleEntry>,
    pub author: String,
    pub authors: Vec<String>,
    pub creators: Vec<CreatorEntry>,
    pub language: String,
    pub languages: Vec<String>,
    pub identifier: String,
    pub identifiers: Vec<IdentifierEntry>,
    pub publisher: String,
    pub description: String,
    pub subjects: Vec<String>,
    pub date: String,
    pub modified: String,
    pub series: String,
    pub series_index: String,
    /// media:active-class hint (media-overlay highlight styling).
    pub media_active_class: String,
    pub accessibility: AccessibilityMetadata,
}

/// EPUB accessibility metadata (schema:access*, dcterms:conformsTo, a11y:*).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct AccessibilityMetadata {
    pub access_modes: Vec<String>,
    pub access_mode_sufficient: Vec<String>,
    pub accessibility_features: Vec<String>,
    pub accessibility_hazards: Vec<String>,
    pub accessibility_summary: String,
    pub conforms_to: Vec<String>,
    pub certified_by: Vec<String>,
    pub certifier_credential: Vec<String>,
    pub certifier_report: Vec<String>,
    pub accessibility_api: Vec<String>,
    pub accessibility_control: Vec<String>,
}

/// One dc:title with its EPUB3 refinements.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct TitleEntry {
    pub value: String,
    pub kind: String,
    pub file_as: String,
    pub display_seq: i64,
}

/// One dc:creator with its EPUB3 refinements.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct CreatorEntry {
    pub name: String,
    pub role: String,
    pub file_as: String,
    pub display_seq: i64,
}

/// One dc:identifier.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct IdentifierEntry {
    pub id: String,
    pub scheme: String,
    pub value: String,
}

#[derive(Default)]
struct Collector {
    access_modes: Vec<String>,
    sufficient: Vec<String>,
    features: Vec<String>,
    hazards: Vec<String>,
    summaries: Vec<String>,
    conforms_to: Vec<String>,
    certified_by: Vec<String>,
    credentials: Vec<String>,
    reports: Vec<String>,
    api: Vec<String>,
    controls: Vec<String>,
}

fn append_unique_fold(list: &mut Vec<String>, value: &str) {
    if list.iter().any(|e| e.to_lowercase() == value.to_lowercase()) {
        return;
    }
    list.push(value.to_string());
}

impl Collector {
    fn add_property(&mut self, property: &str, value: &str) {
        let value = value.trim();
        if value.is_empty() {
            return;
        }
        let local = property.trim().to_lowercase();
        match local.as_str() {
            "schema:accessmode" | "accessmode" => append_unique_fold(&mut self.access_modes, value),
            "schema:accessmodesufficient" | "accessmodesufficient" => {
                append_unique_fold(&mut self.sufficient, value)
            }
            "schema:accessibilityfeature" | "accessibilityfeature" => {
                append_unique_fold(&mut self.features, value)
            }
            "schema:accessibilityhazard" | "accessibilityhazard" => {
                append_unique_fold(&mut self.hazards, value)
            }
            "schema:accessibilitysummary" | "accessibilitysummary" => {
                self.summaries.push(value.to_string())
            }
            "dcterms:conformsto" | "conformsto" | "schema:conformsto" => {
                append_unique_fold(&mut self.conforms_to, value)
            }
            "a11y:certifiedby" | "certifiedby" => self.certified_by.push(value.to_string()),
            "a11y:certifiercredential" | "certifiercredential" => {
                self.credentials.push(value.to_string())
            }
            "a11y:certifierreport" | "certifierreport" => self.reports.push(value.to_string()),
            "schema:accessibilityapi" | "accessibilityapi" => append_unique_fold(&mut self.api, value),
            "schema:accessibilitycontrol" | "accessibilitycontrol" => {
                append_unique_fold(&mut self.controls, value)
            }
            _ => {}
        }
    }

    fn result(self) -> AccessibilityMetadata {
        AccessibilityMetadata {
            access_modes: self.access_modes,
            access_mode_sufficient: self.sufficient,
            accessibility_features: self.features,
            accessibility_hazards: self.hazards,
            accessibility_summary: self.summaries.join("\n"),
            conforms_to: self.conforms_to,
            certified_by: self.certified_by,
            certifier_credential: self.credentials,
            certifier_report: self.reports,
            accessibility_api: self.api,
            accessibility_control: self.controls,
        }
    }
}

/// Go `splitList` (kept for API parity; unused by the package builder).
#[allow(dead_code)]
pub fn split_list(value: &str) -> Vec<String> {
    let value = value.replace('，', ",");
    let out: Vec<String> = value
        .split(',')
        .map(str::trim)
        .filter(|p| !p.is_empty())
        .map(str::to_string)
        .collect();
    if out.is_empty() {
        return vec![value.trim().to_string()];
    }
    out
}

struct Collection {
    name: String,
    typ: String,
    index: String,
}

fn parse_display_seq(value: &str) -> i64 {
    match value.trim().parse::<i64>() {
        Ok(n) if n > 0 => n,
        _ => 0,
    }
}

fn first_nonblank(values: &[String]) -> Option<String> {
    values
        .iter()
        .map(|v| v.trim())
        .find(|v| !v.is_empty())
        .map(str::to_string)
}

pub fn build_metadata(doc: &PackageDocument) -> Metadata {
    let mut md = Metadata::default();
    let raw = &doc.metadata;
    let mut title_by_id = std::collections::HashMap::new();
    for t in &raw.titles {
        let value = t.value.trim();
        if value.is_empty() {
            continue;
        }
        if !t.id.is_empty() {
            title_by_id.insert(t.id.clone(), md.titles.len());
        }
        md.titles.push(TitleEntry {
            value: value.to_string(),
            ..Default::default()
        });
    }
    let mut creator_by_id = std::collections::HashMap::new();
    for c in &raw.creators {
        let name = c.value.trim();
        if name.is_empty() {
            continue;
        }
        if !c.id.is_empty() {
            creator_by_id.insert(c.id.clone(), md.creators.len());
        }
        md.creators.push(CreatorEntry {
            name: name.to_string(),
            ..Default::default()
        });
    }
    let mut collections: Vec<Collection> = Vec::new();
    let mut collection_by_id = std::collections::HashMap::new();
    for meta in &raw.metas {
        if meta.property.trim() != "belongs-to-collection" {
            continue;
        }
        let name = meta.value.trim();
        if name.is_empty() {
            continue;
        }
        if !meta.id.is_empty() {
            collection_by_id.insert(meta.id.clone(), collections.len());
        }
        collections.push(Collection {
            name: name.to_string(),
            typ: String::new(),
            index: String::new(),
        });
    }
    for meta in &raw.metas {
        let property = meta.property.trim();
        if meta.refines.is_empty() || property.is_empty() {
            continue;
        }
        let refines = meta.refines.trim();
        let id = refines.strip_prefix('#').unwrap_or(refines);
        let value = meta.value.trim();
        if let Some(&i) = title_by_id.get(id) {
            match property {
                "title-type" => md.titles[i].kind = value.to_string(),
                "file-as" => md.titles[i].file_as = value.to_string(),
                "display-seq" => md.titles[i].display_seq = parse_display_seq(value),
                _ => {}
            }
        }
        if let Some(&i) = creator_by_id.get(id) {
            match property {
                "role" => md.creators[i].role = value.to_string(),
                "file-as" => md.creators[i].file_as = value.to_string(),
                "display-seq" => md.creators[i].display_seq = parse_display_seq(value),
                _ => {}
            }
        }
        if let Some(&i) = collection_by_id.get(id) {
            match property {
                "collection-type" => collections[i].typ = value.to_string(),
                "group-position" => collections[i].index = value.to_string(),
                _ => {}
            }
        }
    }
    md.title = choose_main_title(&md.titles);
    md.authors = choose_authors(&md.creators);
    md.author = md.authors.join(", ");

    for l in &raw.languages {
        let v = l.trim();
        if !v.is_empty() {
            md.languages.push(v.to_string());
        }
    }
    if let Some(first) = md.languages.first() {
        md.language = first.clone();
    }
    for id in &raw.identifiers {
        let value = id.value.trim();
        if value.is_empty() {
            continue;
        }
        md.identifiers.push(IdentifierEntry {
            id: id.id.trim().to_string(),
            scheme: id.scheme.trim().to_string(),
            value: value.to_string(),
        });
    }
    let unique_id = doc.unique_identifier.trim();
    for identifier in &md.identifiers {
        if !unique_id.is_empty() && identifier.id == unique_id {
            md.identifier = identifier.value.clone();
            break;
        }
    }
    if md.identifier.is_empty() {
        if let Some(first) = md.identifiers.first() {
            md.identifier = first.value.clone();
        }
    }
    if let Some(v) = first_nonblank(&raw.publishers) {
        md.publisher = v;
    }
    if let Some(v) = first_nonblank(&raw.descriptions) {
        md.description = v;
    }
    for s in &raw.subjects {
        let v = s.trim();
        if !v.is_empty() {
            md.subjects.push(v.to_string());
        }
    }
    if let Some(v) = first_nonblank(&raw.dates) {
        md.date = v;
    }
    for meta in &raw.metas {
        if meta.property.trim() == "dcterms:modified" {
            let v = meta.value.trim();
            if !v.is_empty() {
                md.modified = v.to_string();
                break;
            }
        }
    }

    let chosen = collections
        .iter()
        .find(|c| c.typ.is_empty() || c.typ.eq_ignore_ascii_case("series"))
        .or_else(|| collections.first());
    if let Some(c) = chosen {
        md.series = c.name.clone();
        md.series_index = c.index.clone();
    }
    for meta in &raw.metas {
        let name = meta.name.trim();
        let content = meta.content.trim();
        match name {
            "calibre:series" => {
                if md.series.is_empty() {
                    md.series = content.to_string();
                }
            }
            "calibre:series_index" => {
                if md.series_index.is_empty() {
                    md.series_index = content.to_string();
                }
            }
            _ => {}
        }
    }
    let mut acc = Collector::default();
    for meta in &raw.metas {
        if !meta.refines.trim().is_empty() {
            continue;
        }
        let mut property = meta.property.trim().to_string();
        let mut value = meta.value.trim().to_string();
        if property.is_empty() {
            property = meta.name.trim().to_string();
            if value.is_empty() {
                value = meta.content.trim().to_string();
            }
        } else if value.is_empty() {
            value = meta.content.trim().to_string();
        }
        match property.to_lowercase().as_str() {
            "media:active-class" => {
                if md.media_active_class.is_empty() {
                    md.media_active_class = value;
                }
            }
            "media:playback-active-class" => {}
            _ => acc.add_property(&property, &value),
        }
    }
    md.accessibility = acc.result();
    md
}

fn seq_less(a: i64, b: i64) -> bool {
    a > 0 && (b == 0 || (b > 0 && a < b))
}

fn choose_main_title(titles: &[TitleEntry]) -> String {
    let mut best: Option<usize> = None;
    for (i, t) in titles.iter().enumerate() {
        if !t.kind.eq_ignore_ascii_case("main") {
            continue;
        }
        if best.is_none_or(|b| seq_less(t.display_seq, titles[b].display_seq)) {
            best = Some(i);
        }
    }
    if let Some(b) = best {
        return titles[b].value.clone();
    }
    for (i, t) in titles.iter().enumerate() {
        if t.display_seq <= 0 {
            continue;
        }
        if best.is_none_or(|b| titles[b].display_seq == 0 || t.display_seq < titles[b].display_seq) {
            best = Some(i);
        }
    }
    if let Some(b) = best {
        return titles[b].value.clone();
    }
    titles.first().map(|t| t.value.clone()).unwrap_or_default()
}

fn choose_authors(creators: &[CreatorEntry]) -> Vec<String> {
    let is_author = |role: &str| {
        let r = role.to_lowercase();
        r == "aut" || r == "author"
    };
    let has_author_role = creators.iter().any(|c| is_author(&c.role));
    let mut selected: Vec<&CreatorEntry> = creators
        .iter()
        .filter(|c| !has_author_role || c.role.is_empty() || is_author(&c.role))
        .collect();
    if selected.is_empty() {
        selected = creators.iter().collect();
    }
    selected.sort_by(|a, b| {
        if seq_less(a.display_seq, b.display_seq) {
            std::cmp::Ordering::Less
        } else if seq_less(b.display_seq, a.display_seq) {
            std::cmp::Ordering::Greater
        } else {
            std::cmp::Ordering::Equal
        }
    });
    selected.iter().map(|c| c.name.clone()).collect()
}
