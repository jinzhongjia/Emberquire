use std::cmp::Ordering;
use std::rc::Rc;

use markup5ever_rcdom::{Handle, NodeData};

use super::*;

fn content(c: &Cfi) -> &Path {
    c.path
        .indirection
        .as_ref()
        .and_then(|i| i.path.as_deref())
        .expect("content path")
}

// ---- cfi_test.go ----

#[test]
fn parse_and_serialize_spec_examples() {
    let cases = [
        "epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/3:10)",
        "epubcfi(/6/14[chap05ref]!/4[body01]/10/2/1:3[2^[1^]])",
        "epubcfi(/6/4!/4/10/2/1:3[Ф-\"spa ce\"-99%-aa^[bb^]^^])",
        "epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/1:0)",
        "epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/16[svgimg])",
        "epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2/1:3[xx,y])",
        "epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2/1:3[,y])",
        "epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2/1:3[yyy;s=b])",
        "epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2[;s=b])",
        "epubcfi(/6/4!/4/2/1~23.5@10:97.6)",
        "epubcfi(/6/4!/4/2/1~0.5)",
        "epubcfi(/6/4!/4/2/1@0:100)",
        "epubcfi(/6/4[chap01ref]!/4[body01]/10[para05],/2/1:1,/3:4)",
        "epubcfi(/6/4!/4/10,/2/1:1,/3:4)",
        "epubcfi(/6/4!/4/10,,/3:4)",
        "epubcfi(/6/2!/4/2/1:0[pre,post;s=b;vnd.magic=a,b])",
    ];
    for input in cases {
        let cfi = parse(input).unwrap_or_else(|e| panic!("parse({input:?}): {e}"));
        assert_eq!(cfi.to_string(), input, "roundtrip {input:?}");
        let again = parse(&cfi.to_string()).expect("reparse");
        assert_eq!(compare(&cfi, &again), Ordering::Equal, "{input:?}");
    }
}

#[test]
fn parse_invalid() {
    let cases = [
        "",
        "epubcfi()",
        "epubcfi(/6/2",
        "epubcfi(6/2)",
        "epubcfi(/06/2)",
        "epubcfi(/6/2:01)",
        "epubcfi(/6/2:1.0)",
        "epubcfi(/6/2~1.50)",
        "epubcfi(/6/2@101:0)",
        "epubcfi(/6/2@0:101)",
        "epubcfi(/6/2@5)",
        "epubcfi(/6/2[unclosed)",
        "epubcfi(/6/2[bad^q])",
        "epubcfi(/6/2[un^])",
        "epubcfi(/6/2[un,escaped,too,many])",
        "epubcfi(/6/2!)",
        "epubcfi(/6/2!x)",
        "epubcfi(/6/2,)",
        "epubcfi(/6/2,/1,)",
        "epubcfi(/6/2,,)",
        "epubcfi(/6/2 extra)",
        "epubcfi(/6/2[](x))",
        "epubcfi(/6/2[;=x])",
    ];
    for input in cases {
        assert!(parse(input).is_err(), "parse({input:?}) succeeded, want error");
    }
}

#[test]
fn parse_structure() {
    let cfi =
        must_parse("epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2/1:3[xx,y;s=b;vnd.x=1,2])");
    assert!(!cfi.range);
    assert!(cfi.path.steps.len() == 2 && cfi.path.steps[1].index == 4);
    assert_eq!(cfi.path.steps[1].id(), "chap01ref");
    let c = content(&cfi);
    assert_eq!(c.steps.len(), 4);
    let off = c.offset.as_ref().expect("offset");
    assert_eq!(off.char, Some(3));
    let a = off.assertion.as_ref().expect("assertion");
    assert_eq!(a.text, vec!["xx".to_string(), "y".to_string()]);
    assert_eq!(a.side_bias(), "b");
    assert_eq!(a.params.len(), 2);
    assert_eq!(a.params[1].name, "vnd.x");
    assert_eq!(a.params[1].values.join(","), "1,2");
}

#[test]
fn range_resolution() {
    let cfi = must_parse("epubcfi(/6/4!/4/10,/2/1:1,/3:4)");
    assert!(cfi.range);
    assert_eq!(cfi.start_location().to_string(), "/6/4!/4/10/2/1:1");
    assert_eq!(cfi.end_location().to_string(), "/6/4!/4/10/3:4");
    let empty_start = must_parse("epubcfi(/6/4!/4/10,,/3:4)");
    assert_eq!(empty_start.start_location().to_string(), "/6/4!/4/10");
    let temporal = must_parse("epubcfi(/6/4!/4/2,/1~1.5,/1~2.5)");
    assert_eq!(temporal.start_location().to_string(), "/6/4!/4/2/1~1.5");
}

#[test]
fn temporal_spatial_parsing() {
    let cfi = must_parse("epubcfi(/6/4!/4/2/1~23.5@10:97.6)");
    let off = content(&cfi).offset.as_ref().expect("offset");
    assert_eq!(off.temporal, Some(23.5));
    let sp = off.spatial.expect("spatial");
    assert!(sp.x == 10.0 && sp.y == 97.6);
    assert_eq!(off.to_string(), "~23.5@10:97.6");
}

#[test]
fn compare_ordering() {
    let ordered = [
        "epubcfi(/6/2!/4/2/1:0)",
        "epubcfi(/6/2!/4/2/1:3)",
        "epubcfi(/6/2!/4/2/1:10)",
        "epubcfi(/6/2!/4/2/2)",
        "epubcfi(/6/2!/4/2/2:0)",
        "epubcfi(/6/2!/4/2/2~1.5)",
        "epubcfi(/6/2!/4/2/2@20:10)",
        "epubcfi(/6/2!/4/2/2@10:20)",
        "epubcfi(/6/2!/4/2/2@20:20)",
        "epubcfi(/6/2!/4/4/1:0)",
        "epubcfi(/6/4!/4/2/1:0)",
        "epubcfi(/6/4!/4/10/1:0)",
        "epubcfi(/6/4!/6/1:0)",
    ];
    for w in ordered.windows(2) {
        let (a, b) = (must_parse(w[0]), must_parse(w[1]));
        assert_eq!(compare(&a, &b), Ordering::Less, "expected {} < {}", w[0], w[1]);
        assert_eq!(compare(&b, &a), Ordering::Greater, "expected {} > {}", w[1], w[0]);
    }
    let a = must_parse("epubcfi(/6/4[one]!/4[body01]/10[para05]/1:2[pre,post;s=b])");
    let b = must_parse("epubcfi(/6/4[other]!/4[body01]/10[para05]/1:2[;s=a])");
    assert_eq!(compare(&a, &b), Ordering::Equal);
    let r = must_parse("epubcfi(/6/4!/4/10,/2/1:1,/3:4)");
    let p = must_parse("epubcfi(/6/4!/4/10/2/1:1)");
    assert_eq!(compare(&r, &p), Ordering::Greater);
    let r2 = must_parse("epubcfi(/6/4!/4/10,/2/1:1,/3:5)");
    assert_eq!(compare(&r, &r2), Ordering::Less);
}

#[test]
fn utf16_helpers() {
    let s = "a😀中";
    assert_eq!(utf16_len(s), 4);
    for (u16, want) in [(0, 0), (1, 1), (2, 1), (3, 2), (4, 3)] {
        assert_eq!(rune_index_at_utf16(s, u16), (want, true), "u16={u16}");
    }
    assert_eq!(utf16_offset_at_rune(s, 2), 3);
    assert!(!rune_index_at_utf16(s, 5).1);
}

#[test]
fn escape_roundtrip() {
    let value = "a^b[c]d(e)f,g;h=i";
    let a = Assertion {
        text: vec![value.to_string(), "post^".to_string()],
        params: vec![Param {
            name: "vnd.x".to_string(),
            values: vec!["1,2".to_string(), "3;4".to_string()],
        }],
    };
    let raw = a.to_string();
    assert!(!(raw.contains('[') && !raw.contains("^[")), "{raw:?}");
    let got = parse(&format!("epubcfi(/2/1:0[{raw}])")).expect("parse escaped");
    let a2 = got.path.offset.as_ref().and_then(|o| o.assertion.as_ref()).expect("assertion");
    assert_eq!(a2.text[0], value);
    assert_eq!(a2.text[1], "post^");
    assert_eq!(a2.params[0].values[0], "1,2");
    assert_eq!(a2.params[0].values[1], "3;4");
}

// ---- fuzz_test.go (seed corpus) ----

#[test]
fn fuzz_parse_cfi_seeds() {
    let seeds = [
        "epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/3:10)",
        "epubcfi(/6/4!/4/10,/2/1:1,/3:4)",
        "epubcfi(/6/4!/4/2/1:3[Ф-aa^[bb^]^^;s=b])",
        "epubcfi(/6/4!/4/2/1:0~23.5@10:97.6)",
        "epubcfi(/6/4!~1.5@50:50)",
        "epubcfi(/)",
        "epubcfi(/6/2[])",
    ];
    for input in seeds {
        let Ok(cfi) = parse(input) else { continue };
        let out = cfi.to_string();
        let again = parse(&out).unwrap_or_else(|e| panic!("did not reparse {input:?} -> {out:?}: {e}"));
        assert_eq!(again.to_string(), out, "unstable serialization for {input:?}");
        assert_eq!(compare(&cfi, &again), Ordering::Equal);
    }
}

// ---- dom_test.go ----

const SAMPLE_PACKAGE: &str = r#"<?xml version="1.0"?>
<package version="3.0" xmlns="http://www.idpf.org/2007/opf" unique-identifier="bookid">
  <metadata><dc:title>Title</dc:title></metadata>
  <manifest>
    <item id="chapter01" href="chapter01.xhtml" media-type="application/xhtml+xml"/>
    <item id="chapter02" href="chapter02.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine>
    <itemref id="chap01ref" idref="chapter01"/>
    <itemref idref="chapter02"/>
  </spine>
</package>"#;

#[test]
fn parse_package_xml_spine_path() {
    let pkg = parse_package_xml(SAMPLE_PACKAGE.as_bytes()).expect("parse");
    assert_eq!(pkg.spine_step, 6);
    assert_eq!(pkg.refs.len(), 2);
    assert_eq!(
        pkg.refs[0],
        PackageRef { step: 2, id: "chap01ref".into(), idref: "chapter01".into() }
    );
    assert_eq!(
        pkg.refs[1],
        PackageRef { step: 4, id: String::new(), idref: "chapter02".into() }
    );
    assert_eq!(pkg.spine_path(0).expect("p0").to_string(), "/6/2[chap01ref]");
    assert_eq!(pkg.spine_path(1).expect("p1").to_string(), "/6/4");
    assert!(pkg.spine_path(2).is_err());
    assert!(parse_package_xml(b"<package/>").is_err());
}

fn walk(n: &Handle, f: &mut impl FnMut(&Handle)) {
    f(n);
    let kids: Vec<Handle> = n.children.borrow().clone();
    for c in &kids {
        walk(c, f);
    }
}

fn is_text(n: &Handle) -> bool {
    matches!(n.data, NodeData::Text { .. })
}

fn node_label(n: &Handle) -> String {
    tag_name(n).or_else(|| text_data(n)).unwrap_or_default()
}

#[test]
fn node_path_resolve_roundtrip() {
    let src = "<?xml version=\"1.0\"?>\n<html xmlns=\"http://www.w3.org/1999/xhtml\"><head><title>T</title></head><body id=\"body01\">\n  <h1>Heading</h1>\n  <p id=\"para05\">xxx<em>yyy</em>0123456789</p>\n  <p>Hello 😀 world<!-- comment -->!</p>\n  <div>tail<span>nested</span>end</div>\n</body></html>";
    let doc = parse_html(src);
    let mut text_nodes = Vec::new();
    let mut elems = Vec::new();
    walk(&doc, &mut |n| {
        if is_text(n) {
            text_nodes.push(n.clone());
        }
        if is_element(n) {
            elems.push(n.clone());
        }
    });
    assert!(!text_nodes.is_empty() && !elems.is_empty());
    for node in elems.iter().chain(text_nodes.iter()) {
        let mut offsets = vec![0i64];
        if is_text(node) {
            let l = utf16_len(&text_data(node).unwrap_or_default());
            offsets = vec![0, l];
            if l > 1 {
                offsets.extend([1, l / 2, l - 1]);
            }
        }
        for off in offsets {
            let label = node_label(node);
            let p = node_path(&doc, node, off).unwrap_or_else(|e| panic!("node_path({label},{off}): {e}"));
            let (loc, corrected) = resolve_point(&doc, &p)
                .unwrap_or_else(|e| panic!("resolve_point({p}) for {label}/{off}: {e}"));
            if is_text(node) {
                let again = node_path(&doc, &loc.node, loc.offset)
                    .unwrap_or_else(|e| panic!("re-node_path for {label}/{off}: {e}"));
                assert_eq!(again.to_string(), p.to_string(), "roundtrip {label}/{off}");
            } else {
                assert!(Rc::ptr_eq(&loc.node, node) && loc.offset == off, "element mismatch {label}/{off}");
            }
            assert_eq!(corrected.to_string(), p.to_string());
        }
    }
}

#[test]
fn node_path_includes_id_assertions_and_element_steps() {
    let doc = parse_html(r#"<html><body id="body01"><p id="para05">xxx<em>yyy</em>0123456789</p><img id="svgimg" src="x" alt="abc"/></body></html>"#);
    let (mut para, mut em, mut img) = (None, None, None);
    walk(&doc, &mut |n| {
        if is_element(n) {
            match node_id(n).as_str() {
                "para05" => para = Some(n.clone()),
                "svgimg" => img = Some(n.clone()),
                _ => {}
            }
            if tag_name(n).is_some_and(|t| t.eq_ignore_ascii_case("em")) {
                em = Some(n.clone());
            }
        }
    });
    let (para, em, img) = (para.expect("para"), em.expect("em"), img.expect("img"));
    assert_eq!(node_path(&doc, &para, 0).expect("p").to_string(), "/4[body01]/2[para05]");
    assert_eq!(node_path(&doc, &em, 0).expect("em").to_string(), "/4[body01]/2[para05]/2");
    let img_path = node_path(&doc, &img, 2).expect("img");
    assert_eq!(img_path.to_string(), "/4[body01]/4[svgimg]:2");
    let (loc, _) = resolve_point(&doc, &img_path).expect("resolve img");
    assert!(Rc::ptr_eq(&loc.node, &img) && loc.offset == 2);
}

fn text_of(n: &Handle) -> String {
    text_data(n).unwrap_or_default()
}

#[test]
fn resolve_spec_example_and_assertions() {
    let doc = parse_html("<?xml version=\"1.0\"?>\n<html xmlns=\"http://www.w3.org/1999/xhtml\">\n<head><title>…</title></head>\n<body id=\"body01\">\n<p>…</p><p>…</p><p>…</p><p>…</p>\n<p id=\"para05\">xxx<em>yyy</em>0123456789</p>\n<p>…</p><p>…</p>\n<img id=\"svgimg\" src=\"foo.svg\" alt=\"…\"/>\n</body></html>");
    let cfi = must_parse("epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/3:10)");
    let c = content(&cfi);
    let (loc, corrected) = resolve_point(&doc, c).expect("resolve");
    assert!(loc.is_text && loc.chunk_offset == 10 && loc.text == "0123456789");
    assert!(text_of(&loc.node) == "0123456789" && loc.offset == 10);
    assert_eq!(corrected.to_string(), c.to_string());

    let before = must_parse("epubcfi(/6/4!/4[body01]/10[para05]/2/1:0)");
    let (loc, _) = resolve_point(&doc, content(&before)).expect("before yyy");
    assert!(text_of(&loc.node) == "yyy" && loc.offset == 0);

    let img = must_parse("epubcfi(/6/4!/4[body01]/16[svgimg])");
    let (loc, _) = resolve_point(&doc, content(&img)).expect("img");
    assert!(node_id(&loc.node) == "svgimg" && !loc.is_text);

    let good = must_parse("epubcfi(/6/4!/4/10[para05]/3:10[89,])");
    let (loc, _) = resolve_point(&doc, content(&good)).expect("good");
    assert_eq!(loc.offset, 10);

    let bad_offset = must_parse("epubcfi(/6/4!/4/10[para05]/3:2[89,])");
    let (loc, corrected) = resolve_point(&doc, content(&bad_offset)).expect("correction");
    assert_eq!(loc.offset, 10);
    assert_eq!(corrected.offset.as_ref().and_then(|o| o.char), Some(10), "{corrected}");

    let dst = must_parse("epubcfi(/6/4!/4/10[para05]/3:2[zz,])");
    assert!(resolve_point(&doc, content(&dst)).is_err());
}

#[test]
fn id_assertion_correction_after_inserted_paragraph() {
    let doc = parse_html(r#"<html><body><p>new first</p><p id="target">original text</p><p>last</p></body></html>"#);
    let stale = must_parse("epubcfi(/6/2!/4/2[target]/1:3)");
    let (loc, corrected) = resolve_point(&doc, content(&stale)).expect("resolve");
    assert!(loc.is_text && loc.text == "original text" && loc.offset == 3);
    assert_eq!(corrected.to_string(), "/4/4[target]/1:3");
    let missing = must_parse("epubcfi(/6/2!/4/2[missing]/1:0)");
    assert!(resolve_point(&doc, content(&missing)).is_err());
}

#[test]
fn resolve_virtual_and_errors() {
    let doc = parse_html("<html><body>abc</body></html>");
    let (loc, _) = resolve_point(&doc, content(&must_parse("epubcfi(/6/2!/4/0)"))).expect("/0");
    assert!(loc.is_virtual);
    let (loc, _) = resolve_point(&doc, content(&must_parse("epubcfi(/6/2!/4/2)"))).expect("last");
    assert!(loc.is_virtual);
    for bad in [
        "epubcfi(/6/2!/4/3:0)",
        "epubcfi(/6/2!/4/1:99)",
        "epubcfi(/6/2!/4/1~2)",
        "epubcfi(/6/2!/4/2/1:0)",
    ] {
        let cfi = must_parse(bad);
        assert!(resolve_point(&doc, content(&cfi)).is_err(), "{bad} resolved unexpectedly");
    }
}

// ---- extra safety checks (no Go counterpart) ----

#[test]
fn deep_indirection_is_rejected_not_overflowed() {
    let input = format!("epubcfi(/1{})", "!/1".repeat(100_000));
    assert!(parse(&input).is_err());
}

#[test]
fn concat_cases() {
    let parent = must_parse("epubcfi(/6/4!:5)");
    let local = must_parse("epubcfi(/2/1:1)");
    assert_eq!(concat(&parent.path, &local.path).to_string(), "/6/4!:5");
    let fr = fragment(&spine_prefix(6, 4, "x"), Some(&local.path));
    assert_eq!(fr.to_string(), "epubcfi(/6/4[x]!/2/1:1)");
}
