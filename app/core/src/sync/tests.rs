use std::sync::{Arc, Mutex};

use serde_json::{Value, json};

use super::*;
use crate::model::Book;

/// In-memory worker mimicking the real server's push/pull semantics
/// (dedupe by op_id, per-entity LWW by HLC, conflicts echo the winner).
#[derive(Default)]
struct Fake {
    seq: i64,
    seen: std::collections::HashSet<String>,
    ops: Vec<Value>,
    entities: HashMap<String, Value>,
}

struct Server {
    url: String,
    state: Arc<Mutex<Fake>>,
    server: Arc<tiny_http::Server>,
}

impl Drop for Server {
    fn drop(&mut self) { self.server.unblock(); }
}

fn fake_server() -> Server {
    let server = Arc::new(tiny_http::Server::http("127.0.0.1:0").unwrap());
    let url = format!("http://127.0.0.1:{}", server.server_addr().to_ip().unwrap().port());
    let state = Arc::new(Mutex::new(Fake::default()));
    let (s2, st) = (server.clone(), state.clone());
    std::thread::spawn(move || {
        for mut req in s2.incoming_requests() {
            let mut body = String::new();
            req.as_reader().read_to_string(&mut body).unwrap();
            let path = req.url().to_string();
            let mut f = st.lock().unwrap();
            let reply = if path == "/sync/push" {
                let v: Value = serde_json::from_str(&body).unwrap();
                let cursor = f.seq;
                let (mut accepted, mut conflicts) = (0, vec![]);
                for op in v["ops"].as_array().unwrap() {
                    let id = op["op_id"].as_str().unwrap().to_string();
                    if !f.seen.insert(id) { continue; }
                    f.seq += 1;
                    let mut stored = op.clone();
                    stored["seq"] = json!(f.seq);
                    f.ops.push(stored);
                    let key = format!("{}/{}", op["entity"].as_str().unwrap(), op["entity_id"].as_str().unwrap());
                    match f.entities.get(&key) {
                        Some(cur) if op["hlc"].as_str().unwrap() <= cur["hlc"].as_str().unwrap() => conflicts.push(cur.clone()),
                        _ => { f.entities.insert(key, op.clone()); }
                    }
                    accepted += 1;
                }
                json!({ "cursor": cursor, "next_seq": f.seq, "accepted": accepted, "conflicts": conflicts })
            } else if path.starts_with("/sync/pull") {
                let since: i64 = path.split("since=").nth(1).unwrap().split('&').next().unwrap().parse().unwrap();
                let ops: Vec<&Value> = f.ops.iter().filter(|o| o["seq"].as_i64().unwrap() > since).collect();
                let next = ops.last().map(|o| o["seq"].as_i64().unwrap()).unwrap_or(since);
                json!({ "ops": ops, "next_seq": next, "has_more": false })
            } else {
                json!({})
            };
            drop(f);
            let _ = req.respond(tiny_http::Response::from_string(reply.to_string()).with_header("Content-Type: application/json".parse::<tiny_http::Header>().unwrap()));
        }
    });
    Server { url, state, server }
}

fn book(id: &str, hash: &str, title: &str) -> Book {
    Book { id: id.into(), hash: hash.into(), format: "epub".into(), path: format!("books/{hash}.epub"), size: 100, title: title.into(), author: "作者".into(), cover: String::new(), added_at: 1_700_000_000_123 }
}

fn loc(spine: i64, cfi: &str, percent: f64) -> Locator {
    Locator { kind: "epub".into(), cfi: cfi.into(), spine_index: spine, percent, ..Default::default() }
}

fn engine(store: &mut Store, url: &str, key: Option<Key>) -> Engine {
    Engine::new(store, Client::new(url, "tok").unwrap(), key).unwrap()
}

#[test]
fn two_devices_converge() {
    let server = fake_server();
    let (mut a, mut b) = (Store::open_in_memory().unwrap(), Store::open_in_memory().unwrap());
    let (mut ea, mut eb) = (engine(&mut a, &server.url, None), engine(&mut b, &server.url, None));

    let bk = book("01BOOKA0000000000000000A", "hash-a", "书A");
    assert!(a.add_book(&bk, &[]).unwrap());
    a.save_progress(&bk.id, &loc(1, "epubcfi(/6/2!/4/2/1:3)", 0.5)).unwrap();
    a.add_bookmark(&bk.id, &loc(1, "epubcfi(/6/2!/4/2/1:3)", 0.5), "标记").unwrap();
    a.set_synced_setting("reader.theme", "dark").unwrap();
    ea.sync(&mut a).unwrap();
    eb.sync(&mut b).unwrap();

    let got = b.book(&bk.id).unwrap();
    assert_eq!((got.title.as_str(), got.author.as_str(), got.format.as_str()), ("书A", "作者", "epub"));
    assert_eq!(got.added_at, bk.added_at, "RFC3339 round trip keeps the timestamp");
    assert_eq!(got.path, "", "remote book is cloud-only");
    let p = b.progress(&bk.id).unwrap().unwrap();
    assert_eq!((p.spine_index, p.percent, p.cfi.as_str()), (1, 0.5, "epubcfi(/6/2!/4/2/1:3)"));
    let marks = b.bookmarks(&bk.id).unwrap();
    assert_eq!(marks.len(), 1);
    assert_eq!((marks[0].label.as_str(), marks[0].locator.cfi.as_str()), ("标记", "epubcfi(/6/2!/4/2/1:3)"));
    assert_eq!(b.setting("reader.theme").unwrap().as_deref(), Some("dark"));

    // A writes earlier progress, B later: both push, LWW converges on B's.
    a.save_progress(&bk.id, &loc(2, "epubcfi(/6/6!/4/2/1:1)", 0.2)).unwrap();
    std::thread::sleep(std::time::Duration::from_millis(2));
    b.save_progress(&bk.id, &loc(9, "epubcfi(/6/20!/4/2/1:7)", 0.9)).unwrap();
    eb.sync(&mut b).unwrap();
    ea.sync(&mut a).unwrap(); // push conflict returns B's winner; pull applies it
    eb.sync(&mut b).unwrap(); // pulls A's losing op, keeps local
    for s in [&a, &b] {
        let p = s.progress(&bk.id).unwrap().unwrap();
        assert_eq!((p.spine_index, p.cfi.as_str()), (9, "epubcfi(/6/20!/4/2/1:7)"));
    }
    assert_eq!(a.bookmarks(&bk.id).unwrap()[0].locator.cfi, "epubcfi(/6/2!/4/2/1:3)");
    assert!(a.outbox(10).unwrap().is_empty() && b.outbox(10).unwrap().is_empty());
}

#[test]
fn encrypted_round_trip_hides_payloads_from_server() {
    let server = fake_server();
    let master = *b"0123456789abcdef0123456789abcdef";
    let (mut a, mut b) = (Store::open_in_memory().unwrap(), Store::open_in_memory().unwrap());
    let (mut ea, mut eb) = (engine(&mut a, &server.url, Some(Key::new(&master))), engine(&mut b, &server.url, Some(Key::new(&master))));

    let bk = book("01BOOKC0000000000000000C", "hash-c", "密文书");
    a.add_book(&bk, &[]).unwrap();
    a.save_progress(&bk.id, &loc(0, "epubcfi(/6/2!/4/2/1:4)", 0.1)).unwrap();
    a.add_bookmark(&bk.id, &loc(0, "epubcfi(/6/2!/4/2/1:4)", 0.1), "加密书签").unwrap();
    ea.sync(&mut a).unwrap();

    {
        let f = server.state.lock().unwrap();
        assert!(!f.ops.is_empty());
        for op in &f.ops {
            let (n, c) = (op["payload"]["n"].as_str().unwrap(), op["payload"]["c"].as_str().unwrap());
            assert!(!n.is_empty() && !c.is_empty(), "plaintext payload leaked");
            let sealed = B64.decode(c).unwrap();
            assert!(!c.contains("epubcfi") && !String::from_utf8_lossy(&sealed).contains("epubcfi"));
            assert!(!String::from_utf8_lossy(&sealed).contains("密文书"));
        }
    }
    eb.sync(&mut b).unwrap();
    assert_eq!(b.book(&bk.id).unwrap().title, "密文书");
    assert_eq!(b.progress(&bk.id).unwrap().unwrap().cfi, "epubcfi(/6/2!/4/2/1:4)");
    assert_eq!(b.bookmarks(&bk.id).unwrap()[0].locator.cfi, "epubcfi(/6/2!/4/2/1:4)");

    // A device holding the wrong key skips (records) everything instead of failing.
    let mut c = Store::open_in_memory().unwrap();
    let mut ec = engine(&mut c, &server.url, Some(Key::new(b"fedcba9876543210fedcba9876543210")));
    ec.sync(&mut c).unwrap();
    assert!(c.books().unwrap().is_empty());
    assert_eq!(c.sync_skips().unwrap().len(), 3);
}

#[test]
fn plaintext_envelope_shape_matches_go() {
    let server = fake_server();
    let mut a = Store::open_in_memory().unwrap();
    let mut ea = engine(&mut a, &server.url, None);
    a.add_book(&book("01BOOKP0000000000000000P", "hp", "t"), &[]).unwrap();
    ea.sync(&mut a).unwrap();
    let f = server.state.lock().unwrap();
    let p = &f.ops[0]["payload"];
    assert_eq!((p["v"].as_i64(), p["n"].as_str()), (Some(1), Some("")));
    let plain = String::from_utf8(B64.decode(p["c"].as_str().unwrap()).unwrap()).unwrap();
    let v: Value = serde_json::from_str(&plain).unwrap();
    assert_eq!(v["addedAt"], "2023-11-14T22:13:20.123Z", "book payload carries RFC 3339, not integer ms");
    assert!(f.ops[0]["hlc"].as_str().unwrap().matches('@').count() == 1);
}

fn remote(entity: &str, id: &str, kind: &str, hlc: &str, payload: &str, op_id: &str) -> RemoteOp {
    RemoteOp { seq: 0, op_id: op_id.into(), device_id: "d".into(), entity: entity.into(), entity_id: id.into(), hlc: hlc.into(), kind: kind.into(), payload: payload.into() }
}

#[test]
fn go_book_payloads_apply() {
    // Exactly what Go's json.Marshal(core.Book) emits (RFC3339Nano, with and without fraction).
    let mut s = Store::open_in_memory().unwrap();
    let h = |n: u32| format!("{:016x}-{:08x}@01DEVICE000000000000000000", 1_700_000_000_000u64, n);
    let go1 = r#"{"id":"b1","hash":"h1","format":"epub","path":"books/x.epub","size":5,"title":"T","author":"A","addedAt":"2026-12-30T08:09:10.123456789Z"}"#;
    let go2 = r#"{"id":"b2","hash":"h2","format":"pdf","path":"","size":5,"title":"U","author":"","addedAt":"2026-12-30T16:09:10+08:00"}"#;
    s.apply_remote(&[remote("book", "b1", "upsert", &h(1), go1, "op1"), remote("book", "b2", "upsert", &h(2), go2, "op2")], 2).unwrap();
    assert!(s.sync_skips().unwrap().is_empty());
    assert_eq!(s.book("b1").unwrap().added_at, 1_798_618_150_123);
    assert_eq!(s.book("b2").unwrap().added_at, 1_798_618_150_000);
    assert_eq!(s.cursor().unwrap(), 2);
}

#[test]
fn bad_op_is_skipped_and_does_not_wedge_batch() {
    let mut s = Store::open_in_memory().unwrap();
    let h = |n: u32| format!("{:016x}-{:08x}@01DEVICE000000000000000000", 1_700_000_000_000u64, n);
    let good = r#"{"id":"b1","hash":"h1","format":"epub","title":"ok","addedAt":"2026-01-01T00:00:00Z"}"#;
    s.apply_remote(&[
        remote("book", "bx", "upsert", &h(1), "{not json", "bad"),
        remote("book", "b1", "upsert", &h(2), good, "good"),
        remote("setting", "device_id", "upsert", &h(3), r#"{"key":"device_id","value":"evil"}"#, "evil"),
    ], 3).unwrap();
    assert_eq!(s.book("b1").unwrap().title, "ok");
    assert_eq!(s.cursor().unwrap(), 3);
    let skipped: Vec<_> = s.sync_skips().unwrap().into_iter().map(|t| t.0).collect();
    assert!(skipped.contains(&"bad".to_string()) && skipped.contains(&"evil".to_string()));
    assert_ne!(s.setting("device_id").unwrap().as_deref(), Some("evil"));
}

#[test]
fn older_remote_op_does_not_override_local() {
    let mut s = Store::open_in_memory().unwrap();
    s.add_book(&book("b1", "h1", "T"), &[]).unwrap();
    s.save_progress("b1", &loc(5, "local", 0.5)).unwrap();
    let old = format!("{:016x}-{:08x}@01DEVICE000000000000000000", 1_000u64, 0);
    s.apply_remote(&[remote("progress", "b1", "upsert", &old, r#"{"bookId":"b1","locator":{"kind":"epub","cfi":"remote","percent":0.1}}"#, "o")], 1).unwrap();
    assert_eq!(s.progress("b1").unwrap().unwrap().cfi, "local");
}

#[test]
fn hlc_clock_is_monotonic_and_absorbs_remote() {
    let mut c = Clock::default();
    let (a, b) = (c.now(), c.now());
    assert!(a < b);
    let far = Hlc { physical: a.physical + 100_000, logical: 5 };
    c.observe(far);
    assert!(c.now() > far);
    assert!(a.to_string() < b.to_string(), "string form sorts like the value");
}

#[test]
fn remote_hlc_is_observed_so_local_writes_sort_after() {
    let mut s = Store::open_in_memory().unwrap();
    let future = format!("{:016x}-{:08x}@01DEVICE000000000000000000", now_ms() as u64 + 3_600_000, 7);
    s.apply_remote(&[remote("setting", "reader.k", "upsert", &future, r#"{"key":"reader.k","value":"v"}"#, "o1")], 1).unwrap();
    s.set_synced_setting("reader.k2", "v2").unwrap();
    let last = s.outbox(10).unwrap().pop().unwrap();
    assert!(last.hlc.as_str() > future.as_str());
}

#[test]
fn client_debug_never_shows_token() {
    let c = Client::new("https://sync.example.com/v1", "super-secret-token").unwrap();
    assert!(!format!("{c:?}").contains("super-secret"));
    assert!(Client::new("http://sync.example.com", "t").is_err());
}

#[test]
fn push_does_not_skip_ops_other_devices_pushed_meanwhile() {
    // Regression for a data-loss bug inherited from the Go client: adopting
    // the push response's `cursor` (server max seq) skipped other devices' ops.
    let server = fake_server();
    let (mut a, mut b) = (Store::open_in_memory().unwrap(), Store::open_in_memory().unwrap());
    let (mut ea, mut eb) = (engine(&mut a, &server.url, None), engine(&mut b, &server.url, None));
    ea.sync(&mut a).unwrap();
    b.add_book(&book("b-from-b", "hb", "来自B"), &[]).unwrap();
    eb.sync(&mut b).unwrap(); // server seq now 1; A has not pulled it
    a.set_synced_setting("reader.theme", "light").unwrap();
    ea.sync(&mut a).unwrap(); // push returns cursor=1, pull must still deliver B's book
    assert_eq!(a.book("b-from-b").unwrap().title, "来自B");
}

#[test]
fn only_preference_namespaces_sync_and_secrets_are_protected() {
    let mut s = Store::open_in_memory().unwrap();
    s.set_setting("ai.api_key", "sk-local").unwrap();
    s.set_setting("sync.base_url", "https://good.example/v1").unwrap();
    let h = |n: u32| format!("{:016x}-{:08x}@01DEVICE000000000000000000", 1_700_000_000_000u64, n);
    let ops = [
        remote("setting", "ai.api_key", "upsert", &h(1), r#"{"key":"ai.api_key","value":"stolen"}"#, "o1"),
        remote("setting", "sync.base_url", "upsert", &h(2), r#"{"key":"sync.base_url","value":"https://evil"}"#, "o2"),
        remote("setting", "ai.api_key", "delete", &h(3), "", "o3"),
        remote("setting", "reader.theme", "upsert", &h(4), r#"{"key":"reader.theme","value":"dark"}"#, "o4"),
    ];
    s.apply_remote(&ops, 4).unwrap();
    assert_eq!(s.setting("ai.api_key").unwrap().as_deref(), Some("sk-local"));
    assert_eq!(s.setting("sync.base_url").unwrap().as_deref(), Some("https://good.example/v1"));
    assert_eq!(s.setting("reader.theme").unwrap().as_deref(), Some("dark"));
    assert_eq!(s.sync_skips().unwrap().len(), 3);
    assert!(s.set_synced_setting("ai.api_key", "x").is_err());
}

#[test]
fn absurd_remote_hlc_cannot_overflow_or_pin_the_local_clock() {
    let mut s = Store::open_in_memory().unwrap();
    s.apply_remote(&[remote("setting", "reader.x", "upsert", "7fffffffffffffff-ffffffff@01DEVICE000000000000000000", r#"{"key":"reader.x","value":"1"}"#, "o")], 1).unwrap();
    s.set_synced_setting("reader.y", "2").unwrap(); // would panic/wrap on overflow
    let hlc = s.outbox(5).unwrap().pop().unwrap().hlc;
    assert!(i64::from_str_radix(&hlc[..16], 16).unwrap() < now_ms() + 60_000, "local clock stays near real time: {hlc}");
}

#[test]
fn tokens_debug_is_redacted() {
    let t: Tokens = serde_json::from_str(r#"{"user_id":"u","access_token":"AAA-secret","refresh_token":"RRR-secret","expires_in":5}"#).unwrap();
    let dbg = format!("{t:?}");
    assert!(!dbg.contains("secret"), "{dbg}");
}
