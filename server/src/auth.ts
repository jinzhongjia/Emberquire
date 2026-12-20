import { Hono } from "hono";
import { z } from "zod";
import { zValidator } from "@hono/zod-validator";
import { createMiddleware } from "hono/factory";
import type { Env, Vars } from "./index";

const CODE_TTL_MS = 10 * 60 * 1000;
const CODE_MAX_ATTEMPTS = 5;
const ACCESS_TTL_MS = 30 * 60 * 1000;
const REFRESH_TTL_MS = 30 * 24 * 60 * 60 * 1000;

export async function sha256Hex(text: string): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

function randomToken(bytes = 32): string {
  const buf = new Uint8Array(bytes);
  crypto.getRandomValues(buf);
  return [...buf].map((b) => b.toString(16).padStart(2, "0")).join("");
}

function randomCode(): string {
  const limit = Math.floor(0x100000000 / 1000000) * 1000000;
  const buf = new Uint32Array(1);
  let value = 0;
  do {
    crypto.getRandomValues(buf);
    value = buf[0];
  } while (value >= limit);
  return String(value % 1000000).padStart(6, "0");
}

const CODE_REQUESTS_PER_HOUR = 5;
const CODE_WINDOW_MS = 60 * 60 * 1000;

// allowCodeRequest enforces at most 5 login-code requests per email per
// hour even when the optional Workers rate-limit binding is absent.
async function allowCodeRequest(db: D1Database, email: string, now: number): Promise<boolean> {
  const row = await db
    .prepare("SELECT window_start, count FROM auth_requests WHERE email = ?")
    .bind(email)
    .first<{ window_start: number; count: number }>();
  if (!row || now - row.window_start >= CODE_WINDOW_MS) {
    await db
      .prepare(
        `INSERT INTO auth_requests (email, window_start, count) VALUES (?, ?, 1)
         ON CONFLICT(email) DO UPDATE SET window_start = excluded.window_start, count = 1`,
      )
      .bind(email, now)
      .run();
    return true;
  }
  if (row.count >= CODE_REQUESTS_PER_HOUR) return false;
  await db.prepare("UPDATE auth_requests SET count = count + 1 WHERE email = ?").bind(email).run();
  return true;
}

const platforms = ["macos", "windows", "linux", "ios", "android", "web", "eink"] as const;

const Email = z.string().trim().email().max(320).transform((value) => value.toLowerCase());
const CodeBody = z.object({ email: Email });
const VerifyBody = z.object({
  email: Email,
  code: z.string().regex(/^[0-9]{6}$/),
  device: z.object({
    id: z.string().min(10).max(40),
    name: z.string().min(1).max(120),
    platform: z.enum(platforms),
  }),
});
const RefreshBody = z.object({ refresh_token: z.string().min(32).max(256) });
const KeyBody = z.object({
  kdf_salt: z.string().min(8).max(64),
  wrapped_key: z.string().min(8).max(512),
  key_check: z.string().min(8).max(64),
});

async function issueSession(db: D1Database, userId: string, deviceId: string, now: number) {
  const access = randomToken(32);
  const refresh = randomToken(48);
  await db
    .prepare(
      `INSERT INTO sessions (id, user_id, device_id, refresh_hash, access_expires_at, expires_at, created_at)
       VALUES (?, ?, ?, ?, ?, ?, ?)`,
    )
    .bind(await sha256Hex(access), userId, deviceId, await sha256Hex(refresh),
      now + ACCESS_TTL_MS, now + REFRESH_TTL_MS, now)
    .run();
  return { access_token: access, refresh_token: refresh, expires_in: ACCESS_TTL_MS / 1000 };
}

async function sendCode(env: Env, email: string, code: string): Promise<boolean> {
  if (!env.RESEND_API_KEY) return false;
  const resp = await fetch("https://api.resend.com/emails", {
    method: "POST",
    headers: {
      authorization: `Bearer ${env.RESEND_API_KEY}`,
      "content-type": "application/json",
    },
    body: JSON.stringify({
      from: "login@emberquire.app",
      to: email,
      subject: "Emberquire login code",
      text: `Your Emberquire login code is ${code}. It expires in 10 minutes.`,
    }),
  });
  return resp.ok;
}

export const authRoutes = new Hono<{ Bindings: Env; Variables: Vars }>();

authRoutes.post("/code", zValidator("json", CodeBody), async (c) => {
  const { email } = c.req.valid("json");
  const devMode = c.env.DEV_CODES === "1";
  if (!c.env.RESEND_API_KEY && !devMode) {
    return c.json({ error: "email_not_configured" }, 503);
  }
  if (c.env.RATE && (await c.env.RATE.limit({ key: `code:${email}` })).success === false) {
    return c.json({ error: "rate_limited" }, 429);
  }
  const db = c.env.DB;
  const now = Date.now();
  if (!(await allowCodeRequest(db, email, now))) {
    return c.json({ error: "rate_limited" }, 429);
  }
  const code = randomCode();
  await db
    .prepare("INSERT OR REPLACE INTO auth_codes (email, code_hash, expires_at, attempts) VALUES (?, ?, ?, 0)")
    .bind(email, await sha256Hex(code + email), now + CODE_TTL_MS)
    .run();
  const sent = await sendCode(c.env, email, code);
  if (!sent) {
    if (!devMode) {
      await db.prepare("DELETE FROM auth_codes WHERE email = ?").bind(email).run();
      return c.json({ error: "email_send_failed" }, 502);
    }
    // Explicit local dev/test mode only: DEV_CODES=1 without a mail provider.
    return c.json({ ok: true, dev_code: code });
  }
  return c.json({ ok: true });
});

authRoutes.post("/verify", zValidator("json", VerifyBody), async (c) => {
  const { email, code, device } = c.req.valid("json");
  const db = c.env.DB;
  if (c.env.RATE && (await c.env.RATE.limit({ key: `verify:${email}` })).success === false) {
    return c.json({ error: "rate_limited" }, 429);
  }
  const now = Date.now();
  const codeHash = await sha256Hex(code + email);
  const row = await db
    .prepare("SELECT code_hash, expires_at, attempts FROM auth_codes WHERE email = ? AND code_hash = ?")
    .bind(email, codeHash)
    .first<{ code_hash: string; expires_at: number; attempts: number }>();
  if (!row) {
    await db
      .prepare("UPDATE auth_codes SET attempts = attempts + 1 WHERE email = ?")
      .bind(email)
      .run();
    return c.json({ error: "bad_code" }, 401);
  }
  if (row.expires_at < now || row.attempts >= CODE_MAX_ATTEMPTS) {
    return c.json({ error: "code_expired" }, 401);
  }
  // Claim the code atomically; concurrent verifies cannot both succeed.
  const claimed = await db
    .prepare("DELETE FROM auth_codes WHERE email = ? AND code_hash = ? AND expires_at >= ? AND attempts < ?")
    .bind(email, codeHash, now, CODE_MAX_ATTEMPTS)
    .run();
  if ((claimed.meta?.changes ?? 0) !== 1) return c.json({ error: "code_expired" }, 401);

  let user = await db
    .prepare("SELECT id FROM users WHERE email = ?")
    .bind(email)
    .first<{ id: string }>();
  if (!user) {
    const id = crypto.randomUUID();
    await db
      .prepare("INSERT INTO users (id, email, created_at) VALUES (?, ?, ?)")
      .bind(id, email, now)
      .run();
    user = { id };
  }

  const existing = await db
    .prepare("SELECT revoked FROM devices WHERE id = ? AND user_id = ?")
    .bind(device.id, user.id)
    .first<{ revoked: number }>();
  if (existing?.revoked) return c.json({ error: "device_revoked" }, 403);
  await db
    .prepare(
      `INSERT INTO devices (id, user_id, name, platform, last_seen_at) VALUES (?, ?, ?, ?, ?)
       ON CONFLICT(user_id, id) DO UPDATE SET name = excluded.name, platform = excluded.platform, last_seen_at = excluded.last_seen_at`,
    )
    .bind(device.id, user.id, device.name, device.platform, now)
    .run();

  const tokens = await issueSession(db, user.id, device.id, now);
  return c.json({ user_id: user.id, ...tokens });
});

authRoutes.post("/refresh", zValidator("json", RefreshBody), async (c) => {
  const { refresh_token } = c.req.valid("json");
  const db = c.env.DB;
  const now = Date.now();
  const hash = await sha256Hex(refresh_token);
  const session = await db
    .prepare("SELECT id, user_id, device_id, expires_at, revoked FROM sessions WHERE refresh_hash = ?")
    .bind(hash)
    .first<{ id: string; user_id: string; device_id: string; expires_at: number; revoked: number }>();
  if (session && !session.revoked && session.expires_at > now) {
    const access = randomToken(32);
    const refresh = randomToken(48);
    await db
      .prepare(
        `UPDATE sessions SET id = ?, refresh_hash = ?, prev_refresh_hash = ?, access_expires_at = ?, expires_at = ? WHERE id = ?`,
      )
      .bind(await sha256Hex(access), await sha256Hex(refresh), hash, now + ACCESS_TTL_MS, now + REFRESH_TTL_MS, session.id)
      .run();
    return c.json({ access_token: access, refresh_token: refresh, expires_in: ACCESS_TTL_MS / 1000 });
  }
  // Reuse of a rotated refresh token revokes the whole device.
  const stale = await db
    .prepare("SELECT id, device_id, user_id FROM sessions WHERE prev_refresh_hash = ?")
    .bind(hash)
    .first<{ id: string; device_id: string; user_id: string }>();
  if (stale) {
    await db.prepare("UPDATE devices SET revoked = 1 WHERE id = ? AND user_id = ?").bind(stale.device_id, stale.user_id).run();
    await db.prepare("UPDATE sessions SET revoked = 1 WHERE device_id = ? AND user_id = ?").bind(stale.device_id, stale.user_id).run();
    return c.json({ error: "token_reuse_detected" }, 403);
  }
  return c.json({ error: "invalid_refresh" }, 401);
});

authRoutes.post("/logout", async (c) => {
  const auth = c.req.header("authorization");
  const token = auth?.startsWith("Bearer ") ? auth.slice(7) : "";
  if (token) {
    await c.env.DB
      .prepare("UPDATE sessions SET revoked = 1 WHERE id = ?")
      .bind(await sha256Hex(token))
      .run();
  }
  return c.json({ ok: true });
});

export const requireAuth = createMiddleware<{ Bindings: Env; Variables: Vars }>(async (c, next) => {
  const auth = c.req.header("authorization");
  if (!auth?.startsWith("Bearer ")) return c.json({ error: "unauthorized" }, 401);
  const id = await sha256Hex(auth.slice(7));
  const session = await c.env.DB
    .prepare(
      `SELECT s.user_id, s.device_id, s.access_expires_at, d.revoked AS device_revoked
       FROM sessions s JOIN devices d ON d.id = s.device_id AND d.user_id = s.user_id
       WHERE s.id = ? AND s.revoked = 0`,
    )
    .bind(id)
    .first<{ user_id: string; device_id: string; access_expires_at: number; device_revoked: number }>();
  if (!session) return c.json({ error: "unauthorized" }, 401);
  if (session.device_revoked) return c.json({ error: "device_revoked" }, 403);
  if (session.access_expires_at < Date.now()) return c.json({ error: "token_expired" }, 401);
  c.set("user", { id: session.user_id, deviceId: session.device_id });
  await next();
});

// The client uploads wrapped_key material once E2EE is enabled; the server
// only stores opaque bytes and never sees the passphrase.
export const deviceRoutes = new Hono<{ Bindings: Env; Variables: Vars }>();

interface DeviceRow {
  id: string;
  name: string;
  platform: string;
  last_seen_at: number;
  revoked: number;
}

// GET /devices returns active devices for the signed-in user, marking the
// device that owns the current access token.
deviceRoutes.get("/", async (c) => {
  const user = c.get("user");
  const { results } = await c.env.DB
    .prepare(
      "SELECT id, name, platform, last_seen_at, revoked FROM devices WHERE user_id = ? AND revoked = 0 ORDER BY last_seen_at DESC, id",
    )
    .bind(user.id)
    .all<DeviceRow>();
  return c.json({
    devices: results.map((row) => ({
      id: row.id,
      name: row.name,
      platform: row.platform,
      last_seen_at: row.last_seen_at,
      current: row.id === user.deviceId,
    })),
  });
});

// POST /devices/:id/revoke signs out another device and invalidates its
// sessions immediately. Revoking the current device is refused; use logout.
deviceRoutes.post("/:id/revoke", async (c) => {
  const user = c.get("user");
  const id = c.req.param("id");
  if (id === user.deviceId) return c.json({ error: "cannot_revoke_current" }, 400);
  const device = await c.env.DB
    .prepare("SELECT id FROM devices WHERE id = ? AND user_id = ? AND revoked = 0")
    .bind(id, user.id)
    .first<{ id: string }>();
  if (!device) return c.json({ error: "device_not_found" }, 404);
  await c.env.DB
    .prepare("UPDATE devices SET revoked = 1 WHERE id = ? AND user_id = ?")
    .bind(id, user.id)
    .run();
  await c.env.DB
    .prepare("UPDATE sessions SET revoked = 1 WHERE device_id = ? AND user_id = ?")
    .bind(id, user.id)
    .run();
  return c.json({ ok: true });
});

export const keyRoutes = new Hono<{ Bindings: Env; Variables: Vars }>();
keyRoutes.put("/key", zValidator("json", KeyBody), async (c) => {
  const user = c.get("user");
  const body = c.req.valid("json");
  const db = c.env.DB;
  const result = await db
    .prepare("UPDATE users SET e2ee = 1, kdf_salt = ?, wrapped_key = ?, key_check = ? WHERE id = ? AND e2ee = 0")
    .bind(body.kdf_salt, body.wrapped_key, body.key_check, user.id)
    .run();
  if ((result.meta?.changes ?? 0) === 0) return c.json({ error: "key_exists" }, 409);
  // First-time E2EE activation drops historical plaintext ops/entities;
  // the enabling client immediately uploads an encrypted snapshot.
  await db.prepare("DELETE FROM ops WHERE user_id = ?").bind(user.id).run();
  await db.prepare("DELETE FROM entities WHERE user_id = ?").bind(user.id).run();
  return c.json({ ok: true });
});
keyRoutes.get("/key", async (c) => {
  const user = c.get("user");
  const row = await c.env.DB
    .prepare("SELECT e2ee, kdf_salt, wrapped_key, key_check FROM users WHERE id = ?")
    .bind(user.id)
    .first();
  return c.json(row ?? { e2ee: 0 });
});
