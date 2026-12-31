//! The app's Rust, an nshm of its own (`nsh.json` `"dependencies"`): what
//! the TSX imports from `emberquire-native`. The domain logic lives in
//! `../../core` (`emberquire-core`, no UI dependencies); this crate only
//! exposes it to TSX. Declarations are generated into
//! `.nsh/types/emberquire-native.d.ts`.
//!
//! Rows cross to TSX as JSON strings of the serde models (typed once in
//! `ui/*.ts`); JSON in goes the same way.

use emberquire_core::{Book, Locator, Store};
use nsh_core::prelude::*;

#[native_module("emberquire-native")]
fn native(registry: &mut Registry) {
    registry.class::<Library>();
}

fn err(e: impl ToString) -> String {
    e.to_string()
}

/// The local library: books, shelves, tags, progress… in the SQLite store.
#[class]
pub struct Library {
    store: Store,
}

#[class]
impl Library {
    /// A library in memory (tests, previews).
    pub fn new() -> Self {
        Library {
            store: Store::open_in_memory().expect("in-memory store"),
        }
    }

    /// Opens (creating and migrating) the library database at `path`.
    pub fn open(path: String) -> Result<Library, String> {
        if let Some(parent) = std::path::Path::new(&path).parent() {
            std::fs::create_dir_all(parent).map_err(err)?;
        }
        Store::open(path)
            .map(|store| Library { store })
            .map_err(err)
    }

    /// The live books, newest first, as a JSON array of `Book`.
    pub fn books_json(&self) -> Result<String, String> {
        serde_json::to_string(&self.store.books().map_err(err)?).map_err(err)
    }

    /// Everything the bookshelf screen shows, in one read (`ShelfData` JSON:
    /// books, shelves, per-book shelf / progress / marks / tags, and the
    /// synced sort and format preferences).
    pub fn shelf_data_json(&self) -> Result<String, String> {
        serde_json::to_string(&self.store.shelf_data().map_err(err)?).map_err(err)
    }

    /// The book-details dialog's payload (`BookInfo` JSON).
    pub fn book_info_json(&self, id: String) -> Result<String, String> {
        serde_json::to_string(&self.store.book_info(&id).map_err(err)?).map_err(err)
    }

    /// Full-text search over the books' text (`SearchHit[]` JSON; CJK
    /// queries match substrings).
    pub fn search_json(&self, query: String) -> Result<String, String> {
        serde_json::to_string(&self.store.search(&query).map_err(err)?).map_err(err)
    }

    /// Adds a book given as JSON; `false` when its hash is already there.
    pub fn add_book_json(&mut self, json: String) -> Result<bool, String> {
        let book: Book = serde_json::from_str(&json).map_err(err)?;
        self.store.add_book(&book, &[]).map_err(err)
    }

    /// Removes a book (synced as a delete).
    pub fn delete_book(&mut self, id: String) -> Result<(), String> {
        self.store.delete_book(&id).map_err(err)
    }

    /// Renames a book (title may not be blank).
    pub fn update_book_meta(
        &mut self,
        id: String,
        title: String,
        author: String,
    ) -> Result<(), String> {
        self.store
            .update_book_meta(&id, &title, &author)
            .map_err(err)
    }

    /// Creates a shelf (group); returns it as `Shelf` JSON.
    pub fn create_shelf(&mut self, name: String) -> Result<String, String> {
        serde_json::to_string(&self.store.create_shelf(&name).map_err(err)?).map_err(err)
    }
    /// Renames a shelf (the name may not be blank).
    pub fn rename_shelf(&mut self, id: String, name: String) -> Result<(), String> {
        self.store.rename_shelf(&id, &name).map_err(err)
    }

    /// Deletes a shelf; its books go back to unfiled.
    pub fn delete_shelf(&mut self, id: String) -> Result<(), String> {
        self.store.delete_shelf(&id).map_err(err)
    }

    /// Moves a shelf one place up (`dir` -1) or down (`dir` 1).
    pub fn reorder_shelf(&mut self, id: String, dir: i32) -> Result<(), String> {
        self.store.reorder_shelf(&id, dir as i64).map_err(err)
    }

    /// Puts a book in exactly one shelf (`""` = unfiled): leaves its current
    /// shelf first, like the one-group-per-book shelf UI.
    pub fn move_book_to_shelf(&mut self, book_id: String, shelf_id: String) -> Result<(), String> {
        let current = self.store.shelf_of(&book_id).map_err(err)?;
        if current == shelf_id {
            return Ok(());
        }
        if !current.is_empty() {
            self.store
                .remove_from_shelf(&current, &book_id)
                .map_err(err)?;
        }
        if !shelf_id.is_empty() {
            self.store.add_to_shelf(&shelf_id, &book_id).map_err(err)?;
        }
        Ok(())
    }

    /// Tags a book (idempotent; names may not be blank or contain `:`).
    pub fn tag_book(&mut self, book_id: String, name: String) -> Result<(), String> {
        self.store.tag_book(&book_id, &name).map_err(err)
    }

    /// Removes a tag from a book.
    pub fn untag_book(&mut self, book_id: String, name: String) -> Result<(), String> {
        self.store.untag_book(&book_id, &name).map_err(err)
    }

    /// Saves reading progress given as `Locator` JSON.
    pub fn save_progress_json(&mut self, book_id: String, locator: String) -> Result<(), String> {
        let locator: Locator = serde_json::from_str(&locator).map_err(err)?;
        self.store.save_progress(&book_id, &locator).map_err(err)
    }

    /// Stores a synced preference (`shelf.sort`, `shelf.format`, `reader.*`).
    pub fn set_synced_setting(&mut self, key: String, value: String) -> Result<(), String> {
        self.store.set_synced_setting(&key, &value).map_err(err)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn open_creates_missing_parent_directories() {
        let root =
            std::env::temp_dir().join(format!("emberquire-native-open-{}", std::process::id()));
        let path = root.join("nested").join("library.sqlite");
        let library = Library::open(path.to_string_lossy().into_owned()).unwrap();
        drop(library);
        assert!(path.exists());
        let _ = std::fs::remove_dir_all(root);
    }
}
