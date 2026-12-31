//! Rust counterparts of every case in Go's `internal/store/store_test.go` and
//! `cfi_test.go` (named after the Go test they mirror), plus checks for the
//! parts the Go suite never covered: CJK search, reading time, and that the
//! JSON written here is what Go writes.

use super::*;
use crate::model::{Annotation, Book, Citation, Locator, Message, TextChunk};

fn mem() -> Store {
    Store::open_in_memory().unwrap()
}

fn book(id: &str, hash: &str, title: &str) -> Book {
    Book {
        id: id.into(),
        hash: hash.into(),
        format: "epub".into(),
        path: format!("books/{id}.epub"),
        title: title.into(),
        added_at: now_ms(),
        ..Default::default()
    }
}

fn epub_loc(spine: i64, percent: f64) -> Locator {
    Locator {
        kind: "epub".into(),
        spine_index: spine,
        percent,
        ..Default::default()
    }
}

fn count(s: &Store, sql: &str) -> i64 {
    s.db.query_row(sql, [], |r| r.get(0)).unwrap()
}

struct TempDb(std::path::PathBuf);
impl TempDb {
    fn new(name: &str) -> Self {
        let dir = std::env::temp_dir().join(format!("emberquire-store-{}-{}", name, new_id()));
        std::fs::create_dir_all(&dir).unwrap();
        TempDb(dir.join("library.sqlite"))
    }
}
impl Drop for TempDb {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(self.0.parent().unwrap());
    }
}

const HLC_DEV: &str = "0123456789ABCDEFGHJKMNPQRS";

fn remote(
    seq: i64,
    op_id: &str,
    entity: &str,
    entity_id: &str,
    n: u64,
    kind: &str,
    payload: &str,
) -> RemoteOp {
    RemoteOp {
        seq,
        op_id: op_id.into(),
        device_id: "dev-1".into(),
        entity: entity.into(),
        entity_id: entity_id.into(),
        hlc: format!("{n:016x}-00000000@{HLC_DEV}"),
        kind: kind.into(),
        payload: payload.into(),
    }
}

#[test]
fn persistence_and_outbox() {
    let db = TempDb::new("persist");
    let b = book("book-1", "hash-1", "测试书籍");
    let loc = Locator {
        kind: "epub".into(),
        cfi: "epubcfi(/6/2)".into(),
        percent: 0.42,
        ..Default::default()
    };
    {
        let mut s = Store::open(&db.0).unwrap();
        assert!(s.add_book(&b, &[]).unwrap());
        assert!(!s.add_book(&b, &[]).unwrap(), "dedup");
        s.save_progress(&b.id, &loc).unwrap();
        assert_eq!(count(&s, "SELECT count(*) FROM outbox"), 2);
    }
    let s = Store::open(&db.0).unwrap();
    let books = s.books().unwrap();
    assert_eq!(books.len(), 1);
    assert_eq!(books[0].title, b.title);
    assert_eq!(s.progress(&b.id).unwrap(), loc);
}

#[test]
fn business_write_rolls_back_with_outbox() {
    let mut s = mem();
    s.db.execute_batch("CREATE TRIGGER fail_outbox BEFORE INSERT ON outbox BEGIN SELECT RAISE(ABORT, 'forced failure'); END").unwrap();
    assert!(
        s.add_book(&book("book-1", "hash-1", "x"), &[]).is_err(),
        "expected outbox failure"
    );
    assert!(
        s.books().unwrap().is_empty(),
        "business write was not rolled back"
    );
}

#[test]
fn delete_book() {
    let mut s = mem();
    let b = book("book-1", "hash-1", "删除我");
    s.add_book(
        &b,
        &[TextChunk {
            id: "0".into(),
            path: "a.xhtml".into(),
            text: "将被删除的正文".into(),
        }],
    )
    .unwrap();
    assert_eq!(
        s.search("将被删除").unwrap().len(),
        1,
        "indexed before delete"
    );
    s.delete_book(&b.id).unwrap();
    assert!(
        s.search("将被删除").unwrap().is_empty(),
        "deleted book still searchable"
    );
    assert!(s.books().unwrap().is_empty());
    assert!(matches!(s.book(&b.id), Err(Error::NotFound)));
    let kind: String =
        s.db.query_row(
            "SELECT kind FROM outbox WHERE entity_id = ?1 ORDER BY seq DESC",
            [&b.id],
            |r| r.get(0),
        )
        .unwrap();
    assert_eq!(kind, "delete");
    assert!(
        matches!(s.delete_book(&b.id), Err(Error::NotFound)),
        "double delete"
    );
}

#[test]
fn bookmarks() {
    let mut s = mem();
    let b = book("book-1", "hash-1", "");
    s.add_book(&b, &[]).unwrap();
    let loc = Locator {
        kind: "epub".into(),
        spine_index: 1,
        href: "OPS/b.xhtml".into(),
        percent: 0.5,
        ..Default::default()
    };
    let mark = s.add_bookmark(&b.id, &loc, "第 2 章").unwrap();
    let marks = s.bookmarks(&b.id).unwrap();
    assert_eq!(marks.len(), 1);
    assert_eq!(
        (marks[0].label.as_str(), marks[0].locator.spine_index),
        ("第 2 章", 1)
    );
    s.delete_bookmark(&mark.id).unwrap();
    assert!(
        s.bookmarks(&b.id).unwrap().is_empty(),
        "deleted bookmark still listed"
    );
    assert!(
        matches!(s.delete_bookmark(&mark.id), Err(Error::NotFound)),
        "double delete"
    );
    assert_eq!(
        count(
            &s,
            "SELECT count(*) FROM outbox WHERE entity = 'bookmark' AND kind = 'upsert'"
        ),
        1
    );
    assert_eq!(
        count(
            &s,
            "SELECT count(*) FROM outbox WHERE entity = 'bookmark' AND kind = 'delete'"
        ),
        1
    );
}

#[test]
fn settings() {
    let mut s = mem();
    assert_eq!(s.setting("reader.theme").unwrap(), None, "unset setting");
    s.set_setting("reader.theme", "dark").unwrap();
    s.set_setting("reader.theme", "sepia").unwrap();
    assert_eq!(s.setting("reader.theme").unwrap().as_deref(), Some("sepia"));
    assert_eq!(
        count(&s, "SELECT count(*) FROM outbox"),
        0,
        "local settings are not synced"
    );
    s.set_synced_setting("reader.font_scale", "1.2").unwrap();
    assert_eq!(
        s.setting("reader.font_scale").unwrap().as_deref(),
        Some("1.2")
    );
    assert_eq!(
        count(&s, "SELECT count(*) FROM outbox WHERE entity = 'setting'"),
        1
    );
}

#[test]
fn invalid_progress_does_not_enqueue() {
    let mut s = mem();
    for percent in [-1.0, 1.1, f64::NAN, f64::INFINITY] {
        assert!(
            s.save_progress("missing", &epub_loc(0, percent)).is_err(),
            "accepted percent {percent}"
        );
    }
    assert!(
        s.save_progress(
            "missing",
            &Locator {
                page: -1,
                percent: 0.5,
                ..Default::default()
            }
        )
        .is_err(),
        "accepted negative page"
    );
    assert!(
        s.save_progress("missing", &epub_loc(0, 0.5)).is_err(),
        "foreign key was not enforced"
    );
    assert_eq!(count(&s, "SELECT count(*) FROM outbox"), 0);
}

#[test]
fn annotations() {
    let mut s = mem();
    let b = book("book-a", "hash-a", "A");
    s.add_book(&b, &[]).unwrap();
    let mut ann = s
        .upsert_annotation(Annotation {
            book_id: b.id.clone(),
            locator: epub_loc(2, 0.2),
            color: "yellow".into(),
            note: "要点".into(),
            source: "ai".into(),
            ..Default::default()
        })
        .unwrap();
    assert!(!ann.id.is_empty());
    ann.note = "修订要点".into();
    s.upsert_annotation(ann.clone()).unwrap();
    let list = s.annotations(&b.id).unwrap();
    assert_eq!(list.len(), 1);
    assert_eq!(
        (
            list[0].note.as_str(),
            list[0].color.as_str(),
            list[0].source.as_str()
        ),
        ("修订要点", "yellow", "ai")
    );
    s.delete_annotation(&ann.id).unwrap();
    assert!(s.annotations(&b.id).unwrap().is_empty());
    let ops = s.outbox(10).unwrap();
    let upserts = ops
        .iter()
        .filter(|o| o.entity == "annotation" && o.kind != "delete")
        .count();
    let deletes = ops
        .iter()
        .filter(|o| o.entity == "annotation" && o.kind == "delete")
        .count();
    assert_eq!((upserts, deletes), (2, 1));
}

#[test]
fn shelves() {
    let mut s = mem();
    let b = book("book-s", "hash-s", "S");
    s.add_book(&b, &[]).unwrap();
    let shelf = s.create_shelf("科幻").unwrap();
    assert!(!shelf.id.is_empty());
    s.add_to_shelf(&shelf.id, &b.id).unwrap();
    assert_eq!(s.shelf_of(&b.id).unwrap(), shelf.id);
    assert!(
        s.books_in_shelf(&shelf.id).unwrap().contains(&b.id),
        "books_in_shelf missing book"
    );
    s.remove_from_shelf(&shelf.id, &b.id).unwrap();
    assert_eq!(s.shelf_of(&b.id).unwrap(), "", "after remove");
    s.delete_shelf(&shelf.id).unwrap();
    assert!(s.shelves().unwrap().is_empty(), "after delete");
}

#[test]
fn conversations() {
    let mut s = mem();
    let b = book("book-c", "hash-c", "C");
    s.add_book(&b, &[]).unwrap();
    let conv = s.ensure_conversation(&b.id, "问答").unwrap();
    assert!(!conv.id.is_empty());
    assert_eq!(
        s.ensure_conversation(&b.id, "问答").unwrap().id,
        conv.id,
        "ensure_conversation created a duplicate"
    );
    s.add_message(Message {
        conversation_id: conv.id.clone(),
        role: "user".into(),
        content: "好".into(),
        ..Default::default()
    })
    .unwrap();
    s.add_message(Message {
        conversation_id: conv.id.clone(),
        role: "assistant".into(),
        content: "答".into(),
        citations: vec![Citation {
            chunk_id: "2".into(),
            title: "第二章".into(),
            ..Default::default()
        }],
        ..Default::default()
    })
    .unwrap();
    let msgs = s.messages(&conv.id).unwrap();
    assert_eq!(msgs.len(), 2);
    assert_eq!(
        (msgs[0].role.as_str(), msgs[1].content.as_str()),
        ("user", "答")
    );
    assert_eq!(msgs[1].citations.len(), 1);
    assert_eq!(
        (
            msgs[1].citations[0].chunk_id.as_str(),
            msgs[1].citations[0].title.as_str()
        ),
        ("2", "第二章")
    );
}

#[test]
fn apply_message_citations() {
    let mut s = mem();
    let payload = serde_json::to_string(&Message {
        id: "m1".into(),
        conversation_id: "c1".into(),
        role: "assistant".into(),
        content: "答".into(),
        citations: vec![Citation {
            chunk_id: "4".into(),
            title: "第四节".into(),
            ..Default::default()
        }],
        ..Default::default()
    })
    .unwrap();
    s.apply_remote(
        &[remote(1, "op-1", "message", "m1", 1, "upsert", &payload)],
        1,
    )
    .unwrap();
    let msgs = s.messages("c1").unwrap();
    assert_eq!(msgs.len(), 1);
    assert_eq!(msgs[0].citations.len(), 1);
    assert_eq!(msgs[0].citations[0].chunk_id, "4");
}

#[test]
fn tags() {
    let mut s = mem();
    let b = book("book-t", "hash-t", "T");
    s.add_book(&b, &[]).unwrap();
    s.tag_book(&b.id, "科幻").unwrap();
    s.tag_book(&b.id, "科幻").unwrap(); // idempotent
    assert!(s.tag_book(&b.id, "bad:tag").is_err(), "colon tag accepted");
    assert!(s.tag_book(&b.id, "  ").is_err(), "blank tag accepted");
    let tags = s.tags_for(&[&b.id]).unwrap();
    assert_eq!(
        tags.get(&b.id).map(|t| t.as_slice()),
        Some(&["科幻".to_string()][..])
    );
    assert_eq!(s.tag_names().unwrap(), ["科幻"]);
    s.untag_book(&b.id, "科幻").unwrap();
    assert!(
        s.tags_for(&[&b.id])
            .unwrap()
            .get(&b.id)
            .is_none_or(|t| t.is_empty()),
        "tag not removed"
    );
    assert!(s.tags_for(&[]).unwrap().is_empty());
}

#[test]
fn update_book_meta_enqueues_upsert() {
    let mut s = mem();
    s.add_book(
        &Book {
            size: 3,
            author: "A".into(),
            ..book("b1", "h1", "Old")
        },
        &[],
    )
    .unwrap();
    s.update_book_meta("b1", "New", "B").unwrap();
    let books = s.books().unwrap();
    assert_eq!(
        (books[0].title.as_str(), books[0].author.as_str()),
        ("New", "B")
    );
    let ops = s.outbox(50).unwrap();
    let last = ops
        .iter()
        .rev()
        .find(|o| o.entity == "book")
        .expect("book op");
    assert_eq!(last.kind, "upsert");
    assert!(last.payload.contains("\"title\":\"New\""));
    assert!(
        s.update_book_meta("b1", "  ", "B").is_err(),
        "accepted empty title"
    );
    assert!(
        s.update_book_meta("missing", "T", "").is_err(),
        "updated missing book"
    );
}

#[test]
fn rename_bookmark() {
    let mut s = mem();
    s.add_book(&book("b1", "hb1", "T"), &[]).unwrap();
    let mark = s.add_bookmark("b1", &epub_loc(2, 0.0), "old").unwrap();
    s.rename_bookmark(&mark.id, "new").unwrap();
    assert_eq!(s.bookmarks("b1").unwrap()[0].label, "new");
    assert!(
        s.outbox(50)
            .unwrap()
            .iter()
            .any(|o| o.entity == "bookmark" && o.kind == "upsert"),
        "no bookmark upsert op"
    );
    assert!(
        s.rename_bookmark("missing", "x").is_err(),
        "renamed missing bookmark"
    );
}

#[test]
fn rename_shelf() {
    let mut s = mem();
    let shelf = s.create_shelf("旧名").unwrap();
    s.rename_shelf(&shelf.id, "新名").unwrap();
    assert_eq!(s.shelves().unwrap()[0].name, "新名");
    assert!(
        s.rename_shelf(&shelf.id, "  ").is_err(),
        "accepted empty name"
    );
    assert!(
        s.rename_shelf("missing", "x").is_err(),
        "renamed missing shelf"
    );
}

#[test]
fn reorder_shelf() {
    let mut s = mem();
    let a = s.create_shelf("甲").unwrap();
    let b = s.create_shelf("乙").unwrap();
    s.reorder_shelf(&b.id, -1).unwrap();
    let shelves = s.shelves().unwrap();
    assert_eq!(
        (shelves[0].id.as_str(), shelves[1].id.as_str()),
        (b.id.as_str(), a.id.as_str())
    );
    s.reorder_shelf(&b.id, -1).unwrap(); // already first: no-op, not an error
    assert!(matches!(
        s.reorder_shelf("missing", 1),
        Err(Error::NotFound)
    ));
}

#[test]
fn delete_conversation_cascades() {
    let mut s = mem();
    s.add_book(
        &Book {
            format: "txt".into(),
            ..book("b1", "hc1", "T")
        },
        &[],
    )
    .unwrap();
    let conv = s.create_conversation("b1", "问答").unwrap();
    s.add_message(Message {
        conversation_id: conv.id.clone(),
        role: "user".into(),
        content: "hi".into(),
        ..Default::default()
    })
    .unwrap();
    s.delete_conversation(&conv.id).unwrap();
    assert!(s.conversations("b1").unwrap().is_empty());
    assert!(s.messages(&conv.id).unwrap().is_empty());
    let ops = s.outbox(50).unwrap();
    assert!(
        ops.iter()
            .any(|o| o.entity == "conversation" && o.kind == "delete")
    );
    assert!(
        ops.iter()
            .any(|o| o.entity == "message" && o.kind == "delete")
    );
    assert!(matches!(
        s.delete_conversation(&conv.id),
        Err(Error::NotFound)
    ));
}

#[test]
fn enqueue_snapshot_round_trip() {
    let mut src = mem();
    let b = Book {
        size: 10,
        author: "作者".into(),
        ..book("b1", "h1", "书")
    };
    src.add_book(&b, &[]).unwrap();
    src.save_progress(&b.id, &epub_loc(2, 0.5)).unwrap();
    let mark = src.add_bookmark(&b.id, &epub_loc(1, 0.3), "书签").unwrap();
    let ann = src
        .upsert_annotation(Annotation {
            book_id: b.id.clone(),
            locator: epub_loc(1, 0.0),
            color: "blue".into(),
            text: "原文".into(),
            note: "笔记".into(),
            source: "ai".into(),
            ..Default::default()
        })
        .unwrap();
    let conv = src.create_conversation(&b.id, "讨论").unwrap();
    let msg = src
        .add_message(Message {
            conversation_id: conv.id.clone(),
            role: "assistant".into(),
            content: "回答".into(),
            citations: vec![Citation {
                chunk_id: "1".into(),
                title: "章".into(),
                ..Default::default()
            }],
            ..Default::default()
        })
        .unwrap();
    let shelf = src.create_shelf("分组").unwrap();
    src.add_to_shelf(&shelf.id, &b.id).unwrap();
    src.tag_book(&b.id, "标签").unwrap();
    src.set_synced_setting("reader.theme", "dark").unwrap();
    src.enqueue_snapshot().unwrap();

    let ops = src.outbox(100).unwrap();
    let mut seen = std::collections::BTreeSet::new();
    for op in &ops {
        assert_eq!(op.kind, "upsert", "non-upsert snapshot op: {op:?}");
        seen.insert(op.entity.clone());
    }
    for entity in [
        "book",
        "progress",
        "annotation",
        "bookmark",
        "conversation",
        "message",
        "shelf",
        "shelf_item",
        "tag",
        "setting",
    ] {
        assert!(seen.contains(entity), "snapshot missing {entity}: {ops:?}");
    }

    let mut dst = mem();
    let remote_ops: Vec<RemoteOp> = ops
        .iter()
        .enumerate()
        .map(|(i, op)| RemoteOp {
            seq: i as i64 + 1,
            op_id: op.op_id.clone(),
            device_id: "dev".into(),
            entity: op.entity.clone(),
            entity_id: op.entity_id.clone(),
            hlc: op.hlc.clone(),
            kind: op.kind.clone(),
            payload: op.payload.clone(),
        })
        .collect();
    dst.apply_remote(&remote_ops, remote_ops.len() as i64)
        .unwrap();
    assert_eq!(dst.book(&b.id).unwrap().title, "书");
    assert_eq!(dst.progress(&b.id).unwrap().spine_index, 2);
    let marks = dst.bookmarks(&b.id).unwrap();
    assert_eq!(
        (marks.len(), marks[0].id.as_str(), marks[0].label.as_str()),
        (1, mark.id.as_str(), "书签")
    );
    let anns = dst.annotations(&b.id).unwrap();
    assert_eq!(anns.len(), 1);
    assert_eq!(
        (
            anns[0].id.as_str(),
            anns[0].source.as_str(),
            anns[0].text.as_str()
        ),
        (ann.id.as_str(), "ai", "原文")
    );
    let convs = dst.conversations(&b.id).unwrap();
    assert_eq!((convs.len(), convs[0].id.as_str()), (1, conv.id.as_str()));
    let msgs = dst.messages(&conv.id).unwrap();
    assert_eq!(
        (msgs.len(), msgs[0].id.as_str(), msgs[0].citations.len()),
        (1, msg.id.as_str(), 1)
    );
    let shelves = dst.shelves().unwrap();
    assert_eq!(
        (shelves.len(), shelves[0].id.as_str()),
        (1, shelf.id.as_str())
    );
    assert!(
        dst.books_in_shelf(&shelf.id).unwrap().contains(&b.id),
        "shelf membership missing"
    );
    assert_eq!(dst.tags_for(&[&b.id]).unwrap()[&b.id], ["标签"]);
    assert_eq!(
        dst.setting("reader.theme").unwrap().as_deref(),
        Some("dark")
    );
}

#[test]
fn apply_remote_skips_malformed_op() {
    let mut s = mem();
    let valid_book = serde_json::to_string(&book("b1", "h1", "好")).unwrap();
    let valid_setting = r#"{"key":"reader.theme","value":"dark"}"#;
    let ops = [
        remote(1, "op-1", "book", "b1", 1, "upsert", &valid_book),
        remote(2, "op-2", "annotation", "a1", 2, "upsert", "{broken"),
        remote(
            3,
            "op-3",
            "setting",
            "reader.theme",
            3,
            "upsert",
            valid_setting,
        ),
    ];
    s.apply_remote(&ops, 3).unwrap();
    assert_eq!(s.cursor().unwrap(), 3);
    assert_eq!(s.book("b1").unwrap().title, "好", "valid book not applied");
    assert_eq!(
        s.setting("reader.theme").unwrap().as_deref(),
        Some("dark"),
        "valid setting after bad op not applied"
    );
    assert_eq!(
        count(&s, "SELECT COUNT(*) FROM sync_skips WHERE op_id = 'op-2'"),
        1,
        "sync skip not recorded"
    );
    assert_eq!(
        count(
            &s,
            "SELECT COUNT(*) FROM entities WHERE entity = 'annotation'"
        ),
        0,
        "skipped op must not move the entity clock"
    );
}

#[test]
fn locator_cfi_backward_compatible() {
    let mut s = mem();
    let b = book("book-cfi", "hash-cfi", "CFI 书");
    s.add_book(&b, &[]).unwrap();
    // An old client's reading_state JSON without any CFI field.
    let legacy = r#"{"kind":"epub","href":"OPS/ch2.xhtml","spineIndex":1,"percent":0.25}"#;
    s.db.execute(
        "INSERT INTO reading_state (book_id, locator, percent, hlc, updated_at) VALUES (?1, ?2, ?3, ?4, ?5)",
        params![b.id, legacy, 0.25, "0000000000000001-00000000@DEVICE", now_ms()],
    )
    .unwrap();
    let got = s.progress(&b.id).unwrap();
    assert_eq!(
        (
            got.cfi.as_str(),
            got.spine_index,
            got.href.as_str(),
            got.percent
        ),
        ("", 1, "OPS/ch2.xhtml", 0.25)
    );
    // New writes carry the CFI inside the existing JSON locator column.
    let loc = Locator {
        kind: "epub".into(),
        cfi: "epubcfi(/6/4!/4/2/1:5)".into(),
        href: "OPS/ch2.xhtml".into(),
        spine_index: 1,
        percent: 0.3,
        ..Default::default()
    };
    s.save_progress(&b.id, &loc).unwrap();
    assert_eq!(s.progress(&b.id).unwrap(), loc);
    let raw: String =
        s.db.query_row(
            "SELECT locator FROM reading_state WHERE book_id = ?1",
            [&b.id],
            |r| r.get(0),
        )
        .unwrap();
    assert!(
        raw.contains(r#""cfi":"epubcfi(/6/4!/4/2/1:5)""#) && raw.contains(r#""spineIndex":1"#),
        "stored locator JSON = {raw}"
    );
    // Old remote progress payloads without cfi still apply cleanly.
    let mut dst = mem();
    let old = serde_json::json!({ "bookId": b.id, "locator": { "kind": "epub", "href": "OPS/ch2.xhtml", "spineIndex": 1, "percent": 0.25 } }).to_string();
    dst.apply_remote(
        &[remote(1, "legacy-op", "progress", &b.id, 2, "upsert", &old)],
        1,
    )
    .unwrap();
    let r = dst.progress(&b.id).unwrap();
    assert_eq!((r.cfi.as_str(), r.spine_index), ("", 1));
    // New payloads push the CFI as plain JSON and keep the other fields.
    let new = serde_json::json!({ "bookId": b.id, "locator": loc }).to_string();
    dst.apply_remote(
        &[remote(2, "cfi-op", "progress", &b.id, 3, "upsert", &new)],
        2,
    )
    .unwrap();
    let r = dst.progress(&b.id).unwrap();
    assert_eq!(
        (r.cfi.as_str(), r.spine_index, r.href.as_str()),
        (loc.cfi.as_str(), 1, loc.href.as_str())
    );
}

// ---- beyond the Go suite ----------------------------------------------------

#[test]
fn cjk_substring_search() {
    let mut s = mem();
    s.add_book(
        &book("b1", "h1", "中文"),
        &[TextChunk {
            id: "3".into(),
            path: "第三章".into(),
            text: "夜色笼罩着整座城市，他独自走过长街。".into(),
        }],
    )
    .unwrap();
    s.add_book(
        &book("b2", "h2", "En"),
        &[TextChunk {
            id: "0".into(),
            path: "ch1".into(),
            text: "The quick brown fox".into(),
        }],
    )
    .unwrap();
    for q in ["笼罩", "整座城", "长街", "夜 城市", "独自走过"] {
        let hits = s.search(q).unwrap();
        assert_eq!(hits.len(), 1, "query {q:?}");
        assert_eq!(
            (
                hits[0].book.id.as_str(),
                hits[0].chunk_id.as_str(),
                hits[0].index()
            ),
            ("b1", "3", 3)
        );
        assert!(
            !hits[0].snippet.contains('\u{200b}'),
            "separators leak into snippets"
        );
    }
    assert_eq!(
        super::search::fts_text("\u{3005}\u{3007}"),
        "\u{3005}\u{200b}\u{3007}",
        "Go Han stride entries"
    );
    assert_eq!(
        super::search::fts_text("\u{3005}\u{3006}"),
        "\u{3005}\u{3006}",
        "U+3006 is not in Go's Han table"
    );
    assert_eq!(
        super::search::fts_text("\u{3280}\u{3281}"),
        "\u{3280}\u{3281}",
        "enclosed Hangul extras outside Go's table"
    );
    assert!(s.search("不存在的词").unwrap().is_empty());
    assert!(s.search("   ").unwrap().is_empty());
    assert_eq!(
        s.search("quick FOX").unwrap().len(),
        1,
        "latin terms are case-insensitive and ANDed"
    );
    assert!(
        s.search("quick \"; DROP").unwrap().is_empty(),
        "quotes are escaped, not injected"
    );
    assert_eq!(
        s.section_text("b1", "3").unwrap(),
        "夜色笼罩着整座城市，他独自走过长街。"
    );
    assert_eq!(s.section_paths("b1").unwrap()["3"], "第三章");
    assert_eq!(s.chunk_ids("b1").unwrap(), ["3"]);
}

#[test]
fn reading_time_and_progress_maps() {
    let mut s = mem();
    s.add_book(&book("b1", "h1", "A"), &[]).unwrap();
    s.add_book(&book("b2", "h2", "B"), &[]).unwrap();
    s.record_reading("b1", 60).unwrap();
    s.record_reading("b1", 30).unwrap();
    s.record_reading("b2", 200).unwrap();
    s.record_reading("b2", 0).unwrap();
    let stats = s.reading_stats().unwrap();
    assert_eq!(
        (stats[0].book_id.as_str(), stats[0].seconds, stats[0].days),
        ("b2", 200, 1)
    );
    assert_eq!(
        (stats[1].book_id.as_str(), stats[1].seconds, stats[1].days),
        ("b1", 90, 1)
    );
    assert_eq!(s.reading_total().unwrap(), 290);
    assert_eq!(s.reading_since(1).unwrap(), 290, "today counts");
    assert_eq!(
        s.reading_since(0).unwrap(),
        0,
        "zero days starts tomorrow, like Go"
    );
    assert_eq!(s.reading_since(7).unwrap(), 290);
    s.db.execute(
        "INSERT INTO reading_time VALUES ('b1', date('now', 'localtime', '-3 days'), 1000)",
        [],
    )
    .unwrap();
    assert_eq!(s.reading_since(2).unwrap(), 290);
    assert_eq!(s.reading_since(4).unwrap(), 1290);
    assert_eq!(
        count(
            &s,
            "SELECT count(*) FROM outbox WHERE entity = 'reading_time'"
        ),
        0,
        "reading time never syncs"
    );

    s.save_progress("b1", &epub_loc(1, 0.4)).unwrap();
    assert_eq!(s.progress_by_book().unwrap()["b1"], 0.4);
    assert!(s.progress_times().unwrap()["b1"] > 0);
    assert!(matches!(s.progress("b2"), Err(Error::NotFound)));
}

#[test]
fn mark_counts_and_embeddings_and_misc() {
    let mut s = mem();
    s.add_book(
        &book("b1", "h1", "A"),
        &[
            TextChunk {
                id: "2".into(),
                path: "p".into(),
                text: "x".into(),
            },
            TextChunk {
                id: "10".into(),
                path: "q".into(),
                text: "y".into(),
            },
        ],
    )
    .unwrap();
    s.add_bookmark("b1", &epub_loc(0, 0.0), "m").unwrap();
    s.add_bookmark("b1", &epub_loc(1, 0.0), "n").unwrap();
    s.upsert_annotation(Annotation {
        book_id: "b1".into(),
        locator: epub_loc(0, 0.0),
        color: "red".into(),
        ..Default::default()
    })
    .unwrap();
    assert_eq!(s.mark_counts().unwrap()["b1"], [2, 1]);
    assert_eq!(
        s.chunk_ids("b1").unwrap(),
        ["2", "10"],
        "numeric, not lexical, order"
    );

    s.save_embedding("b1", "2", "m1", &[0.5, -1.0, 2.25])
        .unwrap();
    s.save_embedding("b1", "2", "m1", &[1.0]).unwrap();
    assert_eq!(s.embeddings_for("b1", "m1").unwrap()["2"], [1.0]);
    assert!(s.embeddings_for("b1", "other").unwrap().is_empty());
    assert_eq!(
        count(&s, "SELECT count(*) FROM outbox WHERE entity = 'embedding'"),
        0
    );

    assert!(s.mark_book_local("nope", "p", 1).is_err());
    s.add_book(
        &Book {
            path: String::new(),
            ..book("b2", "h2", "cloud")
        },
        &[],
    )
    .unwrap();
    s.mark_book_local("b2", "books/x.epub", 77).unwrap();
    let b2 = s.book("b2").unwrap();
    assert_eq!((b2.path.as_str(), b2.size), ("books/x.epub", 77));

    let dev = s.device_id().unwrap();
    assert_eq!(s.device_id().unwrap(), dev, "stable");
    assert!(s.outbox(1).unwrap().len() == 1, "limit honoured");
}

#[test]
fn cursor_scans_a_decimal_prefix_like_go() {
    let s = mem();
    s.db.execute("INSERT INTO sync_state VALUES ('last_seq', '12junk')", [])
        .unwrap();
    assert_eq!(s.cursor().unwrap(), 12);
    s.db.execute("UPDATE sync_state SET v = 'junk' WHERE k = 'last_seq'", [])
        .unwrap();
    assert!(s.cursor().is_err());
}

#[test]
fn hlc_is_monotonic_and_formatted_like_go() {
    let mut s = mem();
    s.add_book(&book("b1", "h1", "A"), &[]).unwrap();
    s.add_book(&book("b2", "h2", "B"), &[]).unwrap();
    let ops = s.outbox(10).unwrap();
    assert!(ops[0].hlc < ops[1].hlc);
    let (clock, device) = ops[0].hlc.split_once('@').unwrap();
    assert_eq!(clock.len(), 25, "%016x-%08x");
    assert_eq!(clock.as_bytes()[16], b'-');
    assert_eq!(device.len(), 26, "ULID");
}

#[test]
fn remote_ops_follow_last_writer_wins_and_advance_the_clock() {
    let mut s = mem();
    let b = serde_json::to_string(&book("b1", "h1", "新")).unwrap();
    s.apply_remote(&[remote(1, "o1", "book", "b1", 100, "upsert", &b)], 1)
        .unwrap();
    let older = serde_json::to_string(&book("b1", "h1", "旧")).unwrap();
    s.apply_remote(&[remote(2, "o2", "book", "b1", 50, "upsert", &older)], 2)
        .unwrap();
    assert_eq!(s.book("b1").unwrap().title, "新", "older op must lose");
    s.apply_remote(
        &[remote(
            3,
            "o3",
            "book",
            "b1",
            200,
            "delete",
            r#"{"id":"b1"}"#,
        )],
        3,
    )
    .unwrap();
    assert!(matches!(s.book("b1"), Err(Error::NotFound)));
    // a local write after seeing hlc 200 sorts after it
    s.add_book(&book("b9", "h9", "local"), &[]).unwrap();
    let mine = s.outbox(5).unwrap().pop().unwrap();
    assert!(mine.hlc.as_str() > format!("{:016x}-00000000@{HLC_DEV}", 200u64).as_str());
    // finish_push drops acknowledged ops and applies conflicts
    s.finish_push(
        mine.seq,
        10,
        &[remote(
            11,
            "c1",
            "setting",
            "k",
            300,
            "upsert",
            r#"{"key":"k","value":"v"}"#,
        )],
    )
    .unwrap();
    assert!(s.outbox(5).unwrap().is_empty());
    assert_eq!(s.cursor().unwrap(), 10);
    assert_eq!(s.setting("k").unwrap().as_deref(), Some("v"));
    s.record_skip("x", "book", "b", "boom");
    s.record_skip("x", "book", "b", "boom again");
    assert_eq!(
        count(&s, "SELECT count(*) FROM sync_skips WHERE op_id = 'x'"),
        1
    );
}

#[test]
fn json_matches_what_go_writes() {
    // A payload as Go's encoding/json writes it (RFC 3339 times, omitempty).
    let go_book = r#"{"id":"b1","hash":"h1","format":"epub","path":"","size":3,"title":"T","author":"","addedAt":"2026-12-31T03:10:04.978Z"}"#;
    let b: Book = serde_json::from_str(go_book).unwrap();
    assert_eq!(b.added_at, 1_798_686_604_978);
    assert_eq!(
        serde_json::to_string(&b).unwrap(),
        go_book,
        "round trip is byte-identical (key order, omitempty cover)"
    );

    let loc = Locator {
        kind: "epub".into(),
        spine_index: 2,
        percent: 0.5,
        ..Default::default()
    };
    assert_eq!(
        serde_json::to_string(&loc).unwrap(),
        r#"{"kind":"epub","spineIndex":2,"percent":0.5}"#,
        "zero fields are omitted like omitempty"
    );

    let ann = Annotation {
        id: "a".into(),
        book_id: "b".into(),
        locator: loc,
        color: "y".into(),
        note: "n".into(),
        created_at: 1000,
        updated_at: 2500,
        ..Default::default()
    };
    assert_eq!(
        serde_json::to_string(&ann).unwrap(),
        r#"{"id":"a","bookId":"b","locator":{"kind":"epub","spineIndex":2,"percent":0.5},"color":"y","note":"n","createdAt":"1970-01-01T00:00:01Z","updatedAt":"1970-01-01T00:00:02.5Z"}"#
    );
    let shelf = crate::model::Shelf {
        id: "s".into(),
        name: "n".into(),
        position: 0,
        created_at: 0,
    };
    assert_eq!(
        serde_json::to_string(&shelf).unwrap(),
        r#"{"id":"s","name":"n","createdAt":"1970-01-01T00:00:00Z"}"#
    );
    // The older Rust payloads (addedAt as a bare millisecond number) still load.
    let legacy: Book = serde_json::from_str(r#"{"id":"b","hash":"h","format":"epub","path":"","size":1,"title":"t","author":"","addedAt":5}"#).unwrap();
    assert_eq!(legacy.added_at, 5);
}

#[test]
fn migrations_are_idempotent_and_future_versions_rejected() {
    let db = TempDb::new("migrate");
    drop(Store::open(&db.0).unwrap());
    drop(Store::open(&db.0).unwrap());
    let conn = Connection::open(&db.0).unwrap();
    conn.execute_batch("PRAGMA user_version = 99").unwrap();
    drop(conn);
    assert!(matches!(
        Store::open(&db.0),
        Err(Error::UnsupportedVersion(99))
    ));
}

#[test]
fn shelf_data_gathers_everything_the_shelf_screen_needs() {
    let mut s = mem();
    s.add_book(
        &Book {
            added_at: 1,
            ..book("b1", "h1", "A")
        },
        &[],
    )
    .unwrap();
    s.add_book(
        &Book {
            added_at: 2,
            ..book("b2", "h2", "B")
        },
        &[],
    )
    .unwrap();
    let sf = s.create_shelf("科幻").unwrap();
    s.add_to_shelf(&sf.id, "b1").unwrap();
    s.tag_book("b2", "新").unwrap();
    s.save_progress("b1", &epub_loc(0, 0.5)).unwrap();
    s.add_bookmark("b2", &epub_loc(0, 0.0), "m").unwrap();
    s.set_synced_setting("shelf.sort", "title").unwrap();
    let d = s.shelf_data().unwrap();
    assert_eq!(
        d.books.iter().map(|b| b.id.as_str()).collect::<Vec<_>>(),
        ["b2", "b1"]
    );
    assert_eq!(d.shelf_by_book["b1"], sf.id);
    assert!(!d.shelf_by_book.contains_key("b2"));
    assert_eq!(d.progress["b1"], 0.5);
    assert_eq!(d.tags["b2"], ["新"]);
    assert_eq!(d.mark_counts["b2"], [1, 0]);
    assert_eq!((d.sort.as_str(), d.format.as_str()), ("title", ""));
    let json = serde_json::to_value(&d).unwrap();
    for key in [
        "books",
        "shelves",
        "shelfByBook",
        "progress",
        "progressAt",
        "markCounts",
        "tags",
        "tagNames",
        "sort",
        "format",
    ] {
        assert!(json.get(key).is_some(), "missing {key}");
    }
    assert_eq!(s.book_info("b1").unwrap().book.title, "A");
    assert!(matches!(s.book_info("zz"), Err(Error::NotFound)));
}
