use serde::{Deserialize, Serialize};

use super::{BookStore, Library, Result};
use crate::formats::epub;
use crate::model::Book;

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AccessibilityInfo {
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub access_modes: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub access_mode_sufficient: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub accessibility_features: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub accessibility_hazards: Vec<String>,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub accessibility_summary: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub conforms_to: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub certified_by: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub certifier_credential: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub certifier_report: Vec<String>,
    #[serde(default, rename = "accessibilityAPI", skip_serializing_if = "Vec::is_empty")]
    pub accessibility_api: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub accessibility_control: Vec<String>,
}

/// Book-details payload shown in the info dialog (Go `core.BookInfo`).
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct BookInfo {
    pub book: Book,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub language: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub identifier: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub publisher: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub description: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub series: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub series_index: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub subjects: Vec<String>,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub date: String,
    #[serde(default, skip_serializing_if = "is_zero")]
    pub chapters: usize,
    pub accessibility: AccessibilityInfo,
}

fn is_zero(n: &usize) -> bool {
    *n == 0
}

impl<S: BookStore> Library<S> {
    /// Reads display metadata (including EPUB accessibility metadata).
    pub fn book_info(&self, id: &str) -> Result<BookInfo> {
        let book = self.store.book(id)?;
        let mut info = BookInfo {
            book: book.clone(),
            language: String::new(),
            identifier: String::new(),
            publisher: String::new(),
            description: String::new(),
            series: String::new(),
            series_index: String::new(),
            subjects: vec![],
            date: String::new(),
            chapters: 0,
            accessibility: AccessibilityInfo::default(),
        };
        // Cloud-only books (no path) and non-EPUB formats only have the
        // bibliographic fields.
        if book.path.is_empty() || book.format != "epub" {
            return Ok(info);
        }
        let (_, file) = self.open_book(id)?;
        let size = file.metadata()?.len();
        let pub_ = epub::Publication::open(file, size)?;
        let md = &pub_.metadata;
        info.language = md.language.clone();
        info.identifier = md.identifier.clone();
        info.publisher = md.publisher.clone();
        info.description = md.description.clone();
        info.series = md.series.clone();
        info.series_index = md.series_index.clone();
        info.subjects = md.subjects.clone();
        info.date = md.date.clone();
        info.chapters = pub_.spine.len();
        let a = &md.accessibility;
        info.accessibility = AccessibilityInfo {
            access_modes: a.access_modes.clone(),
            access_mode_sufficient: a.access_mode_sufficient.clone(),
            accessibility_features: a.accessibility_features.clone(),
            accessibility_hazards: a.accessibility_hazards.clone(),
            accessibility_summary: a.accessibility_summary.clone(),
            conforms_to: a.conforms_to.clone(),
            certified_by: a.certified_by.clone(),
            certifier_credential: a.certifier_credential.clone(),
            certifier_report: a.certifier_report.clone(),
            accessibility_api: a.accessibility_api.clone(),
            accessibility_control: a.accessibility_control.clone(),
        };
        Ok(info)
    }
}
