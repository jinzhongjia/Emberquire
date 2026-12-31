//! Fixtures shared by the format tests (port of Go's `internal/testutil`).

use std::io::{Cursor, Write};

/// A tiny valid PNG.
pub fn cover_png() -> Vec<u8> {
    let mut out = Vec::new();
    let mut enc = png::Encoder::new(&mut out, 2, 2);
    enc.set_color(png::ColorType::Rgba);
    enc.set_depth(png::BitDepth::Eight);
    let mut w = enc.write_header().unwrap();
    w.write_image_data(&[200, 80, 40, 255].repeat(4)).unwrap();
    w.finish().unwrap();
    out
}

/// A zip archive holding `entries`, deflated.
pub fn zip_of(entries: &[(&str, &[u8])]) -> Vec<u8> {
    let mut zw = zip::ZipWriter::new(Cursor::new(Vec::new()));
    let options = zip::write::SimpleFileOptions::default();
    for (name, content) in entries {
        zw.start_file(*name, options).unwrap();
        zw.write_all(content).unwrap();
    }
    zw.finish().unwrap().into_inner()
}

fn varint(mut v: u64) -> Vec<u8> {
    let mut out = Vec::new();
    while v >= 0x80 {
        out.push(v as u8 | 0x80);
        v >>= 7;
    }
    out.push(v as u8);
    out
}

fn block(typ: u64, flags: u64, data: &[u8]) -> Vec<u8> {
    let mut payload = varint(typ);
    payload.extend(varint(flags));
    payload.extend_from_slice(data);
    let mut head = varint(payload.len() as u64);
    head.extend(payload);
    let crc = crc32fast::hash(&head);
    let mut out = crc.to_le_bytes().to_vec();
    out.extend(head);
    out
}

/// A RAR5 archive with every file stored (no compression), files in
/// name order, as Go's `rar5Store` builds.
pub fn rar5_store(files: &[(&str, Vec<u8>)]) -> Vec<u8> {
    let mut out = vec![0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x01, 0x00];
    out.extend(block(1, 0, &varint(0))); // MAIN
    let mut sorted: Vec<_> = files.iter().collect();
    sorted.sort_by(|a, b| a.0.cmp(b.0));
    for (name, data) in sorted {
        let crc = crc32fast::hash(data);
        let mut f = Vec::new();
        f.extend(varint(data.len() as u64)); // data (packed) size
        f.extend(varint(0x0004)); // file flags: has CRC32
        f.extend(varint(data.len() as u64)); // unpacked size
        f.extend(varint(0)); // attrs
        f.extend(crc.to_le_bytes());
        f.extend(varint(0)); // comp info: method store
        f.extend(varint(1)); // host os: unix
        f.extend(varint(name.len() as u64));
        f.extend_from_slice(name.as_bytes());
        out.extend(block(2, 0x0002, &f)); // FILE with data
        out.extend_from_slice(data);
    }
    out.extend(block(5, 0, &varint(0))); // END
    out
}
