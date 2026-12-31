use std::collections::HashMap;
use std::io::{BufRead, BufReader, Write};
use std::net::TcpListener;
use std::path::{Path, PathBuf};

use super::fixtures;
use super::*;
use crate::formats::epub;
use crate::testutil::{COVER_PNG, epub as epub_fixture, zip_bytes};

/// Wraps a real `Store` and records the chunks handed to `add_book`
/// (the store has no search/section-paths API to query yet).
struct RecStore {
    inner: Store,
    chunks: HashMap<String, Vec<Chunk>>,
}

impl RecStore {
    fn new() -> Self {
        RecStore { inner: Store::open_in_memory().unwrap(), chunks: HashMap::new() }
    }
}

impl BookStore for RecStore {
    fn book(&self, id: &str) -> store::Result<Book> {
        self.inner.book(id)
    }
    fn add_book(&mut self, book: &Book, chunks: &[Chunk]) -> store::Result<bool> {
        let added = self.inner.add_book(book, chunks)?;
        if added {
            self.chunks.insert(book.id.clone(), chunks.to_vec());
        }
        Ok(added)
    }
    fn mark_book_local(&mut self, id: &str, path: &str, size: i64) -> store::Result<()> {
        self.inner.mark_book_local(id, path, size)
    }
}

/// Pure in-memory store, used where `Store` lacks `mark_book_local`.
#[derive(Default)]
struct MockStore {
    books: HashMap<String, Book>,
}

impl BookStore for MockStore {
    fn book(&self, id: &str) -> store::Result<Book> {
        self.books.get(id).cloned().ok_or(store::Error::NotFound)
    }
    fn add_book(&mut self, book: &Book, _: &[Chunk]) -> store::Result<bool> {
        if self.books.values().any(|b| b.hash == book.hash) {
            return Ok(false);
        }
        self.books.insert(book.id.clone(), book.clone());
        Ok(true)
    }
    fn mark_book_local(&mut self, id: &str, path: &str, size: i64) -> store::Result<()> {
        let b = self.books.get_mut(id).ok_or(store::Error::NotFound)?;
        b.path = path.into();
        b.size = size;
        Ok(())
    }
}

fn new_lib() -> (tempfile::TempDir, Library<RecStore>) {
    let root = tempfile::tempdir().unwrap();
    let lib = Library::new(root.path(), RecStore::new());
    (root, lib)
}

fn write_src(name: &str, data: &[u8]) -> (tempfile::TempDir, PathBuf) {
    let dir = tempfile::tempdir().unwrap();
    let path = dir.path().join(name);
    std::fs::write(&path, data).unwrap();
    (dir, path)
}

fn books(lib: &Library<RecStore>) -> Vec<Book> {
    lib.store.inner.books().unwrap()
}

fn chunk_hit<'a>(lib: &'a Library<RecStore>, id: &str, needle: &str) -> Vec<&'a Chunk> {
    lib.store.chunks[id].iter().filter(|c| c.2.contains(needle)).collect()
}

/// One-shot-per-connection HTTP/1.1 server on an ephemeral port.
fn serve(handler: impl Fn(&str) -> (u16, Vec<u8>) + Send + 'static) -> String {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let addr = listener.local_addr().unwrap();
    std::thread::spawn(move || {
        for stream in listener.incoming() {
            let Ok(mut stream) = stream else { continue };
            let mut reader = BufReader::new(stream.try_clone().unwrap());
            let mut line = String::new();
            if reader.read_line(&mut line).is_err() {
                continue;
            }
            let path = line.split_whitespace().nth(1).unwrap_or("/").to_string();
            loop {
                let mut h = String::new();
                if reader.read_line(&mut h).unwrap_or(0) == 0 || h == "\r\n" {
                    break;
                }
            }
            let (status, body) = handler(&path);
            let head = format!("HTTP/1.1 {status} X\r\nContent-Length: {}\r\nConnection: close\r\n\r\n", body.len());
            let _ = stream.write_all(head.as_bytes());
            let _ = stream.write_all(&body);
        }
    });
    format!("http://{addr}")
}

/// Test importer standing in for the later format ports.
struct StubText;
impl FormatImporter for StubText {
    fn import(&self, _ext: &str, _f: &mut File, _s: u64, title: &str, _c: &Cancel) -> Result<Imported> {
        Ok(Imported {
            title: title.into(),
            chunks: vec![("0".into(), "第一章".into(), "远程正文。".into())],
            ..Default::default()
        })
    }
}

// ---- Go library_test.go ----

#[test]
#[ignore = "needs T-0201 formats"]
fn import_and_deduplicate() {
    let (root, mut lib) = new_lib();
    let content = fixtures::pdf();
    let (_src, path) = write_src("测试.PDF", &content);
    for i in 0..2 {
        let added = lib.import(&Cancel::none(), &path).unwrap();
        assert_eq!(added, i == 0, "import {i}");
    }
    let all = books(&lib);
    assert_eq!(all.len(), 1);
    let book = &all[0];
    assert!(book.title == "Offline Reading" && book.author == "Test Author" && book.format == "pdf" && book.hash.len() == 64, "{book:?}");
    let cover = lib.cover(&book.id).unwrap();
    assert!(cover.starts_with(&[0x89, b'P', b'N', b'G']));
    assert_eq!(std::fs::read(root.path().join(&book.path)).unwrap(), content);
    assert!(path.exists());
    let hits = chunk_hit(&lib, &book.id, "Second");
    assert!(hits.len() == 1 && hits[0].0 == "1");
}

#[test]
fn epub_metadata_and_invalid_import() {
    let (root, mut lib) = new_lib();
    let (_src, source) = write_src("filename.epub", &epub_fixture());
    assert!(lib.import(&Cancel::none(), &source).unwrap());
    let all = books(&lib);
    assert!(all.len() == 1 && all[0].title == "离线阅读" && all[0].author == "测试作者", "{all:?}");
    assert!(!all[0].cover.is_empty() && all[0].cover.ends_with(".png"), "{:?}", all[0]);
    assert_eq!(lib.cover(&all[0].id).unwrap(), COVER_PNG);
    assert!(lib.cover("missing-book").is_err(), "served a cover for an unknown book");
    let id = all[0].id.clone();
    let chunks = &lib.store.chunks[&id];
    let paths: HashMap<_, _> = chunks.iter().map(|c| (c.0.as_str(), c.1.as_str())).collect();
    assert_eq!((paths["0"], paths["1"]), ("第一章", "第二章"));
    let hits = chunk_hit(&lib, &id, "恢复");
    assert_eq!(hits.len(), 1);
    assert_eq!(hits[0].0, "1");
    assert!(chunk_hit(&lib, &id, "不存在的词语xyz").is_empty());
    assert!(chunk_hit(&lib, &id, "\" OR 1=1 --").is_empty());
    std::fs::write(&source, b"not an EPUB").unwrap();
    assert!(lib.import(&Cancel::none(), &source).is_err(), "accepted invalid EPUB");
    let leaked: Vec<_> = std::fs::read_dir(root.path().join("books"))
        .unwrap()
        .filter_map(|e| e.ok())
        .filter(|e| e.file_name().to_string_lossy().starts_with(".import-"))
        .collect();
    assert!(leaked.is_empty(), "temporary files leaked: {leaked:?}");
}

fn refined_files() -> Vec<(&'static str, Vec<u8>)> {
    let opf = concat!(
        r#"<package xmlns:dc="http://purl.org/dc/elements/1.1/" unique-identifier="bookid"><metadata>"#,
        r##"<dc:title id="sub">副标题</dc:title><dc:title id="main">主标题</dc:title>"##,
        r##"<meta refines="#sub" property="title-type">subtitle</meta>"##,
        r##"<meta refines="#main" property="title-type">main</meta>"##,
        r##"<dc:creator id="c2">第二作者</dc:creator><meta refines="#c2" property="display-seq">2</meta>"##,
        r##"<dc:creator id="c1">第一作者</dc:creator><meta refines="#c1" property="display-seq">1</meta>"##,
        r#"<dc:language>zh</dc:language><dc:identifier id="bookid">urn:uuid:123e4567-e89b-12d3-a456-426614174000</dc:identifier>"#,
        r#"</metadata><manifest><item id="one" href="one.xhtml" media-type="application/xhtml+xml"/>"#,
        r#"<item id="two" href="two.xhtml" media-type="application/xhtml+xml"/></manifest>"#,
        r#"<spine><itemref idref="one"/><itemref idref="two"/></spine></package>"#
    );
    vec![
        ("mimetype", b"application/epub+zip".to_vec()),
        ("META-INF/container.xml", br#"<container><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>"#.to_vec()),
        ("OPS/content.opf", opf.as_bytes().to_vec()),
        ("OPS/one.xhtml", "<html><body><p>正文一</p></body></html>".as_bytes().to_vec()),
        ("OPS/two.xhtml", "<html><body><p>正文二</p></body></html>".as_bytes().to_vec()),
    ]
}

fn refined_epub(extra: &[(&'static str, Vec<u8>)]) -> Vec<u8> {
    let mut files = refined_files();
    files.extend(extra.iter().cloned());
    let borrowed: Vec<(&str, &[u8])> = files.iter().map(|(n, d)| (*n, d.as_slice())).collect();
    zip_bytes(&borrowed)
}

#[test]
fn import_epub_refined_metadata() {
    let (_root, mut lib) = new_lib();
    let (_src, path) = write_src("refined.epub", &refined_epub(&[]));
    assert!(lib.import(&Cancel::none(), &path).unwrap());
    let all = books(&lib);
    assert_eq!(all.len(), 1);
    assert!(all[0].title == "主标题" && all[0].author == "第一作者, 第二作者", "{:?}", all[0]);
}

#[test]
fn import_epub_drm_rejected() {
    let (_root, mut lib) = new_lib();
    let (_src, path) = write_src("refined.epub", &refined_epub(&[("META-INF/rights.xml", b"<rights/>".to_vec())]));
    let err = lib.import(&Cancel::none(), &path).unwrap_err();
    assert!(matches!(err, Error::Epub(epub::Error::Drm(_))), "expected DRM, got {err:?}");
}

#[test]
#[ignore = "needs T-0201 formats"]
fn import_text() {
    let (_root, mut lib) = new_lib();
    let (_src, path) = write_src("小说.txt", &fixtures::txt());
    assert!(lib.import(&Cancel::none(), &path).unwrap());
    let all = books(&lib);
    assert!(all.len() == 1 && all[0].format == "txt");
    let hits = chunk_hit(&lib, &all[0].id, "深入");
    assert!(hits.len() == 1 && hits[0].0 == "2");
    std::fs::write(&path, [0xff, 0xfe]).unwrap();
    assert!(lib.import(&Cancel::none(), &path).is_err(), "accepted invalid text");
}

#[test]
#[ignore = "needs T-0201 formats"]
fn import_mobi() {
    let (_root, mut lib) = new_lib();
    let (_src, path) = write_src("小说.mobi", &fixtures::mobi());
    assert!(lib.import(&Cancel::none(), &path).unwrap());
    let all = books(&lib);
    assert_eq!(all.len(), 1);
    let b = &all[0];
    assert!(b.format == "mobi" && b.title == "MOBI 样书" && b.author == "作者甲" && !b.cover.is_empty(), "{b:?}");
    assert!(!lib.cover(&b.id).unwrap().is_empty());
    let hits = chunk_hit(&lib, &b.id, "第二章的文字");
    assert!(hits.len() == 1 && hits[0].0 == "1");
}

#[test]
fn open_book_confined_to_library() {
    let (root, mut lib) = new_lib();
    let outside_dir = tempfile::tempdir().unwrap();
    let outside = outside_dir.path().join("secret.pdf");
    std::fs::write(&outside, fixtures::pdf()).unwrap();
    #[cfg(unix)]
    std::os::unix::fs::symlink(&outside, root.path().join("link.pdf")).unwrap();
    let outside = outside.to_string_lossy().to_string();
    for path in [outside.as_str(), "../secret.pdf", "link.pdf"] {
        let book = Book { id: path.into(), hash: path.into(), format: "pdf".into(), path: path.into(), size: 1, title: "t".into(), author: String::new(), cover: String::new(), added_at: 0 };
        lib.store.add_book(&book, &[]).unwrap();
        assert!(lib.open_book(&book.id).is_err(), "escaped library: {path}");
    }
}

#[test]
fn import_rejects_unsupported_and_empty() {
    let root = tempfile::tempdir().unwrap();
    let mut lib = Library::new(root.path(), Store::open_in_memory().unwrap());
    for name in ["empty.pdf", "book.exe"] {
        let path = root.path().join(name);
        std::fs::write(&path, b"").unwrap();
        assert!(lib.import(&Cancel::none(), &path).is_err(), "accepted {name}");
    }
}

#[test]
#[ignore = "needs T-0201 formats"]
fn import_cbz() {
    let (_root, mut lib) = new_lib();
    let data = zip_bytes(&[("01.png", b"\x89PNG\r\n\x1a\nfake"), ("02.png", b"\x89PNG\r\n\x1a\nfake2")]);
    let (_src, path) = write_src("漫画.cbz", &data);
    assert!(lib.import(&Cancel::none(), &path).unwrap());
    let all = books(&lib);
    assert!(all.len() == 1 && all[0].format == "cbz" && !all[0].cover.is_empty(), "{all:?}");
    lib.open_book(&all[0].id).unwrap();
}

#[test]
#[ignore = "needs T-0201 formats"]
fn import_cbr() {
    let (_root, mut lib) = new_lib();
    let (_src, path) = write_src("漫画.cbr", &fixtures::cbr());
    assert!(lib.import(&Cancel::none(), &path).unwrap());
    let all = books(&lib);
    assert!(all.len() == 1 && all[0].format == "cbr" && !all[0].cover.is_empty(), "{all:?}");
}

#[test]
#[ignore = "needs T-0201 formats"]
fn import_url() {
    let (_root, mut lib) = new_lib();
    let base = serve(|_| (200, "开场白。\n\n第一章 启程\n远程正文。".as_bytes().to_vec()));
    assert!(lib.import_url(&Cancel::none(), &format!("{base}/remote/书.txt")).unwrap());
    let all = books(&lib);
    assert!(all.len() == 1 && all[0].format == "txt" && all[0].title == "书", "{all:?}");
    assert!(lib.import_url(&Cancel::none(), &format!("{base}/no-extension")).is_err(), "accepted URL without format hint");
}

#[test]
fn import_url_with_stub_importer() {
    let (_root, lib) = new_lib();
    let mut lib = lib.with_importer(StubText);
    let base = serve(|_| (200, "远程正文。".as_bytes().to_vec()));
    assert!(lib.import_url(&Cancel::none(), &format!("{base}/remote/书.txt")).unwrap());
    let all = books(&lib);
    assert!(all.len() == 1 && all[0].format == "txt" && all[0].title == "书", "{all:?}");
    assert!(lib.import_url(&Cancel::none(), &format!("{base}/no-extension")).is_err(), "accepted URL without format hint");
    assert!(lib.import_url(&Cancel::none(), "ftp://example.com/a.txt").is_err());
    assert!(lib.import_url(&Cancel::none(), "http:///a.txt").is_err());
}

#[test]
#[ignore = "needs T-0201 formats"]
fn import_fb2() {
    let (_root, mut lib) = new_lib();
    let data = r#"<?xml version="1.0"?><FictionBook><description><title-info><book-title>FB2 书</book-title></title-info></description><body><section><title><p>节一</p></title><p>正文段落。</p></section></body></FictionBook>"#;
    let (_src, path) = write_src("book.fb2", data.as_bytes());
    assert!(lib.import(&Cancel::none(), &path).unwrap());
    let all = books(&lib);
    assert!(all.len() == 1 && all[0].format == "fb2" && all[0].title == "FB2 书", "{all:?}");
}

// ---- Go download_test.go ----

fn cloud_book(hash: &str, format: &str) -> Book {
    Book { id: "01REMOTEBOOK000000000000".into(), hash: hash.into(), format: format.into(), path: String::new(), size: 0, title: "云端书".into(), author: "远端".into(), cover: String::new(), added_at: 1 }
}

#[test]
fn download_cloud_book() {
    let content = fixtures::txt();
    let hash = hex::encode(Sha256::digest(&content));
    let want = format!("/books/{hash}");
    let body = content.clone();
    let base = serve(move |p| if p == want { (200, body.clone()) } else { (404, b"not found".to_vec()) });
    let root = tempfile::tempdir().unwrap();
    let mut lib = Library::new(root.path(), MockStore::default());
    let book = cloud_book(&hash, "txt");
    lib.store.add_book(&book, &[]).unwrap();
    assert!(lib.store.book(&book.id).unwrap().path.is_empty());
    let client = SyncClient { base_url: base, token: "t".into() };
    lib.download(Some(&client), &book.id).unwrap();
    let after = lib.store.book(&book.id).unwrap();
    assert!(!after.path.is_empty());
    assert_eq!(after.size as usize, content.len());
    let (_, mut f) = lib.open_book(&book.id).unwrap();
    let mut got = Vec::new();
    std::io::Read::read_to_end(&mut f, &mut got).unwrap();
    assert_eq!(got, content);
    // Already local: a second call is a no-op even without a client.
    lib.download(None, &book.id).unwrap();
}

#[test]
fn download_rejects_hash_mismatch() {
    let base = serve(|_| (200, b"not the promised bytes".to_vec()));
    let root = tempfile::tempdir().unwrap();
    let mut lib = Library::new(root.path(), MockStore::default());
    let book = cloud_book(&"ab".repeat(32), "txt");
    lib.store.add_book(&book, &[]).unwrap();
    let client = SyncClient { base_url: base, token: "t".into() };
    assert!(lib.download(Some(&client), &book.id).is_err(), "accepted corrupt download");
    assert!(lib.store.book(&book.id).unwrap().path.is_empty());
    let leaked = std::fs::read_dir(root.path().join("books")).unwrap().count();
    assert_eq!(leaked, 0, "temp file leaked");
}

// ---- extras: behaviours the Go tests do not cover directly ----

#[test]
fn download_precondition_errors() {
    let root = tempfile::tempdir().unwrap();
    let mut lib = Library::new(root.path(), MockStore::default());
    lib.store.add_book(&cloud_book("short", "txt"), &[]).unwrap();
    assert!(lib.download(None, "01REMOTEBOOK000000000000").is_err(), "sync not configured");
    let client = SyncClient { base_url: "http://127.0.0.1:1".into(), token: String::new() };
    assert!(lib.download(Some(&client), "01REMOTEBOOK000000000000").is_err(), "unverifiable hash");

    // A synced catalog row can carry any 64-byte string as hash; a multi-byte
    // character must be rejected as an error, not panic on `&hash[..2]`.
    let mut bad = String::from("a€");
    bad.push_str(&"x".repeat(60));
    assert_eq!(bad.len(), 64);
    let bad_id = "01REMOTEBOOK0000000000BB";
    let mut store = MockStore::default();
    let mut b = cloud_book(&bad, "epub");
    b.id = bad_id.into();
    store.add_book(&b, &[]).unwrap();
    let root2 = tempfile::tempdir().unwrap();
    let mut lib2 = Library::new(root2.path(), store);
    assert!(lib2.download(Some(&client), bad_id).is_err(), "non-hex hash rejected");
}

#[test]
fn import_can_be_cancelled() {
    let (root, mut lib) = new_lib();
    let (_src, path) = write_src("a.epub", &epub_fixture());
    let cancel = Cancel::new();
    cancel.cancel();
    assert!(matches!(lib.import(&cancel, &path), Err(Error::Cancelled)));
    assert_eq!(std::fs::read_dir(root.path().join("books")).unwrap().count(), 0);
}

#[test]
fn unsupported_formats_report_a_clear_error() {
    let (_root, mut lib) = new_lib();
    let (_src, path) = write_src("a.txt", b"hello");
    let err = lib.import(&Cancel::none(), &path).unwrap_err();
    assert!(err.to_string().contains("not supported yet"), "{err}");
}

#[test]
fn imports_normalise_format_and_layout() {
    let (root, lib) = new_lib();
    let mut lib = lib.with_importer(StubText);
    for (name, format) in [("a.AZW3", "mobi"), ("b.markdown", "md"), ("c.htm", "html")] {
        let (_src, path) = write_src(name, name.as_bytes());
        assert!(lib.import(&Cancel::none(), &path).unwrap());
        let b = books(&lib).into_iter().find(|b| b.format == format).expect(format);
        assert_eq!(b.id, b.hash);
        assert_eq!(b.path, format!("books/{}/{}{}", &b.hash[..2], b.hash, go_ext(name).to_lowercase()));
        assert!(Path::new(&root.path().join(&b.path)).is_file());
    }
}

#[test]
fn go_path_helpers() {
    assert_eq!(go_ext("a/b.c/d"), "");
    assert_eq!(go_ext("a/b.TXT"), ".TXT");
    assert_eq!(go_ext(".epub"), ".epub");
    assert_eq!(go_base("a/b/"), "b");
    assert_eq!(go_base(""), ".");
    assert_eq!(go_base("///"), "/");
}

#[test]
fn url_parsing_and_content_disposition() {
    assert_eq!(url::parse_http_path("https://h/a%20b/书.epub?x=1#f").as_deref(), Some("/a b/书.epub"));
    assert_eq!(url::parse_http_path("HTTP://h").as_deref(), Some(""));
    assert!(url::parse_http_path("file:///a.epub").is_none());
    assert!(url::parse_http_path("https:///a.epub").is_none());
    assert!(url::parse_http_path("https://h/%zz").is_none());
    // Same verdicts as Go url.Parse.
    assert_eq!(url::parse_http_path("http://host/a b.epub").as_deref(), Some("/a b.epub"));
    assert_eq!(url::parse_http_path("http://h/a?x=1 2").as_deref(), Some("/a"));
    assert_eq!(url::parse_http_path("http://h/a b.epub#frag").as_deref(), Some("/a b.epub"));
    assert!(url::parse_http_path("http://ho st/a").is_none());
    assert!(url::parse_http_path("http://h/#%zz").is_none());
    assert!(url::parse_http_path("http://h/a b%zz.epub").is_none());
    assert_eq!(url::encode_for_request("http://h/书 a"), "http://h/%E4%B9%A6%20a");
    let f = url::content_disposition_filename;
    assert_eq!(f(r#"attachment; filename="a b.epub""#).as_deref(), Some("a b.epub"));
    assert_eq!(f("attachment; filename=x.pdf").as_deref(), Some("x.pdf"));
    assert_eq!(f("attachment; filename*=UTF-8''%E4%B9%A6.epub").as_deref(), Some("书.epub"));
    assert_eq!(f(""), None);
}

#[test]
fn import_url_uses_content_disposition() {
    let (_root, lib) = new_lib();
    let mut lib = lib.with_importer(StubText);
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let addr = listener.local_addr().unwrap();
    std::thread::spawn(move || {
        if let Ok((mut s, _)) = listener.accept() {
            let mut r = BufReader::new(s.try_clone().unwrap());
            loop {
                let mut h = String::new();
                if r.read_line(&mut h).unwrap_or(0) == 0 || h == "\r\n" {
                    break;
                }
            }
            let _ = s.write_all(b"HTTP/1.1 200 OK\r\nContent-Disposition: attachment; filename=\"x.txt\"\r\nContent-Length: 3\r\nConnection: close\r\n\r\nabc");
        }
    });
    assert!(lib.import_url(&Cancel::none(), &format!("http://{addr}/dl")).unwrap());
    let all = books(&lib);
    assert!(all.len() == 1 && all[0].format == "txt" && all[0].title == "download", "{all:?}");
}

#[test]
fn http_error_status_is_reported() {
    let (_root, mut lib) = new_lib();
    let base = serve(|_| (404, b"no".to_vec()));
    let err = lib.import_url(&Cancel::none(), &format!("{base}/a.epub")).unwrap_err();
    assert!(err.to_string().contains("HTTP 404"), "{err}");
}

#[test]
fn book_info_epub_and_cloud_only() {
    let (_root, mut lib) = new_lib();
    let (_src, path) = write_src("a.epub", &epub_fixture());
    lib.import(&Cancel::none(), &path).unwrap();
    let id = books(&lib)[0].id.clone();
    let info = lib.book_info(&id).unwrap();
    assert_eq!(info.chapters, 2);
    assert_eq!(info.book.id, id);
    lib.store.add_book(&cloud_book(&"cd".repeat(32), "epub"), &[]).unwrap();
    let cloud = lib.book_info("01REMOTEBOOK000000000000").unwrap();
    assert_eq!(cloud.chapters, 0);
    assert!(lib.book_info("missing").is_err());
}
