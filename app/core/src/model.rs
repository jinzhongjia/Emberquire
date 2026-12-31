use serde::{Deserialize, Serialize};

/// A book in the library (mirrors Go `core.Book`).
///
/// `added_at` is Unix milliseconds locally (and towards the TSX app). The Go
/// implementation serialised `time.Time` (RFC 3339) into sync payloads, so
/// anything that crosses the sync wire goes through [`BookWire`].
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Book {
    pub id: String,
    pub hash: String,
    pub format: String,
    pub path: String,
    pub size: i64,
    pub title: String,
    pub author: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub cover: String,
    /// Unix milliseconds.
    #[serde(rename = "addedAt")]
    pub added_at: i64,
}

/// Sync-wire form of [`Book`]: identical JSON keys to Go `core.Book`, with
/// `addedAt` as RFC 3339. Deserialisation also accepts an integer (Unix ms),
/// so payloads written by earlier Rust builds still apply.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct BookWire {
    #[serde(default)]
    pub id: String,
    #[serde(default)]
    pub hash: String,
    #[serde(default)]
    pub format: String,
    #[serde(default)]
    pub path: String,
    #[serde(default)]
    pub size: i64,
    #[serde(default)]
    pub title: String,
    #[serde(default)]
    pub author: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub cover: String,
    #[serde(rename = "addedAt", default, with = "ts")]
    pub added_at: i64,
}

impl From<&Book> for BookWire {
    fn from(b: &Book) -> Self {
        BookWire {
            id: b.id.clone(), hash: b.hash.clone(), format: b.format.clone(), path: b.path.clone(),
            size: b.size, title: b.title.clone(), author: b.author.clone(), cover: b.cover.clone(),
            added_at: b.added_at,
        }
    }
}

/// Reading position (Go `core.Locator`; same keys, omitted when zero).
#[derive(Debug, Clone, PartialEq, Default, Serialize, Deserialize)]
pub struct Locator {
    #[serde(default)]
    pub kind: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub cfi: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub href: String,
    #[serde(rename = "spineIndex", default, skip_serializing_if = "is_zero_i")]
    pub spine_index: i64,
    #[serde(default, skip_serializing_if = "is_zero_i")]
    pub page: i64,
    #[serde(default, skip_serializing_if = "is_zero_f")]
    pub x: f64,
    #[serde(default, skip_serializing_if = "is_zero_f")]
    pub y: f64,
    #[serde(default)]
    pub percent: f64,
}

fn is_zero_i(v: &i64) -> bool { *v == 0 }
fn is_zero_f(v: &f64) -> bool { *v == 0.0 }

/// Go `core.Bookmark`; `created_at` is Unix ms in memory, RFC 3339 on the wire.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Bookmark {
    #[serde(default)]
    pub id: String,
    #[serde(rename = "bookId", default)]
    pub book_id: String,
    #[serde(default)]
    pub locator: Locator,
    #[serde(default)]
    pub label: String,
    #[serde(rename = "createdAt", default, with = "ts")]
    pub created_at: i64,
}

/// Go `core.Annotation`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Annotation {
    #[serde(default)]
    pub id: String,
    #[serde(rename = "bookId", default)]
    pub book_id: String,
    #[serde(default)]
    pub locator: Locator,
    #[serde(default)]
    pub color: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub text: String,
    #[serde(default)]
    pub note: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub source: String,
    #[serde(rename = "createdAt", default, with = "ts")]
    pub created_at: i64,
    #[serde(rename = "updatedAt", default, with = "ts")]
    pub updated_at: i64,
}

/// serde adapter: Unix milliseconds in memory ⇄ RFC 3339 on the wire (the
/// shape Go's `time.Time` marshals to). Accepts a string or an integer when
/// reading; an empty/zero/missing time reads as 0 (callers substitute "now").
pub mod ts {
    use serde::{Deserialize, Deserializer, Serializer};
    use time::{OffsetDateTime, format_description::well_known::Rfc3339};

    pub fn to_rfc3339(ms: i64) -> String {
        OffsetDateTime::from_unix_timestamp_nanos(ms as i128 * 1_000_000)
            .ok()
            .and_then(|t| t.format(&Rfc3339).ok())
            .unwrap_or_else(|| "1970-01-01T00:00:00Z".into())
    }

    pub fn from_rfc3339(s: &str) -> Option<i64> {
        let t = OffsetDateTime::parse(s, &Rfc3339).ok()?;
        Some((t.unix_timestamp_nanos() / 1_000_000) as i64)
    }

    pub fn serialize<S: Serializer>(ms: &i64, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(&to_rfc3339(*ms))
    }

    #[derive(Deserialize)]
    #[serde(untagged)]
    enum Raw {
        Ms(i64),
        Text(String),
        Null,
    }

    pub fn deserialize<'de, D: Deserializer<'de>>(d: D) -> Result<i64, D::Error> {
        let ms = match Raw::deserialize(d)? {
            Raw::Ms(v) => v,
            Raw::Text(s) if s.is_empty() => 0,
            Raw::Text(s) => from_rfc3339(&s).ok_or_else(|| serde::de::Error::custom("invalid RFC 3339 timestamp"))?,
            Raw::Null => 0,
        };
        // Go's zero time.Time (0001-01-01) is "unset", not a real timestamp.
        Ok(ms.max(0))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn book_wire_is_rfc3339_and_reads_both_forms() {
        let b = Book { id: "b".into(), hash: "h".into(), format: "epub".into(), path: "p".into(), size: 1, title: "t".into(), author: "a".into(), cover: String::new(), added_at: 1_700_000_000_123 };
        let v = serde_json::to_value(BookWire::from(&b)).unwrap();
        assert_eq!(v["addedAt"], "2023-11-14T22:13:20.123Z");
        // Go emits RFC3339Nano; both Go forms and ms integers parse.
        for raw in [r#""2023-11-14T22:13:20.123Z""#, r#""2023-11-15T06:13:20.123+08:00""#, "1700000000123"] {
            let w: BookWire = serde_json::from_str(&format!(r#"{{"id":"b","addedAt":{raw}}}"#)).unwrap();
            assert_eq!(w.added_at, 1_700_000_000_123, "{raw}");
        }
        let zero: BookWire = serde_json::from_str(r#"{"id":"b","addedAt":"0001-01-01T00:00:00Z"}"#).unwrap();
        assert_eq!(zero.added_at, 0);
    }
}
