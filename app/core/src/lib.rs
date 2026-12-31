//! Emberquire's domain core in Rust: models and the local SQLite store.
//!
//! No UI or nsh dependencies: the TSX app reaches it through
//! `ext/emberquire-native`. The schema (`migrations/`) is the one the Go
//! implementation shipped, so existing databases open unchanged.

pub mod model;
pub mod store;
pub mod ts;

pub use model::{
    AccessibilityInfo, Annotation, Book, BookInfo, Bookmark, Citation, Conversation, Locator,
    Message, ReadingStat, SearchHit, Shelf, TextChunk,
};
pub use store::{Error, Store};
