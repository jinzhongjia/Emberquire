//! Op-log sync: push the outbox, pull remote ops, merge by HLC
//! last-writer-wins. Ports Go `internal/sync` + the sync half of
//! `internal/store`; the wire protocol is unchanged so the existing
//! Cloudflare Worker (`server/`) works as-is.

use std::collections::HashMap;

use base64::{Engine as _, engine::general_purpose::STANDARD as B64};
use rusqlite::{OptionalExtension, Transaction, params};
use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::crypto::{Envelope, Key, KeyInfo};
use crate::model::{Annotation, Bookmark, BookWire, Locator};
use crate::net::{self, NetError, Secret};
use crate::store::{Error, Result, Store, enqueue, mark_entity, now_ms, revision};

// ───────────────────────────── HLC ─────────────────────────────

/// Hybrid logical clock value: physical ms + logical counter. The string form
/// (`%016x-%08x`) sorts lexicographically in time order.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub struct Hlc {
    pub physical: i64,
    pub logical: u32,
}

impl std::fmt::Display for Hlc {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{:016x}-{:08x}", self.physical, self.logical)
    }
}

/// In-memory clock (the store keeps the durable one in `sync_state`).
#[derive(Debug, Default)]
pub struct Clock {
    last: Option<Hlc>,
}

impl Clock {
    pub fn now(&mut self) -> Hlc {
        let phys = now_ms();
        let next = match self.last {
            Some(l) if phys <= l.physical => Hlc { physical: l.physical, logical: l.logical + 1 },
            _ => Hlc { physical: phys, logical: 0 },
        };
        self.last = Some(next);
        next
    }

    /// Absorbs a remote timestamp so later local stamps sort after it.
    pub fn observe(&mut self, remote: Hlc) {
        let phys = now_ms();
        let last = self.last.unwrap_or(Hlc { physical: 0, logical: 0 });
        self.last = Some(if phys > last.physical && phys > remote.physical {
            Hlc { physical: phys, logical: 0 }
        } else if remote.physical > last.physical {
            Hlc { physical: remote.physical, logical: remote.logical + 1 }
        } else if remote.physical == last.physical && remote.logical >= last.logical {
            Hlc { physical: last.physical, logical: remote.logical + 1 }
        } else {
            Hlc { physical: last.physical, logical: last.logical + 1 }
        });
    }
}

// ───────────────────────────── wire types ─────────────────────────────

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct WireOp {
    pub op_id: String,
    pub device_id: String,
    pub entity: String,
    pub entity_id: String,
    pub hlc: String,
    pub kind: String,
    pub payload: Envelope,
}

#[derive(Debug, Clone, Deserialize)]
pub struct SeqWireOp {
    #[serde(flatten)]
    pub op: WireOp,
    pub seq: i64,
}

#[derive(Debug, Default, Deserialize)]
pub struct PushResponse {
    #[serde(default)]
    pub cursor: i64,
    #[serde(default)]
    pub next_seq: i64,
    #[serde(default)]
    pub accepted: i64,
    #[serde(default)]
    pub conflicts: Vec<WireOp>,
}

#[derive(Debug, Default, Deserialize)]
pub struct PullResponse {
    #[serde(default)]
    pub ops: Vec<SeqWireOp>,
    #[serde(default)]
    pub next_seq: i64,
    #[serde(default)]
    pub has_more: bool,
}

#[derive(Clone, Deserialize)]
pub struct Tokens {
    #[serde(default)]
    pub user_id: String,
    pub access_token: String,
    pub refresh_token: String,
    #[serde(default)]
    pub expires_in: i64,
}

impl std::fmt::Debug for Tokens {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Tokens").field("user_id", &self.user_id).field("expires_in", &self.expires_in).finish_non_exhaustive()
    }
}

#[derive(Debug, Clone, Deserialize)]
pub struct Device {
    pub id: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub platform: String,
    #[serde(default)]
    pub last_seen_at: i64,
    #[serde(default)]
    pub current: bool,
}

// ───────────────────────────── HTTP client ─────────────────────────────

type OnTokens = Box<dyn FnMut(&str, &str) + Send>;

/// Blocking client for the sync worker. Tokens never appear in `Debug`.
pub struct Client {
    base_url: String,
    token: Secret,
    refresh_token: Secret,
    on_tokens: Option<OnTokens>,
    agent: ureq::Agent,
}

impl std::fmt::Debug for Client {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Client").field("base_url", &self.base_url).field("token", &self.token).finish_non_exhaustive()
    }
}

impl Client {
    /// `base_url` like `https://sync.example.com/v1` (http only for loopback).
    pub fn new(base_url: &str, token: &str) -> std::result::Result<Self, NetError> {
        net::check_base_url(base_url)?;
        Ok(Client {
            base_url: base_url.trim_end_matches('/').to_string(),
            token: Secret::new(token),
            refresh_token: Secret::default(),
            on_tokens: None,
            agent: net::agent(std::time::Duration::from_secs(30), false),
        })
    }

    /// Enables transparent renewal: a 401 triggers one refresh + retry and
    /// `on_tokens(access, refresh)` persists the rotated pair.
    pub fn with_refresh(mut self, refresh_token: &str, on_tokens: impl FnMut(&str, &str) + Send + 'static) -> Self {
        self.refresh_token = Secret::new(refresh_token);
        self.on_tokens = Some(Box::new(on_tokens));
        self
    }

    pub fn set_token(&mut self, token: &str) { self.token = Secret::new(token); }

    fn once(&self, method: &str, path: &str, body: Option<&Value>, auth: bool) -> std::result::Result<String, NetError> {
        let url = format!("{}{}", self.base_url, path);
        let mut req = ureq::http::Request::builder().method(method).uri(&url);
        if auth && !self.token.is_empty() {
            req = req.header("Authorization", format!("Bearer {}", self.token.expose()));
        }
        let mut resp = match body {
            Some(v) => {
                let req = req.header("Content-Type", "application/json").body(serde_json::to_vec(v)?).map_err(|e| NetError::Transport(e.to_string()))?;
                self.agent.run(req)
            }
            None => self.agent.run(req.body(()).map_err(|e| NetError::Transport(e.to_string()))?),
        }
        .map_err(|e| NetError::Transport(e.to_string()))?;
        let status = resp.status().as_u16();
        let text = net::read_limited(&mut resp, 4 << 20)?;
        if !(200..300).contains(&status) {
            return Err(NetError::Http { status, body: net::snippet(&text) });
        }
        Ok(text)
    }

    fn call(&mut self, method: &str, path: &str, body: Option<Value>) -> std::result::Result<String, NetError> {
        match self.once(method, path, body.as_ref(), true) {
            Err(e) if e.status() == Some(401) && !self.refresh_token.is_empty() => {
                if self.renew().is_err() {
                    return Err(e);
                }
                self.once(method, path, body.as_ref(), true)
            }
            other => other,
        }
    }

    fn json<T: for<'de> Deserialize<'de>>(&mut self, method: &str, path: &str, body: Option<Value>) -> std::result::Result<T, NetError> {
        Ok(serde_json::from_str(&self.call(method, path, body)?)?)
    }

    fn renew(&mut self) -> std::result::Result<(), NetError> {
        let t = self.refresh(self.refresh_token.expose().to_string().as_str())?;
        self.token = Secret::new(&t.access_token);
        self.refresh_token = Secret::new(&t.refresh_token);
        if let Some(cb) = self.on_tokens.as_mut() {
            cb(&t.access_token, &t.refresh_token);
        }
        Ok(())
    }

    pub fn push(&mut self, device_id: &str, ops: &[WireOp]) -> std::result::Result<PushResponse, NetError> {
        self.json("POST", "/sync/push", Some(serde_json::json!({ "device_id": device_id, "ops": ops })))
    }

    pub fn pull(&mut self, since: i64, limit: u32) -> std::result::Result<PullResponse, NetError> {
        self.json("GET", &format!("/sync/pull?since={since}&limit={limit}"), None)
    }

    pub fn auth_code(&mut self, email: &str) -> std::result::Result<Value, NetError> {
        self.json("POST", "/auth/code", Some(serde_json::json!({ "email": email })))
    }

    pub fn auth_verify(&mut self, email: &str, code: &str, device_id: &str, name: &str, platform: &str) -> std::result::Result<Tokens, NetError> {
        let body = serde_json::json!({ "email": email, "code": code, "device": { "id": device_id, "name": name, "platform": platform } });
        let t: Tokens = serde_json::from_str(&self.once("POST", "/auth/verify", Some(&body), false)?)?;
        self.token = Secret::new(&t.access_token);
        Ok(t)
    }

    pub fn refresh(&self, refresh_token: &str) -> std::result::Result<Tokens, NetError> {
        let body = serde_json::json!({ "refresh_token": refresh_token });
        Ok(serde_json::from_str(&self.once("POST", "/auth/refresh", Some(&body), false)?)?)
    }

    pub fn logout(&mut self) -> std::result::Result<(), NetError> {
        self.call("POST", "/auth/logout", None).map(|_| ())
    }

    pub fn devices(&mut self) -> std::result::Result<Vec<Device>, NetError> {
        #[derive(Deserialize)]
        struct R { #[serde(default)] devices: Vec<Device> }
        Ok(self.json::<R>("GET", "/devices", None)?.devices)
    }

    pub fn revoke_device(&mut self, id: &str) -> std::result::Result<(), NetError> {
        let enc: String = id.bytes().map(|b| if b.is_ascii_alphanumeric() || b"-_.~".contains(&b) { (b as char).to_string() } else { format!("%{b:02X}") }).collect();
        self.call("POST", &format!("/devices/{enc}/revoke"), None).map(|_| ())
    }

    pub fn get_key(&mut self) -> std::result::Result<KeyInfo, NetError> {
        self.json("GET", "/account/key", None)
    }

    pub fn put_key(&mut self, info: &KeyInfo) -> std::result::Result<(), NetError> {
        let body = serde_json::json!({ "kdf_salt": info.kdf_salt, "wrapped_key": info.wrapped_key, "key_check": info.key_check });
        self.call("PUT", "/account/key", Some(body)).map(|_| ())
    }
}

// ───────────────────────────── store: sync half ─────────────────────────────

#[derive(Debug, Clone)]
pub struct OutboxOp {
    pub seq: i64,
    pub op_id: String,
    pub entity: String,
    pub entity_id: String,
    pub hlc: String,
    pub kind: String,
    pub payload: String,
}

/// A pulled (or conflict-returned) op with its payload decrypted to JSON text.
#[derive(Debug, Clone)]
pub struct RemoteOp {
    pub seq: i64,
    pub op_id: String,
    pub device_id: String,
    pub entity: String,
    pub entity_id: String,
    pub hlc: String,
    pub kind: String,
    pub payload: String,
}

/// Only preference namespaces replicate between devices (the Go client only
/// ever syncs `reader.*` and `shelf.*`). `sync_state` also holds device-local
/// secrets and endpoints (tokens, `ai.api_key`, `ai.base_url`, `sync.*`) and the
/// engine's own keys; a remote `setting` op must never be able to write those,
/// so this is an allow-list, not a deny-list.
fn is_synced_setting_key(key: &str) -> bool {
    key.strip_prefix("reader.").or_else(|| key.strip_prefix("shelf.")).is_some_and(|rest| !rest.is_empty())
}

fn ts_or_now(ms: i64) -> i64 {
    if ms > 0 { ms } else { now_ms() }
}

impl Store {
    pub fn outbox(&self, limit: usize) -> Result<Vec<OutboxOp>> {
        let mut stmt = self.db.prepare("SELECT seq, op_id, entity, entity_id, hlc, kind, payload FROM outbox ORDER BY seq LIMIT ?1")?;
        let rows = stmt.query_map([limit as i64], |r| {
            Ok(OutboxOp { seq: r.get(0)?, op_id: r.get(1)?, entity: r.get(2)?, entity_id: r.get(3)?, hlc: r.get(4)?, kind: r.get(5)?, payload: r.get(6)? })
        })?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// Stable local device ULID, created on first use.
    pub fn device_id(&mut self) -> Result<String> {
        let tx = self.db.transaction()?;
        tx.execute("INSERT OR IGNORE INTO sync_state VALUES ('device_id', ?1)", [ulid::Ulid::new().to_string()])?;
        let id = tx.query_row("SELECT v FROM sync_state WHERE k = 'device_id'", [], |r| r.get(0))?;
        tx.commit()?;
        Ok(id)
    }

    /// Highest server seq applied locally.
    pub fn cursor(&self) -> Result<i64> {
        let raw: Option<String> = self.db.query_row("SELECT v FROM sync_state WHERE k = 'last_seq'", [], |r| r.get(0)).optional()?;
        Ok(raw.and_then(|s| s.parse().ok()).unwrap_or(0))
    }

    pub fn setting(&self, key: &str) -> Result<Option<String>> {
        Ok(self.db.query_row("SELECT v FROM sync_state WHERE k = ?1", [key], |r| r.get(0)).optional()?)
    }

    /// Device-local setting (not synced).
    pub fn set_setting(&self, key: &str, value: &str) -> Result<()> {
        self.db.execute("INSERT INTO sync_state VALUES (?1, ?2) ON CONFLICT(k) DO UPDATE SET v = excluded.v", [key, value])?;
        Ok(())
    }

    /// User-facing preference that replicates to other devices.
    pub fn set_synced_setting(&mut self, key: &str, value: &str) -> Result<()> {
        if !is_synced_setting_key(key) {
            return Err(Error::Invalid(format!("setting key {key} is not synced")));
        }
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute("INSERT INTO sync_state VALUES (?1, ?2) ON CONFLICT(k) DO UPDATE SET v = excluded.v", [key, value])?;
        mark_entity(&tx, "setting", key, &hlc)?;
        enqueue(&tx, "setting", key, &hlc, "upsert", &serde_json::json!({ "key": key, "value": value }).to_string())?;
        tx.commit()?;
        Ok(())
    }

    pub fn save_progress(&mut self, book_id: &str, loc: &Locator) -> Result<()> {
        if !loc.percent.is_finite() || !(0.0..=1.0).contains(&loc.percent) || loc.page < 0 {
            return Err(Error::Invalid("invalid reading progress".into()));
        }
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute(
            "INSERT INTO reading_state (book_id, locator, percent, hlc, updated_at) VALUES (?1, ?2, ?3, ?4, ?5) \
             ON CONFLICT(book_id) DO UPDATE SET locator = excluded.locator, percent = excluded.percent, hlc = excluded.hlc, updated_at = excluded.updated_at",
            params![book_id, serde_json::to_string(loc)?, loc.percent, hlc, now_ms()],
        )?;
        mark_entity(&tx, "progress", book_id, &hlc)?;
        enqueue(&tx, "progress", book_id, &hlc, "upsert", &serde_json::json!({ "bookId": book_id, "locator": loc }).to_string())?;
        tx.commit()?;
        Ok(())
    }

    pub fn progress(&self, book_id: &str) -> Result<Option<Locator>> {
        let data: Option<String> = self.db.query_row("SELECT locator FROM reading_state WHERE book_id = ?1", [book_id], |r| r.get(0)).optional()?;
        Ok(data.map(|d| serde_json::from_str(&d)).transpose()?)
    }

    pub fn add_bookmark(&mut self, book_id: &str, loc: &Locator, label: &str) -> Result<Bookmark> {
        let mark = Bookmark { id: ulid::Ulid::new().to_string(), book_id: book_id.into(), locator: loc.clone(), label: label.into(), created_at: now_ms() };
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute(
            "INSERT INTO bookmarks (id, book_id, locator, label, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6)",
            params![mark.id, book_id, serde_json::to_string(loc)?, label, hlc, mark.created_at],
        )?;
        mark_entity(&tx, "bookmark", &mark.id, &hlc)?;
        enqueue(&tx, "bookmark", &mark.id, &hlc, "upsert", &serde_json::to_string(&mark)?)?;
        tx.commit()?;
        Ok(mark)
    }

    pub fn bookmarks(&self, book_id: &str) -> Result<Vec<Bookmark>> {
        let mut stmt = self.db.prepare("SELECT id, book_id, locator, label, created_at FROM bookmarks WHERE book_id = ?1 AND deleted = 0 ORDER BY created_at, id")?;
        let rows = stmt.query_map([book_id], |r| Ok((r.get::<_, String>(0)?, r.get::<_, String>(1)?, r.get::<_, String>(2)?, r.get::<_, String>(3)?, r.get::<_, i64>(4)?)))?;
        let mut out = Vec::new();
        for row in rows {
            let (id, book_id, loc, label, created_at) = row?;
            out.push(Bookmark { id, book_id, locator: serde_json::from_str(&loc)?, label, created_at });
        }
        Ok(out)
    }

    pub fn add_annotation(&mut self, book_id: &str, loc: &Locator, color: &str, text: &str, note: &str, source: &str) -> Result<Annotation> {
        let now = now_ms();
        let ann = Annotation {
            id: ulid::Ulid::new().to_string(), book_id: book_id.into(), locator: loc.clone(), color: color.into(),
            text: text.into(), note: note.into(), source: source.into(), created_at: now, updated_at: now,
        };
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute(
            "INSERT INTO annotations (id, book_id, locator, color, text, note, source, hlc, created_at, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10)",
            params![ann.id, book_id, serde_json::to_string(loc)?, color, text, note, source, hlc, now, now],
        )?;
        mark_entity(&tx, "annotation", &ann.id, &hlc)?;
        enqueue(&tx, "annotation", &ann.id, &hlc, "upsert", &serde_json::to_string(&ann)?)?;
        tx.commit()?;
        Ok(ann)
    }

    pub fn annotations(&self, book_id: &str) -> Result<Vec<Annotation>> {
        let mut stmt = self.db.prepare("SELECT id, book_id, locator, color, text, note, source, created_at, updated_at FROM annotations WHERE book_id = ?1 AND deleted = 0 ORDER BY created_at, id")?;
        let rows = stmt.query_map([book_id], |r| {
            Ok((r.get::<_, String>(0)?, r.get::<_, String>(1)?, r.get::<_, String>(2)?, r.get::<_, String>(3)?, r.get::<_, String>(4)?, r.get::<_, String>(5)?, r.get::<_, String>(6)?, r.get::<_, i64>(7)?, r.get::<_, i64>(8)?))
        })?;
        let mut out = Vec::new();
        for row in rows {
            let (id, book_id, loc, color, text, note, source, created_at, updated_at) = row?;
            out.push(Annotation { id, book_id, locator: serde_json::from_str(&loc)?, color, text, note, source, created_at, updated_at });
        }
        Ok(out)
    }

    /// chunk_id → title_path of a book's indexed sections.
    pub fn section_paths(&self, book_id: &str) -> Result<HashMap<String, String>> {
        let mut stmt = self.db.prepare("SELECT chunk_id, title_path FROM book_fts WHERE book_id = ?1")?;
        let rows = stmt.query_map([book_id], |r| Ok((r.get(0)?, r.get(1)?)))?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// A cloud-only book now has its file on this device (not synced).
    pub fn mark_book_local(&self, id: &str, path: &str, size: i64) -> Result<()> {
        if self.db.execute("UPDATE books SET path = ?1, size = ?2 WHERE id = ?3", params![path, size, id])? == 0 {
            return Err(Error::NotFound);
        }
        Ok(())
    }

    /// Ops that could not be applied or decrypted (id, entity, error).
    pub fn sync_skips(&self) -> Result<Vec<(String, String, String)>> {
        let mut stmt = self.db.prepare("SELECT op_id, entity, error FROM sync_skips ORDER BY created_at, op_id")?;
        let rows = stmt.query_map([], |r| Ok((r.get(0)?, r.get(1)?, r.get(2)?)))?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    pub fn record_skip(&self, op_id: &str, entity: &str, entity_id: &str, message: &str) {
        let _ = self.db.execute(
            "INSERT INTO sync_skips (op_id, entity, entity_id, error, created_at) VALUES (?1, ?2, ?3, ?4, ?5) ON CONFLICT(op_id) DO NOTHING",
            params![op_id, entity, entity_id, message, now_ms()],
        );
    }

    /// Acknowledges pushed ops and applies the conflict winners the server
    /// returned — one transaction.
    ///
    /// Unlike the Go client this does **not** move the pull cursor to the
    /// push response's `cursor`: that value is the server's global max seq,
    /// so adopting it after another device pushed would skip those ops for
    /// good. Our own ops come back on the next pull and are no-ops there
    /// (their HLC equals the stored one).
    pub fn finish_push(&mut self, max_seq: i64, conflicts: &[RemoteOp]) -> Result<()> {
        let tx = self.db.transaction()?;
        tx.execute("DELETE FROM outbox WHERE seq <= ?1", [max_seq])?;
        for op in conflicts {
            apply_op_isolated(&tx, op)?;
        }
        tx.commit()?;
        Ok(())
    }

    /// Merges one pulled batch and advances the cursor atomically.
    pub fn apply_remote(&mut self, ops: &[RemoteOp], next_seq: i64) -> Result<()> {
        let tx = self.db.transaction()?;
        for op in ops {
            apply_op_isolated(&tx, op)?;
        }
        set_cursor(&tx, next_seq)?;
        tx.commit()?;
        Ok(())
    }
}

fn set_cursor(tx: &Transaction, seq: i64) -> Result<()> {
    tx.execute("INSERT INTO sync_state VALUES ('last_seq', ?1) ON CONFLICT(k) DO UPDATE SET v = excluded.v", [seq.to_string()])?;
    Ok(())
}

/// Runs `apply_op` under a savepoint: a malformed remote payload rolls back
/// only that op, lands in `sync_skips`, and the batch (and cursor) proceed so
/// one bad op cannot wedge sync forever.
fn apply_op_isolated(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    tx.execute_batch("SAVEPOINT apply_op")?;
    match apply_op(tx, op) {
        Ok(()) => tx.execute_batch("RELEASE apply_op")?,
        Err(e) => {
            tx.execute_batch("ROLLBACK TO apply_op; RELEASE apply_op")?;
            tx.execute(
                "INSERT INTO sync_skips (op_id, entity, entity_id, error, created_at) VALUES (?1, ?2, ?3, ?4, ?5) ON CONFLICT(op_id) DO NOTHING",
                params![op.op_id, op.entity, op.entity_id, e.to_string(), now_ms()],
            )?;
        }
    }
    Ok(())
}

/// Folds a remote HLC into the local clock so future local writes sort after it.
fn observe(tx: &Transaction, hlc: &str) -> Result<()> {
    let prefix = hlc.split('@').next().unwrap_or("");
    if prefix.len() != 25 {
        return Ok(());
    }
    // A remote-controlled clock must not drag the local one arbitrarily far
    // ahead (or overflow it): ignore physical parts more than a year in the
    // future. The op itself still applies by normal LWW.
    let physical = prefix.split('-').next().and_then(|p| i64::from_str_radix(p, 16).ok());
    if physical.is_none_or(|p| p > now_ms() + 366 * 24 * 3600 * 1000) {
        return Ok(());
    }
    tx.execute("INSERT INTO sync_state VALUES ('hlc', ?1) ON CONFLICT(k) DO UPDATE SET v = MAX(v, excluded.v)", [prefix])?;
    Ok(())
}

fn apply_op(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    observe(tx, &op.hlc)?;
    let current: Option<String> = tx
        .query_row("SELECT hlc FROM entities WHERE entity = ?1 AND entity_id = ?2", params![op.entity, op.entity_id], |r| r.get(0))
        .optional()?;
    if current.is_some_and(|c| c.as_str() >= op.hlc.as_str()) {
        return Ok(()); // local state is already at least as new
    }
    match op.entity.as_str() {
        "book" => apply_book(tx, op)?,
        "progress" => apply_progress(tx, op)?,
        "annotation" => apply_annotation(tx, op)?,
        "bookmark" => apply_bookmark(tx, op)?,
        "conversation" => apply_conversation(tx, op)?,
        "message" => apply_message(tx, op)?,
        "shelf" => apply_shelf(tx, op)?,
        "shelf_item" => apply_shelf_item(tx, op)?,
        "tag" => apply_tag(tx, op)?,
        "setting" => apply_setting(tx, op)?,
        _ => {}
    }
    mark_entity(tx, &op.entity, &op.entity_id, &op.hlc)
}

fn stub_book(tx: &Transaction, id: &str, hlc: &str) -> Result<()> {
    tx.execute(
        "INSERT INTO books (id, hash, format, path, size, title, author, added_at, hlc) \
         SELECT ?1, 'pending:' || ?1, '', '', 0, '', '', ?2, ?3 WHERE NOT EXISTS (SELECT 1 FROM books WHERE id = ?1)",
        params![id, now_ms(), hlc],
    )?;
    Ok(())
}

fn apply_book(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute("UPDATE books SET deleted = 1, hlc = ?1 WHERE id = ?2", params![op.hlc, op.entity_id])?;
        return Ok(());
    }
    let mut book: BookWire = serde_json::from_str(&op.payload)?;
    if book.id.is_empty() {
        book.id = op.entity_id.clone();
    }
    // The file syncs separately: a book from another device is cloud-only
    // (empty path) until downloaded.
    tx.execute(
        "INSERT INTO books (id, hash, format, path, size, title, author, cover_path, added_at, hlc) VALUES (?1, ?2, ?3, '', ?4, ?5, ?6, NULL, ?7, ?8) \
         ON CONFLICT(hash) DO UPDATE SET title = excluded.title, author = excluded.author, format = excluded.format, size = excluded.size, hlc = excluded.hlc",
        params![book.id, book.hash, book.format, book.size, book.title, book.author, book.added_at, op.hlc],
    )?;
    Ok(())
}

fn apply_progress(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute("DELETE FROM reading_state WHERE book_id = ?1", [&op.entity_id])?;
        return Ok(());
    }
    #[derive(Deserialize)]
    struct P { #[serde(rename = "bookId", default)] book_id: String, #[serde(default)] locator: Locator }
    let p: P = serde_json::from_str(&op.payload)?;
    let book_id = if p.book_id.is_empty() { op.entity_id.clone() } else { p.book_id };
    stub_book(tx, &book_id, &op.hlc)?;
    tx.execute(
        "INSERT INTO reading_state (book_id, locator, percent, hlc, updated_at) VALUES (?1, ?2, ?3, ?4, ?5) \
         ON CONFLICT(book_id) DO UPDATE SET locator = excluded.locator, percent = excluded.percent, hlc = excluded.hlc, updated_at = excluded.updated_at",
        params![book_id, serde_json::to_string(&p.locator)?, p.locator.percent.clamp(0.0, 1.0), op.hlc, now_ms()],
    )?;
    Ok(())
}

fn apply_bookmark(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute("UPDATE bookmarks SET deleted = 1, hlc = ?1 WHERE id = ?2", params![op.hlc, op.entity_id])?;
        return Ok(());
    }
    let mut m: Bookmark = serde_json::from_str(&op.payload)?;
    if m.id.is_empty() {
        m.id = op.entity_id.clone();
    }
    stub_book(tx, &m.book_id, &op.hlc)?;
    tx.execute(
        "INSERT INTO bookmarks (id, book_id, locator, label, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6) \
         ON CONFLICT(id) DO UPDATE SET locator = excluded.locator, label = excluded.label, hlc = excluded.hlc, deleted = 0",
        params![m.id, m.book_id, serde_json::to_string(&m.locator)?, m.label, op.hlc, ts_or_now(m.created_at)],
    )?;
    Ok(())
}

fn apply_annotation(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute("UPDATE annotations SET deleted = 1, hlc = ?1 WHERE id = ?2", params![op.hlc, op.entity_id])?;
        return Ok(());
    }
    let mut a: Annotation = serde_json::from_str(&op.payload)?;
    if a.id.is_empty() {
        a.id = op.entity_id.clone();
    }
    stub_book(tx, &a.book_id, &op.hlc)?;
    tx.execute(
        "INSERT INTO annotations (id, book_id, locator, color, text, note, source, hlc, created_at, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10) \
         ON CONFLICT(id) DO UPDATE SET locator = excluded.locator, color = excluded.color, text = excluded.text, note = excluded.note, \
           source = excluded.source, hlc = excluded.hlc, updated_at = excluded.updated_at, deleted = 0",
        params![a.id, a.book_id, serde_json::to_string(&a.locator)?, a.color, a.text, a.note, a.source, op.hlc, ts_or_now(a.created_at), ts_or_now(a.updated_at)],
    )?;
    Ok(())
}

fn apply_setting(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    #[derive(Deserialize, Default)]
    struct S { #[serde(default)] key: String, #[serde(default)] value: String }
    let mut s: S = if op.payload.trim().is_empty() { S::default() } else { serde_json::from_str(&op.payload)? };
    if s.key.is_empty() {
        s.key = op.entity_id.clone();
    }
    if !is_synced_setting_key(&s.key) {
        return Err(Error::Invalid(format!("remote setting may not write key {}", s.key)));
    }
    if op.kind == "delete" {
        tx.execute("DELETE FROM sync_state WHERE k = ?1", [&s.key])?;
    } else {
        tx.execute("INSERT INTO sync_state VALUES (?1, ?2) ON CONFLICT(k) DO UPDATE SET v = excluded.v", [&s.key, &s.value])?;
    }
    Ok(())
}

fn apply_conversation(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute("UPDATE conversations SET deleted = 1, hlc = ?1 WHERE id = ?2", params![op.hlc, op.entity_id])?;
        return Ok(());
    }
    #[derive(Deserialize)]
    struct C { #[serde(default)] id: String, #[serde(rename = "bookId", default)] book_id: String, #[serde(default)] title: String, #[serde(rename = "createdAt", default, with = "crate::model::ts")] created_at: i64 }
    let mut c: C = serde_json::from_str(&op.payload)?;
    if c.id.is_empty() {
        c.id = op.entity_id.clone();
    }
    if !c.book_id.is_empty() {
        stub_book(tx, &c.book_id, &op.hlc)?;
    }
    tx.execute(
        "INSERT INTO conversations (id, book_id, title, hlc, created_at) VALUES (?1, NULLIF(?2, ''), ?3, ?4, ?5) \
         ON CONFLICT(id) DO UPDATE SET title = excluded.title, book_id = excluded.book_id, hlc = excluded.hlc, deleted = 0",
        params![c.id, c.book_id, c.title, op.hlc, ts_or_now(c.created_at)],
    )?;
    Ok(())
}

fn apply_message(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute("UPDATE messages SET deleted = 1, hlc = ?1 WHERE id = ?2", params![op.hlc, op.entity_id])?;
        return Ok(());
    }
    #[derive(Deserialize)]
    struct M {
        #[serde(default)] id: String,
        #[serde(rename = "conversationId", default)] conversation_id: String,
        #[serde(default)] role: String,
        #[serde(default)] content: String,
        #[serde(default)] citations: Vec<Value>,
        #[serde(rename = "createdAt", default, with = "crate::model::ts")] created_at: i64,
    }
    let mut m: M = serde_json::from_str(&op.payload)?;
    if m.id.is_empty() {
        m.id = op.entity_id.clone();
    }
    if m.conversation_id.is_empty() {
        return Ok(());
    }
    tx.execute(
        "INSERT INTO conversations (id, book_id, title, hlc, created_at) SELECT ?1, NULL, '', ?2, ?3 WHERE NOT EXISTS (SELECT 1 FROM conversations WHERE id = ?1)",
        params![m.conversation_id, op.hlc, now_ms()],
    )?;
    let role = if ["user", "assistant", "system"].contains(&m.role.as_str()) { m.role.as_str() } else { "assistant" };
    let citations = if m.citations.is_empty() { "[]".to_string() } else { serde_json::to_string(&m.citations)? };
    tx.execute(
        "INSERT INTO messages (id, conversation_id, role, content, citations, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7) \
         ON CONFLICT(id) DO UPDATE SET role = excluded.role, content = excluded.content, citations = excluded.citations, hlc = excluded.hlc, deleted = 0",
        params![m.id, m.conversation_id, role, m.content, citations, op.hlc, ts_or_now(m.created_at)],
    )?;
    Ok(())
}

fn apply_shelf(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute("UPDATE shelves SET deleted = 1, hlc = ?1 WHERE id = ?2", params![op.hlc, op.entity_id])?;
        return Ok(());
    }
    #[derive(Deserialize)]
    struct S { #[serde(default)] id: String, #[serde(default)] name: String, #[serde(default)] position: i64, #[serde(rename = "createdAt", default, with = "crate::model::ts")] created_at: i64 }
    let mut s: S = serde_json::from_str(&op.payload)?;
    if s.id.is_empty() {
        s.id = op.entity_id.clone();
    }
    tx.execute(
        "INSERT INTO shelves (id, name, position, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5) \
         ON CONFLICT(id) DO UPDATE SET name = excluded.name, position = excluded.position, hlc = excluded.hlc, deleted = 0",
        params![s.id, s.name, s.position, op.hlc, ts_or_now(s.created_at)],
    )?;
    Ok(())
}

fn apply_shelf_item(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    #[derive(Deserialize, Default)]
    struct I { #[serde(rename = "shelfId", default)] shelf_id: String, #[serde(rename = "bookId", default)] book_id: String }
    let (mut shelf_id, mut book_id) = match op.entity_id.split_once(':') {
        Some((a, b)) => (a.to_string(), b.to_string()),
        None => (op.entity_id.clone(), String::new()),
    };
    if op.kind != "delete" {
        let i: I = serde_json::from_str(&op.payload)?;
        if !i.shelf_id.is_empty() { shelf_id = i.shelf_id; }
        if !i.book_id.is_empty() { book_id = i.book_id; }
    }
    if shelf_id.is_empty() || book_id.is_empty() {
        return Ok(());
    }
    if op.kind == "delete" {
        tx.execute("UPDATE shelf_items SET deleted = 1, hlc = ?1 WHERE shelf_id = ?2 AND book_id = ?3", params![op.hlc, shelf_id, book_id])?;
        return Ok(());
    }
    stub_book(tx, &book_id, &op.hlc)?;
    // Stub the shelf so an item that lands before its shelf still resolves.
    tx.execute(
        "INSERT INTO shelves (id, name, hlc, created_at) SELECT ?1, '', ?2, ?3 WHERE NOT EXISTS (SELECT 1 FROM shelves WHERE id = ?1)",
        params![shelf_id, op.hlc, now_ms()],
    )?;
    tx.execute(
        "INSERT INTO shelf_items (shelf_id, book_id, hlc, added_at) VALUES (?1, ?2, ?3, ?4) \
         ON CONFLICT(shelf_id, book_id) DO UPDATE SET deleted = 0, hlc = excluded.hlc",
        params![shelf_id, book_id, op.hlc, now_ms()],
    )?;
    Ok(())
}

fn apply_tag(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    #[derive(Deserialize, Default)]
    struct T { #[serde(rename = "bookId", default)] book_id: String, #[serde(default)] name: String }
    let (mut book_id, mut name) = match op.entity_id.split_once(':') {
        Some((a, b)) => (a.to_string(), b.to_string()),
        None => (op.entity_id.clone(), String::new()),
    };
    if op.kind != "delete" {
        let t: T = serde_json::from_str(&op.payload)?;
        if !t.book_id.is_empty() { book_id = t.book_id; }
        if !t.name.is_empty() { name = t.name; }
    }
    if book_id.is_empty() || name.is_empty() {
        return Ok(());
    }
    if op.kind == "delete" {
        tx.execute("UPDATE tags SET deleted = 1, hlc = ?1 WHERE id = ?2", params![op.hlc, op.entity_id])?;
        return Ok(());
    }
    stub_book(tx, &book_id, &op.hlc)?;
    tx.execute(
        "INSERT INTO tags (id, book_id, name, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5) ON CONFLICT(id) DO UPDATE SET deleted = 0, hlc = excluded.hlc",
        params![op.entity_id, book_id, name, op.hlc, now_ms()],
    )?;
    Ok(())
}

// ───────────────────────────── engine ─────────────────────────────

#[derive(Debug, thiserror::Error)]
pub enum SyncError {
    #[error(transparent)]
    Store(#[from] Error),
    #[error(transparent)]
    Net(#[from] NetError),
    #[error("crypto: {0}")]
    Crypto(#[from] crate::crypto::CryptoError),
}

/// One push + pull round. `key = None` sends payloads in the plaintext
/// envelope shape (`n = ""`, `c = base64(plaintext)`), exactly like Go.
pub struct Engine {
    pub client: Client,
    key: Option<Key>,
    device: String,
}

impl Engine {
    pub fn new(store: &mut Store, client: Client, key: Option<Key>) -> Result<Self> {
        let device = store.device_id()?;
        Ok(Engine { client, key, device })
    }

    /// Runs one round; returns `(pushed_ops, pulled_ops)`.
    pub fn sync(&mut self, store: &mut Store) -> std::result::Result<(usize, usize), SyncError> {
        let mut pushed = 0;
        loop {
            let ops = store.outbox(500)?;
            let Some(last) = ops.last() else { break };
            let last_seq = last.seq;
            let wire = self.seal(&ops)?;
            let resp = self.client.push(&self.device, &wire)?;
            let conflicts = self.open_wire(store, &resp.conflicts);
            store.finish_push(last_seq, &conflicts)?;
            pushed += ops.len();
        }
        let mut pulled = 0;
        loop {
            let since = store.cursor()?;
            let resp = self.client.pull(since, 500)?;
            let ops: Vec<RemoteOp> = resp.ops.iter().filter_map(|w| self.open_one(store, &w.op, w.seq)).collect();
            pulled += resp.ops.len();
            store.apply_remote(&ops, resp.next_seq)?;
            if !resp.has_more {
                break;
            }
        }
        store.set_setting("last_sync_at", &crate::model::ts::to_rfc3339(now_ms()))?;
        Ok((pushed, pulled))
    }

    fn seal(&self, ops: &[OutboxOp]) -> std::result::Result<Vec<WireOp>, SyncError> {
        ops.iter()
            .map(|op| {
                let payload = match &self.key {
                    Some(k) => k.seal(op.op_id.as_bytes(), op.payload.as_bytes())?,
                    None => Envelope { v: 1, n: String::new(), c: B64.encode(op.payload.as_bytes()) },
                };
                Ok(WireOp { op_id: op.op_id.clone(), device_id: self.device.clone(), entity: op.entity.clone(), entity_id: op.entity_id.clone(), hlc: op.hlc.clone(), kind: op.kind.clone(), payload })
            })
            .collect()
    }

    fn open_payload(&self, op_id: &str, env: &Envelope) -> std::result::Result<String, String> {
        let bytes = match &self.key {
            Some(k) => k.open(env, op_id.as_bytes()).map_err(|e| e.to_string())?,
            None => B64.decode(&env.c).map_err(|e| e.to_string())?,
        };
        String::from_utf8(bytes).map_err(|e| e.to_string())
    }

    fn open_one(&self, store: &Store, w: &WireOp, seq: i64) -> Option<RemoteOp> {
        match self.open_payload(&w.op_id, &w.payload) {
            Ok(payload) => Some(RemoteOp { seq, op_id: w.op_id.clone(), device_id: w.device_id.clone(), entity: w.entity.clone(), entity_id: w.entity_id.clone(), hlc: w.hlc.clone(), kind: w.kind.clone(), payload }),
            Err(e) => {
                store.record_skip(&w.op_id, &w.entity, &w.entity_id, &format!("decrypt failed: {e}"));
                None
            }
        }
    }

    fn open_wire(&self, store: &Store, ops: &[WireOp]) -> Vec<RemoteOp> {
        ops.iter().filter_map(|w| self.open_one(store, w, 0)).collect()
    }
}

#[cfg(test)]
mod tests;
