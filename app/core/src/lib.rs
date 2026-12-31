//! Emberquire's domain core in Rust: models and the local SQLite store.
//!
//! No UI or nsh dependencies: the TSX app reaches it through
//! `ext/emberquire-native`. The schema (`migrations/`) is the one the Go
//! implementation shipped, so existing databases open unchanged.

pub mod ai;
pub mod crypto;
pub mod export;
pub mod model;
pub mod net;
pub mod store;
pub mod sync;

pub use model::Book;
pub use store::{Error, Store};
