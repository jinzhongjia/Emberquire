//! Ports of Go `internal/testutil` fixtures for non-EPUB formats.
use crate::testutil::COVER_PNG;

pub fn txt() -> Vec<u8> {
    "开场白。\n\n第二段。\n\n第一章 启程\n正文第一章。\n\n第二章 深入\n正文第二章。".as_bytes().to_vec()
}

pub fn pdf() -> Vec<u8> {
    let mut objects: Vec<String> = vec![
        "<< /Type /Catalog /Pages 2 0 R >>".into(),
        "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>".into(),
        "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Resources << /Font << /F1 5 0 R >> >> /Contents 6 0 R >>".into(),
        "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Resources << /Font << /F1 5 0 R >> >> /Contents 7 0 R >>".into(),
        "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>".into(),
    ];
    for text in ["First page", "Second page"] {
        let stream = format!("BT /F1 18 Tf 40 320 Td ({text}) Tj ET");
        objects.push(format!("<< /Length {} >>\nstream\n{stream}\nendstream", stream.len()));
    }
    objects.push("<< /Title (Offline Reading) /Author (Test Author) >>".into());
    let mut out = String::from("%PDF-1.7\n");
    let mut offsets = vec![0usize];
    for (i, o) in objects.iter().enumerate() {
        offsets.push(out.len());
        out.push_str(&format!("{} 0 obj\n{o}\nendobj\n", i + 1));
    }
    let xref = out.len();
    out.push_str(&format!("xref\n0 {}\n0000000000 65535 f \n", offsets.len()));
    for off in &offsets[1..] {
        out.push_str(&format!("{off:010} 00000 n \n"));
    }
    out.push_str(&format!("trailer\n<< /Size {} /Root 1 0 R /Info 8 0 R >>\nstartxref\n{xref}\n%%EOF\n", offsets.len()));
    out.into_bytes()
}

pub fn mobi() -> Vec<u8> {
    let body = "<html><body><h1>第一章 启程</h1><p>MOBI 正文。</p><img recindex=\"1\"><mbp:pagebreak/><h1>第二章 深入</h1><p>第二章的文字。</p><script>bad()</script></body></html>".as_bytes();
    let (name, author) = ("MOBI 样书".as_bytes(), "作者甲".as_bytes());
    let mut exth = b"EXTH".to_vec();
    for v in [(12 + 8 + author.len()) as u32, 1, 100, (8 + author.len()) as u32] {
        exth.extend(v.to_be_bytes());
    }
    exth.extend(author);
    const MOBI_LEN: usize = 224;
    let name_offset = 16 + MOBI_LEN + exth.len() + 16;
    let mut r0 = vec![0u8; name_offset + name.len()];
    let p16 = |b: &mut [u8], at: usize, v: u16| b[at..at + 2].copy_from_slice(&v.to_be_bytes());
    let p32 = |b: &mut [u8], at: usize, v: u32| b[at..at + 4].copy_from_slice(&v.to_be_bytes());
    p16(&mut r0, 0, 1);
    p32(&mut r0, 4, body.len() as u32);
    p16(&mut r0, 8, 1);
    p16(&mut r0, 10, 4096);
    r0[16..20].copy_from_slice(b"MOBI");
    p32(&mut r0, 20, MOBI_LEN as u32);
    p32(&mut r0, 28, 65001);
    p32(&mut r0, 80, 2);
    r0[16 + MOBI_LEN..16 + MOBI_LEN + exth.len()].copy_from_slice(&exth);
    r0[name_offset..].copy_from_slice(name);
    p32(&mut r0, 84, name_offset as u32);
    p32(&mut r0, 88, name.len() as u32);
    p32(&mut r0, 108, 2);
    p32(&mut r0, 128, 1 << 6);
    let mut text = body.to_vec();
    text.extend([0, 0]);
    let records: [&[u8]; 3] = [&r0, &text, COVER_PNG];
    let mut out = vec![0u8; 78 + 8 * records.len()];
    out[..name.len()].copy_from_slice(name);
    p16(&mut out, 76, records.len() as u16);
    let mut offset = out.len();
    for (i, rec) in records.iter().enumerate() {
        p32(&mut out, 78 + i * 8, offset as u32);
        out.extend_from_slice(rec);
        offset += rec.len();
    }
    out
}

fn crc32(data: &[u8]) -> u32 {
    let mut crc = !0u32;
    for &b in data {
        crc ^= b as u32;
        for _ in 0..8 {
            crc = if crc & 1 != 0 { (crc >> 1) ^ 0xEDB8_8320 } else { crc >> 1 };
        }
    }
    !crc
}

fn varint(mut v: u64) -> Vec<u8> {
    let mut out = vec![];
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
    payload.extend(data);
    let mut head = varint(payload.len() as u64);
    head.extend(payload);
    let mut out = crc32(&head).to_le_bytes().to_vec();
    out.extend(head);
    out
}

/// Minimal RAR5 archive with stored entries, sorted by name.
fn rar5_store(files: &mut [(&str, Vec<u8>)]) -> Vec<u8> {
    files.sort_by(|a, b| a.0.cmp(b.0));
    let mut out = vec![0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x01, 0x00];
    out.extend(block(1, 0, &varint(0)));
    for (name, data) in files.iter() {
        let mut f = varint(data.len() as u64);
        f.extend(varint(0x0004));
        f.extend(varint(data.len() as u64));
        f.extend(varint(0));
        f.extend(crc32(data).to_le_bytes());
        f.extend(varint(0));
        f.extend(varint(1));
        f.extend(varint(name.len() as u64));
        f.extend(name.as_bytes());
        out.extend(block(2, 0x0002, &f));
        out.extend(data);
    }
    out.extend(block(5, 0, &varint(0)));
    out
}

pub fn cbr() -> Vec<u8> {
    let page = |n: u8| [COVER_PNG, &[n]].concat();
    rar5_store(&mut [("02.png", page(2)), ("01.png", page(1)), ("info.txt", b"credits".to_vec())])
}
