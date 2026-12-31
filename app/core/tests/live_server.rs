//! Real push/pull against a running worker (`bun run dev` in `server/`, i.e.
//! `wrangler dev` with DEV_CODES=1). Skipped unless EMBERQUIRE_LIVE_URL is
//! set, e.g. `EMBERQUIRE_LIVE_URL=http://127.0.0.1:8791/v1 cargo test --test
//! live_server -- --nocapture`.

use emberquire_core::crypto::{self, Key};
use emberquire_core::model::{Book, Locator};
use emberquire_core::sync::{Client, Engine};
use emberquire_core::{Store, export};

#[test]
fn two_devices_push_pull_against_real_worker_with_e2ee() {
    let Ok(base) = std::env::var("EMBERQUIRE_LIVE_URL") else {
        eprintln!("EMBERQUIRE_LIVE_URL not set; skipping");
        return;
    };
    let email = format!("rust-{}@example.com", ulid::Ulid::new().to_string().to_lowercase());
    let (mut a, mut b) = (Store::open_in_memory().unwrap(), Store::open_in_memory().unwrap());
    let (dev_a, dev_b) = (a.device_id().unwrap(), b.device_id().unwrap());

    // Sign both devices in with the dev login code.
    let mut ca = Client::new(&base, "").unwrap();
    let mut cb = Client::new(&base, "").unwrap();
    for (c, dev, name) in [(&mut ca, &dev_a, "A"), (&mut cb, &dev_b, "B")] {
        let code = c.auth_code(&email).unwrap()["dev_code"].as_str().unwrap().to_string();
        let t = c.auth_verify(&email, &code, dev, name, "linux").unwrap();
        println!("device {name} signed in (user {}, token expires in {}s)", t.user_id, t.expires_in);
    }

    // Device A creates the E2EE key; device B unlocks it from the server record.
    let (master, info) = crypto::setup_e2ee("correct horse battery staple").unwrap();
    ca.put_key(&info).unwrap();
    let got = cb.get_key().unwrap();
    assert_eq!(got.e2ee, 1);
    let master_b = crypto::unlock_e2ee("correct horse battery staple", &got).unwrap();
    assert_eq!(master, master_b);
    assert!(crypto::unlock_e2ee("wrong passphrase", &got).is_err());
    println!("E2EE: key stored at /account/key, device B unwrapped the same master key");

    let book = Book { id: ulid::Ulid::new().to_string(), hash: format!("hash-{}", ulid::Ulid::new()), format: "epub".into(), path: "books/x.epub".into(), size: 1234, title: "真实服务器".into(), author: "作者".into(), cover: String::new(), added_at: 1_700_000_000_123 };
    a.add_book(&book, &[("1".into(), "第二章".into(), "text".into())]).unwrap();
    let loc = Locator { kind: "epub".into(), cfi: "epubcfi(/6/4!/4/2/1:5)".into(), spine_index: 1, percent: 0.42, ..Default::default() };
    a.save_progress(&book.id, &loc).unwrap();
    a.add_bookmark(&book.id, &loc, "书签").unwrap();
    a.add_annotation(&book.id, &loc, "yellow", "", "笔记内容", "").unwrap();
    a.set_synced_setting("reader.theme", "dark").unwrap();

    let mut ea = Engine::new(&mut a, ca, Some(Key::new(&master))).unwrap();
    let mut eb = Engine::new(&mut b, cb, Some(Key::new(&master_b))).unwrap();
    let (pushed, _) = ea.sync(&mut a).unwrap();
    println!("A pushed {pushed} ops; outbox now {}", a.outbox(10).unwrap().len());
    let (_, pulled) = eb.sync(&mut b).unwrap();
    println!("B pulled {pulled} ops; cursor = {}", b.cursor().unwrap());

    let got = b.book(&book.id).unwrap();
    println!("B sees book: {:?} by {} (addedAt {} ms)", got.title, got.author, got.added_at);
    assert_eq!((got.title.as_str(), got.added_at), ("真实服务器", 1_700_000_000_123));
    let p = b.progress(&book.id).unwrap().unwrap();
    assert_eq!((p.cfi.as_str(), p.percent), ("epubcfi(/6/4!/4/2/1:5)", 0.42));
    assert_eq!(b.bookmarks(&book.id).unwrap()[0].label, "书签");
    assert_eq!(b.setting("reader.theme").unwrap().as_deref(), Some("dark"));
    let md = export::notes(&b, &got).unwrap();
    assert!(md.contains("笔记内容") && md.contains("epubcfi%28"));
    assert!(b.sync_skips().unwrap().is_empty(), "nothing skipped: {:?}", b.sync_skips().unwrap());

    // LWW across devices: B updates progress later; A converges after a round.
    std::thread::sleep(std::time::Duration::from_millis(5));
    b.save_progress(&book.id, &Locator { percent: 0.9, spine_index: 7, kind: "epub".into(), ..Default::default() }).unwrap();
    eb.sync(&mut b).unwrap();
    ea.sync(&mut a).unwrap();
    let pa = a.progress(&book.id).unwrap().unwrap();
    println!("A after B's later write: spine {} percent {}", pa.spine_index, pa.percent);
    assert_eq!((pa.spine_index, pa.percent), (7, 0.9));
}
