//! The app's Rust, an nshm of its own (`nsh.json` `"dependencies"`): what
//! `App.tsx` imports from `emberquire-native`. The domain logic lives in
//! `../../core` (`emberquire-core`, no UI dependencies); this crate only
//! exposes it to TSX. Declarations are generated into
//! `.nsh/types/emberquire-native.d.ts`.

mod reader;

use emberquire_core::{Book, Store, render::Locator};
use nsh_core::prelude::*;

#[native_module("emberquire-native")]
fn native(registry: &mut Registry) {
    registry.class::<Library>();
    registry.class::<reader::Reader>();
}

/// The local library: books in the SQLite store. Rows cross to TSX as JSON
/// (`Book[]`, the shape of `emberquire_core::Book`).
#[class]
pub struct Library {
    store: Store,
}

#[class]
impl Library {
    /// A library in memory (tests, previews).
    pub fn new() -> Self {
        Library { store: Store::open_in_memory().expect("in-memory store") }
    }

    /// Opens (creating and migrating) the library database at `path`.
    pub fn open(path: String) -> Result<Library, String> {
        Store::open(path).map(|store| Library { store }).map_err(|e| e.to_string())
    }

    /// The live books, newest first, as a JSON array.
    pub fn books_json(&self) -> Result<String, String> {
        let books = self.store.books().map_err(|e| e.to_string())?;
        serde_json::to_string(&books).map_err(|e| e.to_string())
    }

    /// Adds a book given as JSON; `false` when its hash is already there.
    pub fn add_book_json(&mut self, json: String) -> Result<bool, String> {
        let book: Book = serde_json::from_str(&json).map_err(|e| e.to_string())?;
        self.store.add_book(&book, &[]).map_err(|e| e.to_string())
    }

    /// Removes a book (synced as a delete).
    pub fn delete_book(&mut self, id: String) -> Result<(), String> {
        self.store.delete_book(&id).map_err(|e| e.to_string())
    }

    /// Saves where `book_id` is being read (a `Locator` as JSON).
    pub fn save_progress_json(&mut self, book_id: String, locator: String) -> Result<(), String> {
        let loc: Locator = serde_json::from_str(&locator).map_err(|e| e.to_string())?;
        self.store.save_progress(&book_id, &loc).map_err(|e| e.to_string())
    }

    /// The saved `Locator` of `book_id` as JSON, or an empty string.
    pub fn progress_json(&self, book_id: String) -> Result<String, String> {
        match self.store.progress(&book_id).map_err(|e| e.to_string())? {
            Some(l) => serde_json::to_string(&l).map_err(|e| e.to_string()),
            None => Ok(String::new()),
        }
    }
}
