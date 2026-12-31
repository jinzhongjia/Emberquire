//! Ports of every Go test in `internal/formats/epub/*_test.go` (fuzz tests
//! run as plain seed-corpus tests).

use std::collections::BTreeMap;
use std::time::Duration;

use super::obfuscation::sha1;
use super::*;
use crate::testutil::zip_bytes;

// ---- helpers (epub_test.go, helpers_test.go) -------------------------------

#[derive(Clone, Default)]
struct Files(BTreeMap<String, Vec<u8>>);

impl Files {
    fn set(&mut self, name: &str, content: impl AsRef<[u8]>) {
        self.0.insert(name.to_string(), content.as_ref().to_vec());
    }

    fn remove(&mut self, name: &str) {
        self.0.remove(name);
    }

    fn string(&self, name: &str) -> String {
        String::from_utf8(self.0.get(name).cloned().unwrap_or_default()).unwrap()
    }

    /// strings.Replace(files[name], old, new, 1)
    fn replace1(&mut self, name: &str, old: &str, new: &str) {
        let v = self.string(name).replacen(old, new, 1);
        self.set(name, v);
    }
}

fn archive(files: &Files) -> Vec<u8> {
    let list: Vec<(&str, &[u8])> = files
        .0
        .iter()
        .map(|(k, v)| (k.as_str(), v.as_slice()))
        .collect();
    zip_bytes(&list)
}

fn fixture() -> Files {
    let mut f = Files::default();
    f.set("mimetype", "application/epub+zip");
    f.set("META-INF/container.xml", r##"<container><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>"##);
    f.set("OPS/content.opf", r##"<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:title>测试 &amp; 阅读</dc:title><dc:creator>作者</dc:creator><dc:language>zh-CN</dc:language></metadata><manifest><item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/><item id="two" href="second.xhtml" media-type="application/xhtml+xml"/><item id="css" href="style.css" media-type="text/css"/></manifest><spine><itemref idref="one"/><itemref idref="two"/></spine></package>"##);
    f.set(
        "OPS/chapters/第一章.xhtml",
        "<html><body><h1>第一章</h1><p>你好，世界。</p></body></html>",
    );
    f.set("OPS/second.xhtml", "<html><body><p>第二章</p></body></html>");
    f.set("OPS/style.css", "p { color: black }");
    f
}

fn open_files(files: &Files) -> Publication {
    Publication::open_bytes(archive(files)).expect("open")
}

fn open_files_err(files: &Files) -> Error {
    match Publication::open_bytes(archive(files)) {
        Ok(_) => panic!("accepted invalid EPUB"),
        Err(e) => e,
    }
}

fn with_opf(files: &mut Files, metadata: &str, manifest: &str, spine: &str, guide: &str) {
    let metadata = if metadata.is_empty() {
        String::new()
    } else {
        format!("<metadata>{metadata}</metadata>")
    };
    files.set(
        "OPS/content.opf",
        format!(
            r##"<package xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf" unique-identifier="bookid">{metadata}<manifest>{manifest}</manifest><spine>{spine}</spine>{guide}</package>"##
        ),
    );
}

const CH1: &str = r##"<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>"##;
const CH2: &str = r##"<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>"##;
const TITLE_LANG: &str = "<dc:title>导航</dc:title><dc:language>zh</dc:language>";

// ---- epub_test.go ------------------------------------------------------------

#[test]
fn open_metadata_and_spine() {
    let data = archive(&fixture());
    let size = data.len() as u64;
    let book = Publication::open(std::io::Cursor::new(data), size).unwrap();
    assert_eq!(book.title, "测试 & 阅读");
    assert_eq!(book.author, "作者");
    assert_eq!(book.spine.len(), 2);
    assert_eq!(book.spine_len(), 2);
    assert_eq!(book.spine[0], "OPS/chapters/第一章.xhtml");
    let (content, media) = book.resource(&book.spine[0]).unwrap();
    assert!(String::from_utf8(content).unwrap().contains("你好"));
    assert_eq!(media, "application/xhtml+xml");
}

#[test]
fn reject_malformed_publications() {
    type Mutate = Box<dyn Fn(&mut Files)>;
    let cases: Vec<(&str, Mutate)> = vec![
        ("missing container", Box::new(|f| f.remove("META-INF/container.xml"))),
        ("invalid mimetype", Box::new(|f| f.set("mimetype", "application/zip"))),
        ("no spine", Box::new(|f| f.set("OPS/content.opf", "<package/>"))),
        ("missing chapter", Box::new(|f| f.remove("OPS/second.xhtml"))),
        ("traversal", Box::new(|f| f.set("../outside", "secret"))),
        (
            "remote item",
            Box::new(|f| f.replace1("OPS/content.opf", "second.xhtml", "https://example.invalid/chapter")),
        ),
        (
            "duplicate chapter",
            Box::new(|f| f.replace1("OPS/content.opf", r##"id="two""##, r##"id="one""##)),
        ),
    ];
    for (name, mutate) in cases {
        let mut files = fixture();
        mutate(&mut files);
        assert!(
            Publication::open_bytes(archive(&files)).is_err(),
            "accepted malformed EPUB: {name}"
        );
    }
}

#[test]
fn resources_are_manifest_only_and_bounded() {
    let mut files = fixture();
    files.set("private.txt", "not in manifest");
    let book = open_files(&files);
    for name in [
        "private.txt",
        "../private.txt",
        "/OPS/second.xhtml",
        "META-INF/container.xml",
    ] {
        assert!(book.resource(name).is_err(), "served {name:?}");
    }
}

#[test]
fn cover() {
    let png_bytes: Vec<u8> = {
        let mut v = vec![0x89];
        v.extend_from_slice(b"PNG\r\n\x1a\nfake-png");
        v
    };
    // meta cover
    {
        let mut files = fixture();
        files.replace1(
            "OPS/content.opf",
            "</metadata>",
            r##"<meta name="cover" content="pic"/></metadata>"##,
        );
        files.replace1(
            "OPS/content.opf",
            "</manifest>",
            r##"<item id="pic" href="cover.png" media-type="image/png"/></manifest>"##,
        );
        files.set("OPS/cover.png", &png_bytes);
        let book = open_files(&files);
        let (data, media) = book.cover().unwrap();
        assert_eq!(media, "image/png");
        assert_eq!(data, png_bytes);
    }
    // cover-image property
    {
        let mut files = fixture();
        files.replace1(
            "OPS/content.opf",
            "</manifest>",
            r##"<item id="pic" href="cover.jpg" media-type="image/jpeg" properties="nav cover-image"/></manifest>"##,
        );
        files.set("OPS/cover.jpg", "jpeg-bytes");
        let book = open_files(&files);
        let (data, media) = book.cover().unwrap();
        assert_eq!(media, "image/jpeg");
        assert_eq!(data, b"jpeg-bytes");
    }
    // no cover
    {
        let book = open_files(&fixture());
        assert!(book.cover().is_err(), "reported a cover that does not exist");
        assert!(book.cover().unwrap_err().is_not_exist());
    }
    // non raster cover ignored
    {
        let mut files = fixture();
        files.replace1(
            "OPS/content.opf",
            "</manifest>",
            r##"<item id="pic" href="cover.svg" media-type="image/svg+xml" properties="cover-image"/></manifest>"##,
        );
        files.set("OPS/cover.svg", "<svg/>");
        let book = open_files(&files);
        assert!(book.cover().is_err(), "served an SVG cover");
    }
}

fn toc_entry(label: &str, index: usize, depth: usize, fragment: &str) -> TocEntry {
    TocEntry {
        label: label.into(),
        index,
        depth,
        fragment: fragment.into(),
        kind: String::new(),
    }
}

#[test]
fn toc() {
    // nav document
    {
        let mut files = fixture();
        files.replace1(
            "OPS/content.opf",
            "</manifest>",
            r##"<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest>"##,
        );
        files.set("OPS/nav.xhtml", r##"<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="chapters/第一章.xhtml">第一章</a><ol><li><a href="second.xhtml#part">第二节</a></li></ol></li></ol></nav></body></html>"##);
        let book = open_files(&files);
        let want = vec![toc_entry("第一章", 0, 0, ""), toc_entry("第二节", 1, 1, "part")];
        assert_eq!(book.toc, want);
    }
    // ncx fallback
    {
        let mut files = fixture();
        files.replace1(
            "OPS/content.opf",
            "</manifest>",
            r##"<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/></manifest>"##,
        );
        files.set("OPS/toc.ncx", r##"<ncx><navMap><navPoint><navLabel><text>第一章</text></navLabel><content src="chapters/第一章.xhtml"/><navPoint><navLabel><text>小节</text></navLabel><content src="second.xhtml"/></navPoint></navPoint></navMap></ncx>"##);
        let book = open_files(&files);
        assert_eq!(book.toc.len(), 2, "toc: {:?}", book.toc);
        assert_eq!((book.toc[0].label.as_str(), book.toc[0].index), ("第一章", 0));
        assert_eq!(
            (book.toc[1].label.as_str(), book.toc[1].index, book.toc[1].depth),
            ("小节", 1, 1)
        );
    }
    // no toc
    {
        let book = open_files(&fixture());
        assert!(book.toc.is_empty(), "toc: {:?}", book.toc);
    }
}

#[test]
fn fuzz_open_seeds() {
    let mut seeds: Vec<Vec<u8>> = vec![b"not a zip".to_vec(), archive(&fixture())];
    {
        let mut files = fixture();
        files.replace1("OPS/content.opf", "</manifest>", r##"<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest>"##);
        files.set("OPS/nav.xhtml", r##"<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="chapters/第一章.xhtml#start">第一章</a></li></ol></nav><nav epub:type="landmarks"><ol><li><a epub:type="bodymatter" href="second.xhtml">正文</a></li></ol></nav><nav epub:type="page-list"><ol><li><a href="second.xhtml#p1">1</a></li></ol></nav></body></html>"##);
        seeds.push(archive(&files));
    }
    {
        let mut files = fixture();
        files.replace1("OPS/content.opf", "</manifest>", r##"<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/></manifest>"##);
        files.replace1("OPS/content.opf", "<spine>", r##"<spine toc="ncx">"##);
        files.set("OPS/toc.ncx", r##"<ncx><navMap><navPoint><navLabel><text>第一章</text></navLabel><content src="chapters/第一章.xhtml#start"/></navPoint></navMap><pageList><pageTarget type="normal"><navLabel><text>1</text></navLabel><content src="second.xhtml#p1"/></pageTarget></pageList><navList><navTarget><navLabel><text>正文</text></navLabel><content src="second.xhtml"/></navTarget></navList></ncx>"##);
        seeds.push(archive(&files));
    }
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            r##"<dc:title id="t1">主标题</dc:title><meta refines="#t1" property="title-type">main</meta><dc:creator id="c1">作者</dc:creator><meta refines="#c1" property="display-seq">1</meta><dc:identifier id="bookid">urn:uuid:123e4567-e89b-12d3-a456-426614174000</dc:identifier><dc:language>zh</dc:language>"##,
            &format!(r##"{CH1}{CH2}<item id="font" href="fonts/test.ttf" media-type="font/ttf"/>"##),
            r##"<itemref idref="one" linear="no"/><itemref idref="two"/>"##,
            "",
        );
        files.set("OPS/fonts/test.ttf", "x".repeat(2000));
        files.set("META-INF/encryption.xml", r##"<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/fonts/test.ttf"/></CipherData></EncryptedData></encryption>"##);
        seeds.push(archive(&files));
    }
    {
        let mut files = fixture();
        files.set("META-INF/encryption.xml", r##"<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData></encryption>"##);
        seeds.push(archive(&files));
    }
    {
        let mut files = fixture();
        files.set("META-INF/rights.xml", "<rights/>");
        seeds.push(archive(&files));
    }
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            "<dc:title>标题</dc:title><dc:language>zh</dc:language>",
            &format!(r##"{CH1}<item id="dtb" href="legacy.dtb" media-type="application/x-dtbook+xml" fallback="one"/>"##),
            r##"<itemref idref="dtb"/>"##,
            r##"<guide><reference type="bodymatter" title="正文" href="chapters/第一章.xhtml#start"/></guide>"##,
        );
        files.set("OPS/legacy.dtb", "<dtb/>");
        seeds.push(archive(&files));
    }
    {
        let mut files = fixture();
        files.set(
            "META-INF/container.xml",
            format!("{}{}", "<a>".repeat(300), "</a>".repeat(300)),
        );
        seeds.push(archive(&files));
    }
    for seed in seeds {
        let _ = Publication::open_bytes(seed);
    }
}

// ---- accessibility_resource_test.go ----------------------------------------

#[test]
fn accessibility_metadata_and_media_active_class() {
    let mut files = fixture();
    with_opf(
        &mut files,
        &[
            "<dc:title>无障碍书</dc:title><dc:language>zh</dc:language>",
            r##"<meta property="schema:accessMode">textual</meta>"##,
            r##"<meta property="schema:accessMode">visual</meta>"##,
            r##"<meta property="schema:accessModeSufficient">textual,visual</meta>"##,
            r##"<meta property="schema:accessibilityFeature">alternativeText</meta>"##,
            r##"<meta property="schema:accessibilityFeature">tableOfContents</meta>"##,
            r##"<meta property="schema:accessibilityFeature">audioDescription</meta>"##,
            r##"<meta property="schema:accessibilityHazard">none</meta>"##,
            r##"<meta property="schema:accessibilitySummary">一本可读的书</meta>"##,
            r##"<meta property="dcterms:conformsTo">EPUB-A11y-1.1</meta>"##,
            r##"<meta property="a11y:certifiedBy">示例认证机构</meta>"##,
            r##"<meta property="a11y:certifierCredential">认证编号 42</meta>"##,
            r##"<meta property="a11y:certifierReport">https://example.com/report</meta>"##,
            r##"<meta property="schema:accessibilityAPI">ARIA</meta>"##,
            r##"<meta property="schema:accessibilityControl">fullKeyboardControl</meta>"##,
            r##"<meta property="media:active-class">-epub-media-overlay-active</meta>"##,
            r##"<meta property="media:playback-active-class">-epub-media-overlay-playing</meta>"##,
        ]
        .concat(),
        CH1,
        r##"<itemref idref="one"/>"##,
        "",
    );
    let book = open_files(&files);
    let md = &book.metadata;
    assert_eq!(md.media_active_class, "-epub-media-overlay-active");
    let acc = &md.accessibility;
    assert_eq!(acc.access_modes.join(","), "textual,visual");
    assert_eq!(acc.access_mode_sufficient.join(","), "textual,visual");
    assert_eq!(
        acc.accessibility_features.join(","),
        "alternativeText,tableOfContents,audioDescription"
    );
    assert_eq!(acc.accessibility_hazards.join(","), "none");
    assert_eq!(acc.accessibility_summary, "一本可读的书");
    assert_eq!(acc.conforms_to.join(","), "EPUB-A11y-1.1");
    assert_eq!(acc.certified_by.join(","), "示例认证机构");
    assert_eq!(acc.certifier_credential.join(","), "认证编号 42");
    assert_eq!(acc.certifier_report.join(","), "https://example.com/report");
    assert_eq!(acc.accessibility_api.join(","), "ARIA");
    assert_eq!(acc.accessibility_control.join(","), "fullKeyboardControl");
}

#[test]
fn accessibility_metadata_name_content_and_dedup() {
    let mut files = fixture();
    with_opf(
        &mut files,
        &[
            "<dc:title>旧式</dc:title><dc:language>zh</dc:language>",
            r##"<meta name="schema:accessMode" content="textual"/>"##,
            r##"<meta property="schema:accessMode">textual</meta>"##,
            r##"<meta property="schema:accessibilityFeature">largePrint</meta>"##,
        ]
        .concat(),
        CH1,
        r##"<itemref idref="one"/>"##,
        "",
    );
    let book = open_files(&files);
    let acc = &book.metadata.accessibility;
    assert_eq!(acc.access_modes, vec!["textual"]);
    assert_eq!(acc.accessibility_features, vec!["largePrint"]);
}

#[test]
fn text_linearizes_mathml() {
    let mut files = fixture();
    let deep = format!("{}<mi>x</mi>{}", "<mrow>".repeat(200), "</mrow>".repeat(200));
    files.set(
        "OPS/chapters/第一章.xhtml",
        &format!(
            r##"<html><body>
		<p>正文 <math><mfrac><mi>a</mi><mi>b</mi></mfrac></math> 结束</p>
		<math alttext="E=mc^2"><mrow><mi>x</mi></mrow></math>
		<math><semantics><mrow><mi>x</mi><mo>+</mo><mn>1</mn></mrow><annotation encoding="application/x-tex">x+1</annotation></semantics></math>
		<math><mtable><mtr><mtd><mi>a</mi></mtd><mtd><mi>b</mi></mtd></mtr><mtr><mtd><mi>c</mi></mtd><mtd><mi>d</mi></mtd></mtr></mtable></math>
		<math><mfrac><mi>a</mi></mfrac></math>
		<math><maction><mi>a</mi><mi>b</mi></maction></math>
		<math><semantics><mi>a</mi><mi>b</mi></semantics></math>
		<math>{deep}</math>
		<script>bad()</script>
	</body></html>"##
        ),
    );
    let book = open_files(&files);
    let text = book.text("OPS/chapters/第一章.xhtml").unwrap();
    // The expected string is what Go `Publication.Text` produces for the same
    // markup (mathml.Linearize: alttext/annotation first, mtable cells joined
    // with " | ", mfrac with one child -> "a", maction/semantics first child
    // only, over-deep MathML falls back to plain text).
    assert_eq!(text, "正文 (a)/(b) 结束 E=mc^2 x+1 a | b c | d a a a x", "Text = {text:?}");
    assert!(
        !text.contains("mfrac") && !text.contains("<math") && !text.contains("bad()") && !text.contains("abcd"),
        "raw MathML or script leaked: {text:?}"
    );
}

#[test]
fn text_basic_skips_script_and_head() {
    let book = Publication::open_bytes(crate::testutil::epub()).unwrap();
    let text = book.text("OPS/first.xhtml").unwrap();
    assert_eq!(text, "第一章 本地优先，离线阅读。");
    assert_eq!(book.title, "离线阅读");
    assert_eq!(book.toc.len(), 2);
    let (cover, media) = book.cover().unwrap();
    assert_eq!(media, "image/png");
    assert_eq!(cover, crate::testutil::COVER_PNG);
}

#[test]
fn media_resource_limits_and_copy() {
    let large = "a".repeat(MAX_RESOURCE_BYTES + 1);
    let mut files = fixture();
    with_opf(
        &mut files,
        "<dc:title>大音频</dc:title><dc:language>zh</dc:language>",
        &format!(r##"{CH1}<item id="audio" href="audio/large.wav" media-type="audio/wav"/>"##),
        r##"<itemref idref="one"/>"##,
        "",
    );
    files.set("OPS/audio/large.wav", &large);
    let book = open_files(&files);
    // Ordinary resource keeps the 16 MiB cap.
    let err = book.resource("OPS/audio/large.wav").unwrap_err();
    assert!(err.to_string().contains("size limit"), "Resource error = {err}");
    // Manifest audio resource up to 512 MiB is readable.
    let (data, media) = book.media_resource("OPS/audio/large.wav").unwrap();
    assert_eq!(media, "audio/wav");
    assert_eq!(data.len(), MAX_RESOURCE_BYTES + 1);
    let mut buf = Vec::new();
    book.copy_media("OPS/audio/large.wav", &mut buf).unwrap();
    assert_eq!(buf.len(), MAX_RESOURCE_BYTES + 1);
    // Non-media manifest resources over 16 MiB are still rejected at open.
    let mut bad = fixture();
    with_opf(
        &mut bad,
        "<dc:title>大图</dc:title><dc:language>zh</dc:language>",
        &format!(r##"{CH1}<item id="pic" href="pic.png" media-type="image/png"/>"##),
        r##"<itemref idref="one"/>"##,
        "",
    );
    bad.set("OPS/pic.png", &large);
    let err = open_files_err(&bad);
    assert!(err.to_string().contains("size limit"), "oversized image accepted: {err}");
    // Non-media files cannot be read through media_resource.
    assert!(book.media_resource("OPS/chapters/第一章.xhtml").is_err());
}

// ---- mediaoverlay_test.go ---------------------------------------------------

#[test]
fn media_overlay_and_smil_manifest() {
    let mut files = fixture();
    with_opf(
        &mut files,
        "<dc:title>有声</dc:title><dc:language>zh</dc:language>",
        &format!(
            r##"<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml" media-overlay="ov"/>{CH2}<item id="ov" href="overlay.smil" media-type="application/smil+xml"/>"##
        ),
        r##"<itemref idref="one"/><itemref idref="two"/>"##,
        "",
    );
    files.set("OPS/overlay.smil", r##"<smil xmlns="http://www.w3.org/ns/SMIL"/>"##);
    let book = open_files(&files);
    let chapter = book.manifest.iter().find(|m| m.id == "one").unwrap();
    let overlay = book.manifest.iter().find(|m| m.id == "ov").unwrap();
    assert_eq!(chapter.media_overlay, "ov");
    assert_eq!(overlay.media_type, "application/smil+xml");
    assert_eq!(overlay.path, "OPS/overlay.smil");
    let (data, media) = book.resource("OPS/overlay.smil").unwrap();
    assert!(!data.is_empty());
    assert_eq!(media, "application/smil+xml");
}

#[test]
fn media_overlay_rejects_invalid() {
    let cases = [
        (
            "missing overlay id",
            format!(
                r##"<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml" media-overlay="missing"/>{CH2}"##
            ),
        ),
        (
            "non-smil overlay target",
            format!(
                r##"<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml" media-overlay="two"/>{CH2}"##
            ),
        ),
        (
            "smil file missing",
            format!(
                r##"<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml" media-overlay="ov"/>{CH2}<item id="ov" href="missing.smil" media-type="application/smil+xml"/>"##
            ),
        ),
    ];
    for (name, manifest) in cases {
        let mut files = fixture();
        with_opf(
            &mut files,
            "<dc:title>有声</dc:title><dc:language>zh</dc:language>",
            &manifest,
            r##"<itemref idref="one"/><itemref idref="two"/>"##,
            "",
        );
        assert!(
            Publication::open_bytes(archive(&files)).is_err(),
            "expected error: {name}"
        );
    }
}

// ---- metadata_test.go -------------------------------------------------------

#[test]
fn opf_metadata_refines() {
    let mut files = fixture();
    with_opf(
        &mut files,
        &[
            r##"<dc:title id="t1">副标题</dc:title>"##,
            r##"<dc:title id="t2">主标题</dc:title>"##,
            r##"<meta refines="#t1" property="title-type">subtitle</meta>"##,
            r##"<meta refines="#t1" property="display-seq">2</meta>"##,
            r##"<meta refines="#t2" property="title-type">main</meta>"##,
            r##"<meta refines="#t2" property="display-seq">1</meta>"##,
            r##"<meta refines="#t2" property="file-as">标题, 主</meta>"##,
            r##"<dc:creator id="c1">作者乙</dc:creator>"##,
            r##"<meta refines="#c1" property="role" scheme="marc:relators">aut</meta>"##,
            r##"<meta refines="#c1" property="display-seq">2</meta>"##,
            r##"<dc:creator id="c2">作者甲</dc:creator>"##,
            r##"<meta refines="#c2" property="role" scheme="marc:relators">aut</meta>"##,
            r##"<meta refines="#c2" property="display-seq">1</meta>"##,
            r##"<meta refines="#c2" property="file-as">甲, 作者</meta>"##,
            r##"<dc:creator id="c3">编辑者</dc:creator>"##,
            r##"<meta refines="#c3" property="role">edt</meta>"##,
            "<dc:language>zh-CN</dc:language><dc:language>en</dc:language>",
            r##"<dc:identifier id="isbn">urn:isbn:other</dc:identifier>"##,
            r##"<dc:identifier id="bookid">urn:uuid:123e4567-e89b-12d3-a456-426614174000</dc:identifier>"##,
            "<dc:publisher>出版社</dc:publisher>",
            "<dc:description>一本书的简介</dc:description>",
            "<dc:subject>小说</dc:subject><dc:subject>科幻</dc:subject>",
            "<dc:date>2020-01-02</dc:date>",
            r##"<meta property="dcterms:modified">2021-02-03T04:05:06Z</meta>"##,
            r##"<meta property="belongs-to-collection" id="s1">系列甲</meta>"##,
            r##"<meta refines="#s1" property="collection-type">series</meta>"##,
            r##"<meta refines="#s1" property="group-position">3</meta>"##,
        ]
        .concat(),
        &format!("{CH1}{CH2}"),
        r##"<itemref idref="one"/><itemref idref="two"/>"##,
        "",
    );
    let book = open_files(&files);
    let md = &book.metadata;
    assert_eq!((book.title.as_str(), md.title.as_str()), ("主标题", "主标题"));
    assert_eq!(md.titles.len(), 2);
    assert_eq!(
        (md.titles[1].kind.as_str(), md.titles[1].file_as.as_str(), md.titles[1].display_seq),
        ("main", "标题, 主", 1)
    );
    assert_eq!((md.titles[0].kind.as_str(), md.titles[0].display_seq), ("subtitle", 2));
    assert_eq!(md.creators.len(), 3);
    assert_eq!((md.creators[0].role.as_str(), md.creators[0].display_seq), ("aut", 2));
    assert_eq!(md.creators[1].file_as, "甲, 作者");
    assert_eq!(md.creators[2].role, "edt");
    assert_eq!(md.author, "作者甲, 作者乙");
    assert_eq!(book.author, "作者甲, 作者乙");
    assert_eq!(md.authors.len(), 2);
    assert_eq!(md.authors[0], "作者甲");
    assert_eq!(md.language, "zh-CN");
    assert_eq!(md.languages.len(), 2);
    assert_eq!(book.language, "zh-CN");
    assert_eq!(md.identifier, "urn:uuid:123e4567-e89b-12d3-a456-426614174000");
    assert_eq!(md.identifiers.len(), 2);
    assert_eq!(md.identifiers[0].id, "isbn");
    assert_eq!(md.identifiers[1].value, md.identifier);
    assert_eq!(md.publisher, "出版社");
    assert_eq!(md.description, "一本书的简介");
    assert_eq!(md.subjects.len(), 2);
    assert_eq!(md.subjects[1], "科幻");
    assert_eq!(md.date, "2020-01-02");
    assert_eq!(md.modified, "2021-02-03T04:05:06Z");
    assert_eq!(md.series, "系列甲");
    assert_eq!(md.series_index, "3");
}

#[test]
fn opf_metadata_fallbacks() {
    // display seq chooses main title
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            &[
                r##"<dc:title id="a">第三</dc:title><meta refines="#a" property="display-seq">3</meta>"##,
                r##"<dc:title id="b">第一</dc:title><meta refines="#b" property="display-seq">1</meta>"##,
                "<dc:language>zh</dc:language>",
            ]
            .concat(),
            CH1,
            r##"<itemref idref="one"/>"##,
            "",
        );
        assert_eq!(open_files(&files).metadata.title, "第一");
    }
    // first title without refinements
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            "<dc:title>甲</dc:title><dc:title>乙</dc:title><dc:language>zh</dc:language>",
            CH1,
            r##"<itemref idref="one"/>"##,
            "",
        );
        let book = open_files(&files);
        assert_eq!(book.metadata.title, "甲");
        assert_eq!(book.metadata.author, "");
    }
    // calibre series and all creators
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            &[
                "<dc:title>书</dc:title><dc:creator>甲</dc:creator><dc:creator>乙</dc:creator><dc:language>zh</dc:language>",
                r##"<meta name="calibre:series" content="Calibre 系列"/><meta name="calibre:series_index" content="2.5"/>"##,
            ]
            .concat(),
            CH1,
            r##"<itemref idref="one"/>"##,
            "",
        );
        let book = open_files(&files);
        assert_eq!(book.metadata.author, "甲, 乙");
        assert_eq!(book.metadata.series, "Calibre 系列");
        assert_eq!(book.metadata.series_index, "2.5");
    }
    // invalid display-seq ignored
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            r##"<dc:title id="a">第一</dc:title><meta refines="#a" property="display-seq">oops</meta><dc:language>zh</dc:language>"##,
            CH1,
            r##"<itemref idref="one"/>"##,
            "",
        );
        let book = open_files(&files);
        assert_eq!(book.metadata.title, "第一");
        assert_eq!(book.metadata.titles[0].display_seq, 0);
    }
}

#[test]
fn opf_metadata_rejects_malformed() {
    // invalid xml
    {
        let mut files = fixture();
        files.set("OPS/content.opf", "<package><metadata>");
        open_files_err(&files);
    }
    // deep nesting
    {
        let mut files = fixture();
        files.set(
            "OPS/content.opf",
            format!("<package>{}{}</package>", "<x>".repeat(300), "</x>".repeat(300)),
        );
        open_files_err(&files);
    }
    // oversized xml
    {
        let mut files = fixture();
        files.set("OPS/content.opf", " ".repeat(MAX_RESOURCE_BYTES + 1));
        let err = open_files_err(&files);
        assert!(err.to_string().contains("size limit"), "unexpected error: {err}");
    }
}

// ---- navigation_test.go -----------------------------------------------------

#[test]
fn nav_toc_landmarks_and_page_list() {
    let mut files = fixture();
    with_opf(
        &mut files,
        "<dc:title>导航</dc:title><dc:language>zh</dc:language>",
        &format!(
            r##"{CH1}{CH2}<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>"##
        ),
        r##"<itemref idref="one"/><itemref idref="two"/>"##,
        "",
    );
    files.set(
        "OPS/nav.xhtml",
        [
            r##"<html xmlns:epub="http://www.idpf.org/2007/ops"><body>"##,
            r##"<nav epub:type="toc"><ol><li><a href="chapters/第一章.xhtml#start">第一章</a>"##,
            r##"<ol><li><a href="second.xhtml#part">第二节</a></li></ol></li></ol></nav>"##,
            r##"<nav epub:type="landmarks"><ol>"##,
            r##"<li><a epub:type="bodymatter" href="chapters/第一章.xhtml#start">正文</a></li>"##,
            r##"<li><a epub:type="cover" href="second.xhtml">封面</a></li>"##,
            "</ol></nav>",
            r##"<nav epub:type="page-list"><ol><li><a href="second.xhtml#p1">1</a></li></ol></nav>"##,
            "</body></html>",
        ]
        .concat(),
    );
    let book = open_files(&files);
    assert_eq!(book.toc.len(), 2, "toc: {:?}", book.toc);
    assert_eq!(book.toc[0], toc_entry("第一章", 0, 0, "start"));
    assert_eq!(book.toc[1], toc_entry("第二节", 1, 1, "part"));
    assert_eq!(book.landmarks.len(), 2, "landmarks: {:?}", book.landmarks);
    let lm = &book.landmarks;
    assert_eq!(
        (lm[0].label.as_str(), lm[0].kind.as_str(), lm[0].index, lm[0].fragment.as_str()),
        ("正文", "bodymatter", 0, "start")
    );
    assert_eq!((lm[1].kind.as_str(), lm[1].index, lm[1].fragment.as_str()), ("cover", 1, ""));
    assert_eq!(book.page_list.len(), 1);
    let pl = &book.page_list[0];
    assert_eq!((pl.label.as_str(), pl.index, pl.fragment.as_str()), ("1", 1, "p1"));
}

#[test]
fn ncx_page_list_and_nav_target() {
    let mut files = fixture();
    with_opf(
        &mut files,
        "<dc:title>导航</dc:title><dc:language>zh</dc:language>",
        &format!(
            r##"{CH1}{CH2}<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>"##
        ),
        r##"<itemref idref="one"/><itemref idref="two"/>"##,
        "",
    );
    files.replace1("OPS/content.opf", "<spine>", r##"<spine toc="ncx">"##);
    files.set(
        "OPS/toc.ncx",
        [
            "<ncx>",
            r##"<navMap><navPoint><navLabel><text>第一章</text></navLabel><content src="chapters/第一章.xhtml#start"/>"##,
            r##"<navPoint><navLabel><text>小节</text></navLabel><content src="second.xhtml#part"/></navPoint></navPoint></navMap>"##,
            r##"<pageList><pageTarget type="normal"><navLabel><text>1</text></navLabel><content src="second.xhtml#p1"/></pageTarget></pageList>"##,
            r##"<navList><navTarget class="bodymatter"><navLabel><text>正文</text></navLabel><content src="chapters/第一章.xhtml#body"/></navTarget></navList>"##,
            "</ncx>",
        ]
        .concat(),
    );
    let book = open_files(&files);
    assert_eq!(book.toc.len(), 2);
    assert_eq!(book.toc[0].fragment, "start");
    assert_eq!(book.toc[1].fragment, "part");
    assert_eq!(book.toc[1].depth, 1);
    assert_eq!(book.page_list.len(), 1);
    let pl = &book.page_list[0];
    assert_eq!(
        (pl.label.as_str(), pl.index, pl.fragment.as_str(), pl.kind.as_str()),
        ("1", 1, "p1", "normal")
    );
    assert_eq!(book.landmarks.len(), 1);
    let lm = &book.landmarks[0];
    assert_eq!(
        (lm.label.as_str(), lm.kind.as_str(), lm.fragment.as_str()),
        ("正文", "bodymatter", "body")
    );
}

#[test]
fn epub2_guide_landmarks() {
    let mut files = fixture();
    with_opf(
        &mut files,
        "<dc:title>导航</dc:title><dc:language>zh</dc:language>",
        &format!("{CH1}{CH2}"),
        r##"<itemref idref="one"/><itemref idref="two"/>"##,
        &[
            r##"<guide><reference type="cover" title="封面" href="second.xhtml"/>"##,
            r##"<reference type="bodymatter" href="chapters/第一章.xhtml#body"/>"##,
            r##"<reference type="toc" title="目录" href="../escape.xhtml"/></guide>"##,
        ]
        .concat(),
    );
    let book = open_files(&files);
    assert_eq!(book.landmarks.len(), 2, "landmarks: {:?}", book.landmarks);
    let lm = &book.landmarks;
    assert_eq!((lm[0].label.as_str(), lm[0].kind.as_str(), lm[0].index), ("封面", "cover", 1));
    assert_eq!(
        (lm[1].label.as_str(), lm[1].kind.as_str(), lm[1].index, lm[1].fragment.as_str()),
        ("bodymatter", "bodymatter", 0, "body")
    );
}

#[test]
fn navigation_malformed_and_hostile() {
    let nav_item = r##"<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>"##;
    let ncx_item = r##"<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>"##;
    // malformed nav falls back to ncx
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            TITLE_LANG,
            &format!("{CH1}{nav_item}{ncx_item}"),
            r##"<itemref idref="one"/>"##,
            "",
        );
        files.set("OPS/nav.xhtml", r##"<html><body><nav epub:type="toc"><ol><li>"##);
        files.set("OPS/toc.ncx", r##"<ncx><navMap><navPoint><navLabel><text>第一章</text></navLabel><content src="chapters/第一章.xhtml"/></navPoint></navMap></ncx>"##);
        let book = open_files(&files);
        assert_eq!(book.toc.len(), 1, "toc: {:?}", book.toc);
        assert_eq!(book.toc[0].label, "第一章");
    }
    // deep nav ignored
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            TITLE_LANG,
            &format!("{CH1}{nav_item}"),
            r##"<itemref idref="one"/>"##,
            "",
        );
        files.set(
            "OPS/nav.xhtml",
            format!(
                r##"<html><body><nav epub:type="toc">{}<a href="chapters/第一章.xhtml">第一章</a>{}</nav></body></html>"##,
                "<ol><li>".repeat(300),
                "</li></ol>".repeat(300)
            ),
        );
        let book = open_files(&files);
        assert!(book.toc.is_empty(), "deep nav should not be parsed: {:?}", book.toc);
    }
    // external and non-spine nav links ignored
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            TITLE_LANG,
            &format!("{CH1}{nav_item}"),
            r##"<itemref idref="one"/>"##,
            "",
        );
        files.set(
            "OPS/nav.xhtml",
            [
                r##"<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol>"##,
                r##"<li><a href="https://example.invalid/x">外链</a></li>"##,
                r##"<li><a href="missing.xhtml">缺失</a></li>"##,
                r##"<li><a href="chapters/第一章.xhtml#ok">有效</a></li>"##,
                "</ol></nav></body></html>",
            ]
            .concat(),
        );
        let book = open_files(&files);
        assert_eq!(book.toc.len(), 1, "toc: {:?}", book.toc);
        assert_eq!((book.toc[0].label.as_str(), book.toc[0].fragment.as_str()), ("有效", "ok"));
    }
    // deep ncx ignored
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            TITLE_LANG,
            &format!("{CH1}{ncx_item}"),
            r##"<itemref idref="one"/>"##,
            "",
        );
        files.set(
            "OPS/toc.ncx",
            format!(
                "<ncx><navMap>{}{}</navMap></ncx>",
                r##"<navPoint><navLabel><text>章</text></navLabel><content src="chapters/第一章.xhtml"/>"##
                    .repeat(200),
                "</navPoint>".repeat(200)
            ),
        );
        let book = open_files(&files);
        assert!(book.toc.is_empty(), "deep ncx should be ignored: {:?}", book.toc);
    }
    // malformed ncx ignored
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            TITLE_LANG,
            &format!("{CH1}{ncx_item}"),
            r##"<itemref idref="one"/>"##,
            "",
        );
        files.set("OPS/toc.ncx", "<ncx><navMap>");
        let book = open_files(&files);
        assert!(book.toc.is_empty(), "malformed ncx should be ignored: {:?}", book.toc);
    }
}

// ---- obfuscation_test.go ----------------------------------------------------

fn strip_whitespace(v: &str) -> String {
    v.chars().filter(|c| !c.is_whitespace()).collect()
}

fn xor_prefix(plain: &[u8], key: &[u8], limit: usize) -> Vec<u8> {
    let mut out: Vec<u8> = plain[..plain.len().min(limit)].to_vec();
    for (i, b) in out.iter_mut().enumerate() {
        *b ^= key[i % key.len()];
    }
    out.extend_from_slice(&plain[plain.len().min(limit)..]);
    out
}

fn font_fixture(
    identifier: &str,
    encryption_xml: &str,
    extra_manifest: &str,
    extra_files: &[(&str, Vec<u8>)],
) -> Files {
    let mut files = fixture();
    with_opf(
        &mut files,
        &format!(
            r##"<dc:title>字体书</dc:title><dc:identifier id="bookid">{identifier}</dc:identifier><dc:language>zh</dc:language>"##
        ),
        &format!("{CH1}{CH2}{extra_manifest}"),
        r##"<itemref idref="one"/><itemref idref="two"/>"##,
        "",
    );
    if !encryption_xml.is_empty() {
        files.set("META-INF/encryption.xml", encryption_xml);
    }
    for (name, content) in extra_files {
        files.set(name, content);
    }
    files
}

#[test]
fn idpf_font_deobfuscation() {
    let identifier = " urn:uuid:123e4567-e89b-12d3-a456-426614174000 ";
    let key = sha1(strip_whitespace(identifier).as_bytes());
    let plain = "font-bytes-".repeat(160).into_bytes();
    assert!(plain.len() > IDPF_XOR_BYTES, "fixture too short: {}", plain.len());
    let encryption = r##"<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><enc:CipherData><enc:CipherReference URI="OPS/fonts/idpf.ttf"/></enc:CipherData></enc:EncryptedData></encryption>"##;
    let files = font_fixture(
        identifier,
        encryption,
        r##"<item id="font" href="fonts/idpf.ttf" media-type="font/ttf"/>"##,
        &[("OPS/fonts/idpf.ttf", xor_prefix(&plain, &key, IDPF_XOR_BYTES))],
    );
    let book = open_files(&files);
    let (got, media) = book.resource("OPS/fonts/idpf.ttf").unwrap();
    assert_eq!(media, "font/ttf");
    assert_eq!(got, plain, "IDPF resource was not deobfuscated after decompression");
}

#[test]
fn idpf_short_resource_and_both_algorithms() {
    let identifier = "urn:uuid:123e4567-e89b-12d3-a456-426614174000";
    let idpf_key = sha1(strip_whitespace(identifier).as_bytes());
    let uuid_hex = identifier.trim_start_matches("urn:uuid:").replace('-', "");
    let adobe_key = hex::decode(uuid_hex).unwrap();
    let short_plain = b"tiny-font".to_vec();
    let long_plain = "adobe-font-".repeat(150).into_bytes();
    let encryption = [
        "<encryption>",
        r##"<EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/fonts/short.otf"/></CipherData></EncryptedData>"##,
        r##"<EncryptedData><EncryptionMethod Algorithm="http://ns.adobe.com/pdf/enc#RC"/><CipherData><CipherReference URI="OPS/fonts/long.otf"/></CipherData></EncryptedData>"##,
        "</encryption>",
    ]
    .concat();
    let files = font_fixture(
        identifier,
        &encryption,
        r##"<item id="short" href="fonts/short.otf" media-type="font/otf"/><item id="long" href="fonts/long.otf" media-type="font/otf"/>"##,
        &[
            ("OPS/fonts/short.otf", xor_prefix(&short_plain, &idpf_key, IDPF_XOR_BYTES)),
            ("OPS/fonts/long.otf", xor_prefix(&long_plain, &adobe_key, ADOBE_XOR_BYTES)),
        ],
    );
    let book = open_files(&files);
    for (name, want) in [
        ("OPS/fonts/short.otf", &short_plain),
        ("OPS/fonts/long.otf", &long_plain),
    ] {
        let (got, _) = book.resource(name).unwrap();
        assert_eq!(&got, want, "{name}");
    }
}

#[test]
fn adobe_font_deobfuscation() {
    for (name, identifier) in [
        ("lowercase", "urn:uuid:123e4567-e89b-12d3-a456-426614174000"),
        ("uppercase", "URN:UUID:123E4567-E89B-12D3-A456-426614174000"),
    ] {
        let uuid_hex = identifier
            .to_lowercase()
            .trim_start_matches("urn:uuid:")
            .replace('-', "");
        let key = hex::decode(uuid_hex).unwrap();
        let plain = "adobe-font-".repeat(120).into_bytes();
        let encryption = r##"<encryption><EncryptedData><EncryptionMethod Algorithm="http://ns.adobe.com/pdf/enc#RC"/><CipherData><CipherReference URI="OPS/fonts/adobe.otf"/></CipherData></EncryptedData></encryption>"##;
        let files = font_fixture(
            identifier,
            encryption,
            r##"<item id="font" href="fonts/adobe.otf" media-type="font/otf"/>"##,
            &[("OPS/fonts/adobe.otf", xor_prefix(&plain, &key, ADOBE_XOR_BYTES))],
        );
        let book = open_files(&files);
        let (got, media) = book.resource("OPS/fonts/adobe.otf").unwrap();
        assert_eq!(media, "font/otf", "{name}");
        assert_eq!(got, plain, "{name}");
    }
}

#[test]
fn encryption_rejects_drm() {
    let algorithms = [
        ("aes", "http://www.w3.org/2001/04/xmlenc#aes128-cbc"),
        ("lcp", "http://www.idpf.org/2016/lcp"),
        ("fairplay", "https://www.apple.com/itunes/2020/06/fps"),
        ("adept", "http://example.invalid/adept"),
        ("missing-method", ""),
        ("unknown-prefix", "urn:example:drm"),
    ];
    for (name, algorithm) in algorithms {
        let encryption = format!(
            r##"<encryption><EncryptedData><EncryptionMethod Algorithm="{algorithm}"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData></encryption>"##
        );
        let files = font_fixture("urn:uuid:123e4567-e89b-12d3-a456-426614174000", &encryption, "", &[]);
        let err = open_files_err(&files);
        assert!(err.is_drm(), "algorithm/{name}: expected DRM, got {err}");
    }
    for (name, extra) in [
        ("META-INF/rights.xml", "<rights/>"),
        ("META-INF/license.lcpl", r##"{"id":"license"}"##),
        ("license.lcpl", r##"{"id":"license"}"##),
    ] {
        let mut files = fixture();
        files.set(name, extra);
        let err = open_files_err(&files);
        assert!(err.is_drm(), "rights/{name}: expected DRM, got {err}");
    }
    // rights with valid encryption
    let encryption = r##"<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData></encryption>"##;
    let files = font_fixture(
        "urn:uuid:123e4567-e89b-12d3-a456-426614174000",
        encryption,
        "",
        &[("META-INF/rights.xml", b"<rights/>".to_vec())],
    );
    assert!(open_files_err(&files).is_drm());
}

#[test]
fn encryption_rejects_malformed() {
    let uuid = "urn:uuid:123e4567-e89b-12d3-a456-426614174000";
    let idpf = |uri: &str| {
        format!(
            r##"<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="{uri}"/></CipherData></EncryptedData></encryption>"##
        )
    };
    let cases: Vec<(&str, &str, String)> = vec![
        ("invalid xml", uuid, "<encryption><EncryptedData>".into()),
        ("traversal", uuid, idpf("../outside.ttf")),
        ("absolute", uuid, idpf("/OPS/second.xhtml")),
        ("remote", uuid, idpf("https://example.invalid/font.ttf")),
        ("missing resource", uuid, idpf("OPS/missing.ttf")),
        (
            "missing uri",
            uuid,
            r##"<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference/></CipherData></EncryptedData></encryption>"##.into(),
        ),
        (
            "deep nesting",
            uuid,
            format!("<encryption>{}{}</encryption>", "<x>".repeat(300), "</x>".repeat(300)),
        ),
        ("missing unique identifier", "", idpf("OPS/second.xhtml")),
        (
            "invalid adobe uuid",
            "not-a-uuid",
            r##"<encryption><EncryptedData><EncryptionMethod Algorithm="http://ns.adobe.com/pdf/enc#RC"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData></encryption>"##.into(),
        ),
        (
            "unknown method with valid method",
            uuid,
            r##"<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2016/lcp"/><CipherData><CipherReference URI="OPS/second.xhtml"/></CipherData></EncryptedData></encryption>"##.into(),
        ),
    ];
    for (name, identifier, encryption) in cases {
        let mut metadata = String::from("<dc:title>书</dc:title><dc:language>zh</dc:language>");
        if !identifier.is_empty() {
            metadata.push_str(&format!(r##"<dc:identifier id="bookid">{identifier}</dc:identifier>"##));
        }
        let mut files = fixture();
        with_opf(
            &mut files,
            &metadata,
            &format!("{CH1}{CH2}"),
            r##"<itemref idref="one"/><itemref idref="two"/>"##,
            "",
        );
        files.set("META-INF/encryption.xml", &encryption);
        let err = open_files_err(&files);
        if name == "unknown method with valid method" {
            assert!(err.is_drm(), "expected DRM, got {err}");
        }
    }
}

/// Go test uses goregular.TTF and sfnt.Parse; here a synthetic SFNT-shaped
/// blob stands in (only the bytes and the header check matter).
#[test]
fn idpf_obfuscated_font_deobfuscates_to_valid_sfnt() {
    let identifier = "urn:uuid:font-stage1-stage4-link";
    let key = sha1(strip_whitespace(identifier).as_bytes());
    let mut plain = vec![0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x00, 0x10, 0x00, 0x00, 0x00, 0x00];
    plain.extend((0..8000u32).map(|i| (i.wrapping_mul(31) % 251) as u8));
    let encryption = r##"<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><enc:CipherData><enc:CipherReference URI="OPS/fonts/book.ttf"/></enc:CipherData></enc:EncryptedData></encryption>"##;
    let files = font_fixture(
        identifier,
        encryption,
        r##"<item id="font" href="fonts/book.ttf" media-type="font/ttf"/>"##,
        &[("OPS/fonts/book.ttf", xor_prefix(&plain, &key, IDPF_XOR_BYTES))],
    );
    let book = open_files(&files);
    let (got, media) = book.resource("OPS/fonts/book.ttf").unwrap();
    assert_eq!(media, "font/ttf");
    assert_eq!(got, plain, "obfuscated font was not restored to its plaintext bytes");
    assert_eq!(&got[..4], &[0x00, 0x01, 0x00, 0x00], "sfnt version header");
}

#[test]
fn copy_media_deobfuscates_prefix() {
    let identifier = "urn:uuid:123e4567-e89b-12d3-a456-426614174000";
    let key = sha1(strip_whitespace(identifier).as_bytes());
    let plain = "audio-bytes-".repeat(200).into_bytes();
    let encryption = r##"<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/a.mp3"/></CipherData></EncryptedData></encryption>"##;
    let files = font_fixture(
        identifier,
        encryption,
        r##"<item id="aud" href="a.mp3" media-type="audio/mpeg"/>"##,
        &[("OPS/a.mp3", xor_prefix(&plain, &key, IDPF_XOR_BYTES))],
    );
    let book = open_files(&files);
    let mut out = Vec::new();
    assert_eq!(book.copy_media("OPS/a.mp3", &mut out).unwrap(), "audio/mpeg");
    assert_eq!(out, plain);
}

// ---- rendition_test.go ------------------------------------------------------

#[test]
fn rendition_global_and_item_overrides() {
    let mut files = fixture();
    files.set(
        "OPS/content.opf",
        [
            r##"<package xmlns:dc="http://purl.org/dc/elements/1.1/" unique-identifier="bookid">"##,
            r##"<metadata><dc:title>版式</dc:title><dc:language>zh</dc:language>"##,
            r##"<meta property="rendition:layout">reflowable</meta>"##,
            r##"<meta property="rendition:orientation">portrait</meta>"##,
            r##"<meta property="rendition:spread">landscape</meta>"##,
            r##"<meta property="rendition:flow">scrolled-doc</meta>"##,
            r##"<meta property="rendition:viewport">width=600, height=800</meta></metadata>"##,
            r##"<manifest><item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>"##,
            r##"<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/></manifest>"##,
            r##"<spine page-progression-direction="rtl">"##,
            r##"<itemref idref="one" properties="page-spread-left rendition:layout-pre-paginated rendition:orientation-landscape rendition:spread-both rendition:flow-paginated"/>"##,
            r##"<itemref idref="two" properties="page-spread-center"/></spine></package>"##,
        ]
        .concat(),
    );
    let book = open_files(&files);
    let r = &book.rendition;
    assert_eq!(
        (
            r.layout.as_str(),
            r.orientation.as_str(),
            r.spread.as_str(),
            r.flow.as_str(),
            r.viewport.as_str(),
            r.page_progression_direction.as_str()
        ),
        ("reflowable", "portrait", "landscape", "scrolled-doc", "width=600, height=800", "rtl")
    );
    assert_eq!(book.spine_items.len(), 2);
    let first = &book.spine_items[0];
    assert_eq!(
        (
            first.layout.as_str(),
            first.orientation.as_str(),
            first.spread.as_str(),
            first.flow.as_str(),
            first.page_spread.as_str(),
            first.viewport.as_str()
        ),
        ("pre-paginated", "landscape", "both", "paginated", "left", "width=600, height=800")
    );
    let second = &book.spine_items[1];
    assert_eq!(
        (
            second.layout.as_str(),
            second.orientation.as_str(),
            second.spread.as_str(),
            second.flow.as_str(),
            second.page_spread.as_str()
        ),
        ("reflowable", "portrait", "landscape", "scrolled-doc", "center")
    );
}

#[test]
fn effective_layout_and_spread() {
    let mut files = fixture();
    files.set(
        "OPS/content.opf",
        [
            r##"<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata>"##,
            r##"<dc:title>有效版式</dc:title><dc:language>zh</dc:language>"##,
            r##"<meta property="rendition:layout">pre-paginated</meta>"##,
            r##"<meta property="rendition:spread">landscape</meta></metadata>"##,
            "<manifest>",
            r##"<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>"##,
            r##"<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>"##,
            r##"<item id="three" href="third.xhtml" media-type="application/xhtml+xml"/>"##,
            "</manifest>",
            "<spine>",
            r##"<itemref idref="one"/>"##,
            r##"<itemref idref="two" properties="rendition:layout-reflowable rendition:spread-none"/>"##,
            r##"<itemref idref="three" properties="rendition:spread-both"/>"##,
            "</spine></package>",
        ]
        .concat(),
    );
    files.set("OPS/third.xhtml", "<html><body><p>third</p></body></html>");
    let book = open_files(&files);
    assert_eq!(book.spine_items.len(), 3);
    // Item without override inherits global pre-paginated and landscape.
    assert_eq!(book.spine_items[0].effective_layout(), "pre-paginated");
    assert_eq!(book.spine_items[0].effective_spread(), "landscape");
    // Itemref reflowable overrides global pre-paginated.
    assert_eq!(book.spine_items[1].effective_layout(), "reflowable");
    assert_eq!(book.spine_items[1].effective_spread(), "none");
    assert_eq!(book.spine_items[2].effective_layout(), "pre-paginated");
    assert_eq!(book.spine_items[2].effective_spread(), "both");

    // Missing global layout defaults to reflowable; missing spread to auto.
    let mut files2 = fixture();
    files2.set(
        "OPS/content.opf",
        [
            r##"<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata>"##,
            r##"<dc:title>默认版式</dc:title><dc:language>zh</dc:language></metadata>"##,
            r##"<manifest><item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/></manifest>"##,
            r##"<spine><itemref idref="one"/></spine></package>"##,
        ]
        .concat(),
    );
    let book2 = open_files(&files2);
    assert_eq!(book2.spine_items[0].effective_layout(), "reflowable");
    assert_eq!(book2.spine_items[0].effective_spread(), "auto");
}

#[test]
fn rendition_name_content_meta() {
    let mut files = fixture();
    files.set(
        "OPS/content.opf",
        [
            r##"<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata>"##,
            r##"<dc:title>版式</dc:title><dc:language>zh</dc:language>"##,
            r##"<meta name="rendition:layout" content="pre-paginated"/>"##,
            r##"<meta name="rendition:spread" content="both"/>"##,
            r##"<meta property="rendition:unknown">ignored</meta>"##,
            r##"</metadata><manifest><item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/></manifest>"##,
            r##"<spine><itemref idref="one" properties="rendition:layout- page-spread-middle unknown-property"/></spine></package>"##,
        ]
        .concat(),
    );
    let book = open_files(&files);
    assert_eq!(book.rendition.layout, "pre-paginated");
    assert_eq!(book.rendition.spread, "both");
    assert_eq!(book.spine_items[0].layout, "pre-paginated");
    assert_eq!(book.spine_items[0].page_spread, "");
    assert_eq!(book.rendition.page_progression_direction, "");
}

// ---- rootfile_test.go -------------------------------------------------------

#[test]
fn multiple_rootfiles_picks_first_package() {
    // skips non-package and later package rootfiles
    {
        let mut files = fixture();
        files.set(
            "META-INF/container.xml",
            [
                "<container><rootfiles>",
                r##"<rootfile full-path="OPS/notes.txt" media-type="text/plain"/>"##,
                r##"<rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/>"##,
                r##"<rootfile full-path="OPS/missing.opf" media-type="application/oebps-package+xml"/>"##,
                "</rootfiles></container>",
            ]
            .concat(),
        );
        files.set("OPS/notes.txt", "ignored");
        assert_eq!(open_files(&files).title, "测试 & 阅读");
    }
    // first package rootfile wins
    {
        let mut files = fixture();
        files.set(
            "META-INF/container.xml",
            [
                "<container><rootfiles>",
                r##"<rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/>"##,
                r##"<rootfile full-path="OPS/other.opf" media-type="application/oebps-package+xml"/>"##,
                "</rootfiles></container>",
            ]
            .concat(),
        );
        files.set(
            "OPS/other.opf",
            [
                r##"<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:title>第二本</dc:title></metadata>"##,
                r##"<manifest><item id="one" href="second.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="one"/></spine></package>"##,
            ]
            .concat(),
        );
        assert_eq!(open_files(&files).title, "测试 & 阅读");
    }
}

#[test]
fn container_rejects_malformed() {
    let cases = [
        ("no package rootfile", r##"<container><rootfiles><rootfile full-path="OPS/content.opf" media-type="text/plain"/></rootfiles></container>"##.to_string()),
        ("traversal", r##"<container><rootfiles><rootfile full-path="../evil.opf" media-type="application/oebps-package+xml"/></rootfiles></container>"##.to_string()),
        ("absolute", r##"<container><rootfiles><rootfile full-path="/OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>"##.to_string()),
        ("backslash", r##"<container><rootfiles><rootfile full-path="OPS\content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>"##.to_string()),
        ("malformed xml", "<container><rootfiles>".to_string()),
        ("deep nesting", format!("<container>{}{}</container>", "<x>".repeat(300), "</x>".repeat(300))),
    ];
    for (name, container) in cases {
        let mut files = fixture();
        files.set("META-INF/container.xml", &container);
        assert!(
            Publication::open_bytes(archive(&files)).is_err(),
            "expected error: {name}"
        );
    }
}

// ---- smil_test.go / smil_fuzz_test.go ---------------------------------------

#[test]
fn parse_clock_value_table() {
    let ms = Duration::from_millis;
    let sec = Duration::from_secs;
    let valid: Vec<(&str, Duration)> = vec![
        ("0:00:00.000", Duration::ZERO),
        ("00:00:01.500", ms(1500)),
        ("01:02:03.250", sec(3600) + sec(120) + ms(3250)),
        ("01:30", sec(90)),
        ("90:00", sec(90 * 60)),
        ("2s", sec(2)),
        ("1.5s", ms(1500)),
        ("500ms", ms(500)),
        ("2min", sec(120)),
        ("1.5min", sec(90)),
        ("2h", sec(7200)),
        ("3", sec(3)),
        ("3.5", ms(3500)),
        (" 250ms ", ms(250)),
    ];
    for (raw, want) in valid {
        assert_eq!(parse_clock_value(raw).unwrap(), want, "ParseClockValue({raw:?})");
    }
    let invalid = [
        "", "abc", "-1s", "1:60", "00:60", "1:02:60", "1:02:03:04", "1:2:", ":30", "1:s", ".",
        "1..2s", "1h30", "2m", "1msx", "1e3s", "NaN", "10:99", "00:99:00", "00:00:99",
    ];
    for raw in invalid {
        assert!(parse_clock_value(raw).is_err(), "ParseClockValue({raw:?}) want error");
    }
}

fn smil_fixture_files(smil: &str) -> Files {
    let mut files = fixture();
    with_opf(
        &mut files,
        r##"<dc:title>SMIL 测试</dc:title><dc:language>zh</dc:language><meta property="media:active-class">-epub-media-overlay-active</meta>"##,
        &[
            r##"<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml" media-overlay="ov"/>"##,
            CH2,
            r##"<item id="ov" href="overlay.smil" media-type="application/smil+xml"/>"##,
            r##"<item id="audio" href="audio/tone.wav" media-type="audio/wav"/>"##,
            r##"<item id="textimg" href="pic.png" media-type="image/png"/>"##,
        ]
        .concat(),
        r##"<itemref idref="one"/><itemref idref="two"/>"##,
        "",
    );
    files.set("OPS/overlay.smil", smil);
    files.set("OPS/audio/tone.wav", "RIFF....WAVE");
    files.set("OPS/pic.png", "png");
    files.set(
        "OPS/chapters/第一章.xhtml",
        r##"<html><body><h1 id="top">标题</h1><p id="p1">第一段</p><p id="p2">第二段</p></body></html>"##,
    );
    files.set("OPS/second.xhtml", "<html><body><p>第二</p></body></html>");
    files
}

#[test]
fn parse_smil_nested_sequence_and_clips() {
    let smil = r##"<smil xmlns="http://www.w3.org/ns/SMIL" xmlns:epub="http://www.idpf.org/2007/ops" version="3.0">
  <body>
    <seq epub:textref="chapters/第一章.xhtml">
      <par><text src="#p1"/><audio src="audio/tone.wav" clipBegin="0:00:00.000" clipEnd="0:00:01.250"/></par>
      <seq>
        <par><text src="chapters/第一章.xhtml#p2"/><audio src="audio/tone.wav" clipBegin="1.5s" clipEnd="2500ms"/></par>
      </seq>
    </seq>
  </body>
</smil>"##;
    let book = open_files(&smil_fixture_files(smil));
    let overlay = book.media_overlay_for_spine(0).unwrap().expect("missing overlay for spine 0");
    assert_eq!(overlay.active_class, "-epub-media-overlay-active");
    assert_eq!(overlay.smil_path, "OPS/overlay.smil");
    assert_eq!(overlay.document.version, "3.0");
    assert_eq!(overlay.pars.len(), 2, "pars = {:?}", overlay.pars);
    let (p0, p1) = (&overlay.pars[0], &overlay.pars[1]);
    assert_eq!(p0.text_path, "OPS/chapters/第一章.xhtml");
    assert_eq!(p0.fragment, "p1");
    assert_eq!(p0.audio_path, "OPS/audio/tone.wav");
    assert_eq!(p0.audio_media_type, "audio/wav");
    assert!(p0.has_clip_begin && p0.clip_begin == Duration::ZERO);
    assert!(p0.has_clip_end && p0.clip_end == Duration::from_millis(1250));
    assert_eq!(p1.fragment, "p2");
    assert_eq!(p1.clip_begin, Duration::from_millis(1500));
    assert_eq!(p1.clip_end, Duration::from_millis(2500));
    assert_eq!(overlay.document.duration, Duration::from_millis(2500));
    assert_eq!(book.media_overlay_for_spine(1).unwrap(), None);
    // cached second call returns the same overlay
    assert_eq!(book.media_overlay_for_spine(0).unwrap().unwrap(), overlay);
    assert!(book.media_overlay_for_spine(2).is_err());
}

#[test]
fn parse_smil_clips_without_end_and_text_only() {
    let smil = r##"<smil version="3.0"><body><seq epub:textref="chapters/第一章.xhtml">
	<par><text src="chapters/第一章.xhtml#p1"/><audio src="audio/tone.wav" clipBegin="500ms"/></par>
	<par><text src="chapters/第一章.xhtml#p2"/></par>
	</seq></body></smil>"##;
    let book = open_files(&smil_fixture_files(smil));
    let overlay = book.media_overlay_for_spine(0).unwrap().unwrap();
    assert_eq!(overlay.pars.len(), 2);
    let p = &overlay.pars[0];
    assert!(p.has_clip_begin && p.clip_begin == Duration::from_millis(500) && !p.has_clip_end);
    let p = &overlay.pars[1];
    assert!(p.audio_path.is_empty() && p.fragment == "p2" && p.text_path == "OPS/chapters/第一章.xhtml");
}

#[test]
fn parse_smil_rejects_malformed_and_unsafe() {
    let tref = r##"<seq epub:textref="chapters/第一章.xhtml">"##;
    let too_deep = format!(
        r##"<smil version="3.0"><body>{}<par><text src="chapters/第一章.xhtml#p1"/><audio src="audio/tone.wav"/></par>{}</body></smil>"##,
        "<seq>".repeat(100),
        "</seq>".repeat(100)
    );
    let cases: Vec<(&str, String)> = vec![
        ("invalid xml", "<smil><body>".into()),
        ("missing root", "<html><body></body></html>".into()),
        ("missing text src", r##"<smil><body><par><text/><audio src="audio/tone.wav"/></par></body></smil>"##.into()),
        ("missing audio src", r##"<smil><body><par><text src="chapters/第一章.xhtml#p1"/><audio/></par></body></smil>"##.into()),
        ("bad clock begin", format!(r##"<smil><body>{tref}<par><text src="#p1"/><audio src="audio/tone.wav" clipBegin="1:99"/></par></seq></body></smil>"##)),
        ("clip end before begin", format!(r##"<smil><body>{tref}<par><text src="#p1"/><audio src="audio/tone.wav" clipBegin="2s" clipEnd="1s"/></par></seq></body></smil>"##)),
        ("external audio", format!(r##"<smil><body>{tref}<par><text src="#p1"/><audio src="https://example.com/a.wav"/></par></seq></body></smil>"##)),
        ("unmanifested audio", format!(r##"<smil><body>{tref}<par><text src="#p1"/><audio src="audio/missing.wav"/></par></seq></body></smil>"##)),
        ("non audio resource", format!(r##"<smil><body>{tref}<par><text src="#p1"/><audio src="pic.png"/></par></seq></body></smil>"##)),
        ("escape path", format!(r##"<smil><body>{tref}<par><text src="#p1"/><audio src="../../secret.wav"/></par></seq></body></smil>"##)),
        ("text not manifest", r##"<smil><body><seq epub:textref="missing.xhtml"><par><text src="#p1"/><audio src="audio/tone.wav"/></par></seq></body></smil>"##.into()),
        ("text non html", r##"<smil><body><seq epub:textref="pic.png"><par><text src="#p1"/><audio src="audio/tone.wav"/></par></seq></body></smil>"##.into()),
        ("too deep", too_deep),
    ];
    for (name, smil) in cases {
        let Ok(book) = Publication::open_bytes(archive(&smil_fixture_files(&smil))) else {
            continue; // open-time rejection is also acceptable
        };
        assert!(
            book.media_overlay_for_spine(0).is_err(),
            "ParseSMIL accepted {name}"
        );
    }
}

#[test]
fn fuzz_smil_seeds() {
    let pubn = Publication::with_media(&[
        ("ch.xhtml", "application/xhtml+xml"),
        ("a.wav", "audio/wav"),
        ("pic.png", "image/png"),
    ]);
    let seeds: Vec<&[u8]> = vec![
        br##"<smil version="3.0"><body><seq epub:textref="ch.xhtml"><par><text src="#p1"/><audio src="a.wav" clipBegin="0:00:00.000" clipEnd="1.5s"/></par></seq></body></smil>"##,
        br##"<smil><body><seq><par><text src="ch.xhtml#p1"/><audio src="a.wav" clipBegin="500ms"/></par><seq><par><text src="ch.xhtml#p2"/><audio src="a.wav"/></par></seq></seq></body></smil>"##,
        br##"<smil><body><par><text src="https://example.com/x"/><audio src="../../x.wav" clipBegin="bad"/></par></body></smil>"##,
        b"",
        b"<<<>>>",
    ];
    let results: Vec<bool> = seeds
        .iter()
        .map(|s| parse_smil(s, "overlay.smil", &pubn).is_ok())
        .collect();
    // Seed 0 resolves "#p1" through the seq textref and is valid; seed 1 has
    // no textref but explicit paths and is valid; the rest are rejected.
    assert_eq!(results, vec![true, true, false, false, false]);
}

// ---- spine_test.go ----------------------------------------------------------

#[test]
fn spine_linear_no_and_properties() {
    let mut files = fixture();
    with_opf(
        &mut files,
        "<dc:title>书</dc:title><dc:language>zh</dc:language>",
        &format!("{CH1}{CH2}"),
        r##"<itemref idref="one" linear="no" properties="foo bar"/><itemref idref="two" linear="yes"/><itemref idref="one" linear="NO"/>"##,
        "",
    );
    let book = open_files(&files);
    assert_eq!(book.spine.len(), 3);
    assert_eq!(book.spine_items.len(), 3);
    assert!(!book.spine_items[0].linear && book.spine_items[1].linear && !book.spine_items[2].linear);
    assert_eq!(book.spine_items[0].properties.join(","), "foo,bar");
    assert_eq!(book.spine_items[0].path, "OPS/chapters/第一章.xhtml");
    assert_eq!(book.spine_items[0].media_type, "application/xhtml+xml");
    // CFI package steps
    assert_eq!(book.spine_items[0].spine_step, 6);
    assert_eq!(book.spine_items[1].item_ref_step, 4);
}

#[test]
fn spine_fallback_and_svg() {
    let mut files = fixture();
    with_opf(
        &mut files,
        "<dc:title>书</dc:title><dc:language>zh</dc:language>",
        &[
            r##"<item id="dtb" href="legacy.dtb" media-type="application/x-dtbook+xml" fallback="mid"/>"##,
            r##"<item id="mid" href="legacy2.html" media-type="text/x-oeb1-document" fallback="xhtml"/>"##,
            r##"<item id="xhtml" href="chapter.xhtml" media-type="application/xhtml+xml"/>"##,
            r##"<item id="svg" href="page.svg" media-type="image/svg+xml"/>"##,
        ]
        .concat(),
        r##"<itemref idref="dtb"/><itemref idref="svg"/>"##,
        "",
    );
    files.set("OPS/legacy.dtb", "<dtb/>");
    files.set("OPS/legacy2.html", "<html/>");
    files.set("OPS/chapter.xhtml", "<html><body><p>回退章节</p></body></html>");
    files.set("OPS/page.svg", r##"<svg xmlns="http://www.w3.org/2000/svg"/>"##);
    let book = open_files(&files);
    assert_eq!(book.spine, vec!["OPS/chapter.xhtml", "OPS/page.svg"]);
    assert_eq!(book.spine_items[0].media_type, "application/xhtml+xml");
    assert_eq!(book.spine_items[1].media_type, "image/svg+xml");
    let (data, media) = book.resource("OPS/page.svg").unwrap();
    assert_eq!(media, "image/svg+xml");
    assert!(String::from_utf8(data).unwrap().contains("<svg"));
}

#[test]
fn spine_rejects_bad_fallbacks() {
    // cycle
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            "<dc:title>书</dc:title><dc:language>zh</dc:language>",
            &[
                r##"<item id="a" href="a.dtb" media-type="application/x-dtbook+xml" fallback="b"/>"##,
                r##"<item id="b" href="b.dtb" media-type="application/x-dtbook+xml" fallback="a"/>"##,
            ]
            .concat(),
            r##"<itemref idref="a"/>"##,
            "",
        );
        files.set("OPS/a.dtb", "<dtb/>");
        files.set("OPS/b.dtb", "<dtb/>");
        let err = open_files_err(&files);
        assert!(err.to_string().contains("cycle"), "unexpected error: {err}");
    }
    // too deep
    {
        let mut files = fixture();
        let mut manifest = String::new();
        const CHAIN: usize = 24;
        for i in 0..CHAIN {
            manifest.push_str(&format!(
                r##"<item id="f{i}" href="f{i}.dtb" media-type="application/x-dtbook+xml" fallback="f{}"/>"##,
                i + 1
            ));
            files.set(&format!("OPS/f{i}.dtb"), "<dtb/>");
        }
        manifest.push_str(&format!(
            r##"<item id="f{CHAIN}" href="chapter.xhtml" media-type="application/xhtml+xml"/>"##
        ));
        files.set("OPS/chapter.xhtml", "<html/>");
        with_opf(
            &mut files,
            "<dc:title>书</dc:title><dc:language>zh</dc:language>",
            &manifest,
            r##"<itemref idref="f0"/>"##,
            "",
        );
        let err = open_files_err(&files);
        assert!(err.to_string().contains("deep"), "unexpected error: {err}");
    }
    // missing fallback target
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            "<dc:title>书</dc:title><dc:language>zh</dc:language>",
            r##"<item id="a" href="a.dtb" media-type="application/x-dtbook+xml" fallback="missing"/>"##,
            r##"<itemref idref="a"/>"##,
            "",
        );
        files.set("OPS/a.dtb", "<dtb/>");
        let err = open_files_err(&files);
        assert!(err.to_string().contains("fallback"), "unexpected error: {err}");
    }
    // unsupported spine media without fallback
    {
        let mut files = fixture();
        with_opf(
            &mut files,
            "<dc:title>书</dc:title><dc:language>zh</dc:language>",
            r##"<item id="img" href="cover.png" media-type="image/png"/>"##,
            r##"<itemref idref="img"/>"##,
            "",
        );
        files.set("OPS/cover.png", "png");
        open_files_err(&files);
    }
}
