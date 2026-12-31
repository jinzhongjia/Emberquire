//! Domain models. Field names and `omitempty` rules mirror the Go structs in
//! `internal/core/models.go`, so sync payloads (outbox JSON) are
//! interchangeable between the two implementations. Timestamps are Unix
//! milliseconds in memory and RFC 3339 on the wire (see [`crate::ts`]).

use serde::{Deserialize, Serialize};

fn is_zero_i64(n: &i64) -> bool {
    *n == 0
}
fn is_zero_f64(n: &f64) -> bool {
    *n == 0.0
}

/// A book in the library (Go `core.Book`).
#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
pub struct Book {
    pub id: String,
    #[serde(default)]
    pub hash: String,
    #[serde(default)]
    pub format: String,
    #[serde(default)]
    pub path: String,
    #[serde(default)]
    pub size: i64,
    #[serde(default)]
    pub title: String,
    #[serde(default)]
    pub author: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub cover: String,
    #[serde(rename = "addedAt", default, with = "crate::ts")]
    pub added_at: i64,
}

/// Where a reader is in a book (Go `core.Locator`).
#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
pub struct Locator {
    #[serde(default)]
    pub kind: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub cfi: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub href: String,
    #[serde(rename = "spineIndex", default, skip_serializing_if = "is_zero_i64")]
    pub spine_index: i64,
    #[serde(default, skip_serializing_if = "is_zero_i64")]
    pub page: i64,
    #[serde(default, skip_serializing_if = "is_zero_f64")]
    pub x: f64,
    #[serde(default, skip_serializing_if = "is_zero_f64")]
    pub y: f64,
    #[serde(default)]
    pub percent: f64,
}

/// One indexable unit of a book's text: a chapter (EPUB) or page (PDF).
#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
pub struct TextChunk {
    pub id: String,
    pub path: String,
    pub text: String,
}

/// A full-text match inside a book.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct SearchHit {
    pub book: Book,
    #[serde(rename = "chunkId")]
    pub chunk_id: String,
    pub snippet: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub cfi: String,
}

impl SearchHit {
    /// The navigation index carried by the chunk (spine index / page).
    pub fn index(&self) -> i64 {
        self.chunk_id.parse().unwrap_or(0)
    }
}

#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
pub struct Bookmark {
    pub id: String,
    #[serde(rename = "bookId", default)]
    pub book_id: String,
    #[serde(default)]
    pub locator: Locator,
    #[serde(default)]
    pub label: String,
    #[serde(rename = "createdAt", default, with = "crate::ts")]
    pub created_at: i64,
}

/// A highlight/note anchored at a locator.
#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
pub struct Annotation {
    #[serde(default)]
    pub id: String,
    #[serde(rename = "bookId", default)]
    pub book_id: String,
    #[serde(default)]
    pub locator: Locator,
    #[serde(default)]
    pub color: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub text: String,
    #[serde(default)]
    pub note: String,
    /// `"ai"` for generated summaries/notes.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub source: String,
    #[serde(rename = "createdAt", default, with = "crate::ts")]
    pub created_at: i64,
    #[serde(rename = "updatedAt", default, with = "crate::ts")]
    pub updated_at: i64,
}

/// A named grouping of books; membership rows sync as `shelfID:bookID`.
#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
pub struct Shelf {
    #[serde(default)]
    pub id: String,
    #[serde(default)]
    pub name: String,
    #[serde(default, skip_serializing_if = "is_zero_i64")]
    pub position: i64,
    #[serde(rename = "createdAt", default, with = "crate::ts")]
    pub created_at: i64,
}

#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
pub struct Conversation {
    #[serde(default)]
    pub id: String,
    #[serde(rename = "bookId", default, skip_serializing_if = "String::is_empty")]
    pub book_id: String,
    #[serde(default)]
    pub title: String,
    #[serde(rename = "createdAt", default, with = "crate::ts")]
    pub created_at: i64,
}

/// Links an assistant answer to a section used as RAG context.
#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
pub struct Citation {
    #[serde(rename = "chunkId", default)]
    pub chunk_id: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub title: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub cfi: String,
}

#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
pub struct Message {
    #[serde(default)]
    pub id: String,
    #[serde(rename = "conversationId", default)]
    pub conversation_id: String,
    #[serde(default)]
    pub role: String,
    #[serde(default)]
    pub content: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub citations: Vec<Citation>,
    #[serde(rename = "createdAt", default, with = "crate::ts")]
    pub created_at: i64,
}

/// Accumulated local-only reading time for a book (Go has no JSON tags, so
/// the keys are the Go field names).
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct ReadingStat {
    #[serde(rename = "BookID")]
    pub book_id: String,
    #[serde(rename = "Seconds")]
    pub seconds: i64,
    #[serde(rename = "Days")]
    pub days: i64,
}
