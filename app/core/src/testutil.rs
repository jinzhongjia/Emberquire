//! Shared test fixtures (port of Go `internal/testutil`). Test-only.
use std::io::Write;

/// A 4x4 RGBA PNG (same colour as the Go fixture).
pub const COVER_PNG: &[u8] = &[137,80,78,71,13,10,26,10,0,0,0,13,73,72,68,82,0,0,0,4,0,0,0,4,8,6,0,0,0,169,241,158,126,0,0,0,18,73,68,65,84,120,156,99,112,72,88,240,31,25,51,144,46,0,0,178,120,35,241,128,229,66,177,0,0,0,0,73,69,78,68,174,66,96,130];

/// Build a zip from (name, bytes) pairs, in the given order.
pub fn zip_bytes(files: &[(&str, &[u8])]) -> Vec<u8> {
    let mut buf = std::io::Cursor::new(Vec::new());
    {
        let mut zw = zip::ZipWriter::new(&mut buf);
        let opts = zip::write::SimpleFileOptions::default();
        for (name, data) in files {
            zw.start_file(*name, opts).unwrap();
            zw.write_all(data).unwrap();
        }
        zw.finish().unwrap();
    }
    buf.into_inner()
}

/// Port of Go `testutil.EPUB`: two chapters, nav TOC, cover.
pub fn epub() -> Vec<u8> {
    let opf = r#"<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:title>离线阅读</dc:title><dc:creator>测试作者</dc:creator><meta name="cover" content="cover"/></metadata><manifest><item id="a" href="first.xhtml" media-type="application/xhtml+xml"/><item id="b" href="second.xhtml" media-type="application/xhtml+xml"/><item id="cover" href="cover.png" media-type="image/png"/><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest><spine><itemref idref="a"/><itemref idref="b"/></spine></package>"#;
    let nav = r#"<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="first.xhtml">第一章</a><ol><li><a href="second.xhtml">第二章</a></li></ol></li></ol></nav></body></html>"#;
    let first = r#"<html><body><h1>第一章</h1><p>本地优先，离线阅读。</p><script>window.pwned = true</script><img src="https://example.invalid/tracker" onerror="alert(1)"/></body></html>"#;
    let second = r#"<html><body><h1>第二章</h1><p>恢复阅读进度。</p></body></html>"#;
    zip_bytes(&[
        ("mimetype", b"application/epub+zip"),
        ("META-INF/container.xml", br#"<container><rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>"#),
        ("OPS/book.opf", opf.as_bytes()),
        ("OPS/nav.xhtml", nav.as_bytes()),
        ("OPS/first.xhtml", first.as_bytes()),
        ("OPS/second.xhtml", second.as_bytes()),
        ("OPS/cover.png", COVER_PNG),
    ])
}
