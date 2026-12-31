//! Rendition (fixed-layout) properties and spine items (port of
//! `rendition.go`).

use super::package::PackageDocument;

/// Global EPUB3 rendition properties and the spine page progression
/// direction. Per-item overrides live on [`SpineItem`].
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Rendition {
    pub layout: String,
    pub orientation: String,
    pub spread: String,
    pub flow: String,
    pub viewport: String,
    pub page_progression_direction: String,
}

/// One itemref in reading order with its resolved resource and effective
/// rendition settings.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SpineItem {
    pub path: String,
    pub media_type: String,
    pub linear: bool,
    pub properties: Vec<String>,
    pub layout: String,
    pub orientation: String,
    pub spread: String,
    pub flow: String,
    pub viewport: String,
    pub page_spread: String,
    /// CFI package path metadata for the itemref.
    pub item_ref_id: String,
    pub spine_step: usize,
    pub item_ref_step: usize,
}

/// One manifest entry, including fallback and media overlay references.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ManifestItem {
    pub id: String,
    pub href: String,
    pub path: String,
    pub media_type: String,
    pub properties: Vec<String>,
    pub fallback: String,
    pub media_overlay: String,
}

pub fn parse_rendition(doc: &PackageDocument) -> Rendition {
    let mut r = Rendition {
        page_progression_direction: doc.spine.page_progression_direction.trim().to_string(),
        ..Default::default()
    };
    for meta in &doc.metadata.metas {
        if !meta.refines.trim().is_empty() {
            continue;
        }
        let mut property = meta.property.trim().to_string();
        let mut value = meta.value.trim().to_string();
        if property.is_empty() {
            property = meta.name.trim().to_string();
            value = meta.content.trim().to_string();
        } else if value.is_empty() {
            value = meta.content.trim().to_string();
        }
        if value.is_empty() {
            continue;
        }
        match property.as_str() {
            "rendition:layout" => r.layout = value,
            "rendition:orientation" => r.orientation = value,
            "rendition:spread" => r.spread = value,
            "rendition:flow" => r.flow = value,
            "rendition:viewport" => r.viewport = value,
            _ => {}
        }
    }
    r
}

impl SpineItem {
    /// An itemref override or the global rendition:layout when present,
    /// otherwise reflowable.
    pub fn effective_layout(&self) -> &'static str {
        if self.layout.trim().eq_ignore_ascii_case("pre-paginated") {
            "pre-paginated"
        } else {
            "reflowable"
        }
    }

    /// rendition:spread, defaulting to auto when unset or unrecognized.
    pub fn effective_spread(&self) -> &'static str {
        match self.spread.trim().to_lowercase().as_str() {
            "none" => "none",
            "landscape" => "landscape",
            "portrait" => "portrait",
            "both" => "both",
            _ => "auto",
        }
    }
}

pub fn apply_spine_properties(item: &mut SpineItem, properties: &[String]) {
    for property in properties {
        let set = |prefix: &str, dst: &mut String| -> bool {
            if let Some(v) = property.strip_prefix(prefix) {
                if !v.is_empty() {
                    *dst = v.to_string();
                }
                true
            } else {
                false
            }
        };
        if set("rendition:layout-", &mut item.layout)
            || set("rendition:orientation-", &mut item.orientation)
            || set("rendition:spread-", &mut item.spread)
            || set("rendition:flow-", &mut item.flow)
            || set("rendition:viewport-", &mut item.viewport)
        {
            continue;
        }
        if let Some(v) = property.strip_prefix("page-spread-") {
            if matches!(v, "left" | "right" | "center") {
                item.page_spread = v.to_string();
            }
        }
    }
}
