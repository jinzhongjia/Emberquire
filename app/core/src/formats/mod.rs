//! Book format parsers, ported from Go's `internal/formats`.
//!
//! Every parser works on in-memory bytes and enforces the same size caps
//! as the Go implementation, so a hostile file cannot make us allocate
//! without bound.

mod error;

pub mod cbr;
pub mod cbz;
pub mod fb2;
pub mod mobi;
pub mod text;

#[cfg(test)]
mod testutil;

pub use error::FormatError;
