use serde::{Deserialize, Serialize};

/// A book in the library (mirrors Go `core.Book`; JSON keys are the same so
/// outbox payloads stay compatible with the sync server).
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Book {
    pub id: String,
    pub hash: String,
    pub format: String,
    pub path: String,
    pub size: i64,
    pub title: String,
    pub author: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub cover: String,
    /// Unix milliseconds. (Go serialises RFC 3339; the sync payload adapter
    /// is a follow-up with the sync port.)
    #[serde(rename = "addedAt")]
    pub added_at: i64,
}
