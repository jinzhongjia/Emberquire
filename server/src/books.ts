import { Hono } from "hono";
import type { Env, Vars } from "./index";

const MAX_BOOK_BYTES = 200 * 1024 * 1024;
const formats = new Set(["epub", "pdf", "txt", "md", "html", "mobi", "fb2", "azw3", "cbz", "cbr"]);

export const bookRoutes = new Hono<{ Bindings: Env; Variables: Vars }>();

bookRoutes.put("/:hash", async (c) => {
  const user = c.get("user");
  const hash = c.req.param("hash");
  if (!/^[0-9a-f]{64}$/.test(hash)) return c.json({ error: "bad_hash" }, 400);

  const size = Number(c.req.header("content-length") ?? "0");
  if (size <= 0 || size > MAX_BOOK_BYTES) return c.json({ error: "bad_size" }, 413);

  const format = c.req.query("format") ?? "unknown";
  if (!formats.has(format)) return c.json({ error: "bad_format" }, 400);

  const db = c.env.DB;
  const account = await db
    .prepare("SELECT quota_bytes FROM users WHERE id = ?")
    .bind(user.id)
    .first<{ quota_bytes: number }>();
  const used = await db
    .prepare("SELECT COALESCE(SUM(size), 0) AS used FROM books WHERE user_id = ? AND deleted = 0")
    .bind(user.id)
    .first<{ used: number }>();
  const existingRow = await db
    .prepare("SELECT size FROM books WHERE user_id = ? AND hash = ? AND deleted = 0")
    .bind(user.id, hash)
    .first<{ size: number }>();
  if (!existingRow && (used?.used ?? 0) + size > (account?.quota_bytes ?? 0)) {
    return c.json({ error: "quota_exceeded" }, 413);
  }

  const key = `books/${user.id}/${hash}`;
  const existing = await c.env.BUCKET.head(key);
  if (!existing) {
    const stored = await c.env.BUCKET.put(key, c.req.raw.body, {
      httpMetadata: { contentType: "application/octet-stream" },
      sha256: hash,
    });
    if (!stored) return c.json({ error: "hash_mismatch" }, 400);
  }
  await db
    .prepare(
      `INSERT INTO books (user_id, hash, size, format, r2_key, created_at) VALUES (?, ?, ?, ?, ?, ?)
       ON CONFLICT(user_id, hash) DO UPDATE SET size = excluded.size, format = excluded.format, r2_key = excluded.r2_key, deleted = 0`,
    )
    .bind(user.id, hash, size, format, key, Date.now())
    .run();
  return c.json({ ok: true, dedup: !!existing }, existing ? 200 : 201);
});

bookRoutes.get("/:hash", async (c) => {
  const user = c.get("user");
  const hash = c.req.param("hash");
  if (!/^[0-9a-f]{64}$/.test(hash)) return c.json({ error: "bad_hash" }, 400);
  const key = `books/${user.id}/${hash}`;
  const obj = await c.env.BUCKET.get(key, { range: c.req.raw.headers });
  if (!obj) return c.json({ error: "not_found" }, 404);

  const headers = new Headers();
  headers.set("etag", obj.httpEtag);
  headers.set("accept-ranges", "bytes");
  headers.set("content-type", "application/octet-stream");
  if (obj.size) headers.set("content-length", String(obj.size));
  return new Response(obj.body, { status: 200, headers });
});
