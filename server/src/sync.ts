import { Hono } from "hono";
import { z } from "zod";
import { zValidator } from "@hono/zod-validator";
import type { Env, Vars } from "./index";

const Envelope = z.object({
  v: z.literal(1),
  n: z.string().max(64),
  c: z.string().max(64 * 1024),
});

const WireOp = z.object({
  op_id: z.string().min(10).max(40),
  device_id: z.string().min(10).max(40),
  entity: z.enum([
    "book", "progress", "annotation", "note", "bookmark",
    "conversation", "message", "shelf", "shelf_item", "tag", "setting",
  ]),
  entity_id: z.string().min(1).max(128),
  hlc: z.string().regex(/^[0-9a-f]{16}-[0-9a-f]{8}@[0-9A-Z]{26}$/),
  kind: z.enum(["upsert", "delete"]),
  payload: Envelope,
});

const PushBody = z.object({
  device_id: z.string().min(10).max(40),
  ops: z.array(WireOp).min(1).max(500),
});

export const syncRoutes = new Hono<{ Bindings: Env; Variables: Vars }>();

syncRoutes.post("/push", zValidator("json", PushBody), async (c) => {
  const user = c.get("user");
  const body = c.req.valid("json");
  const db = c.env.DB;

  if (c.env.RATE && (await c.env.RATE.limit({ key: `push:${user.id}` })).success === false) {
    return c.json({ error: "rate_limited" }, 429);
  }
  if (body.device_id !== user.deviceId) return c.json({ error: "device_mismatch" }, 403);

  const dev = await db
    .prepare("SELECT revoked FROM devices WHERE id = ? AND user_id = ?")
    .bind(body.device_id, user.id)
    .first<{ revoked: number }>();
  if (!dev || dev.revoked) return c.json({ error: "device_revoked" }, 403);

  for (const op of body.ops) {
    if (op.device_id !== user.deviceId || !op.hlc.endsWith(`@${user.deviceId}`)) {
      return c.json({ error: "device_mismatch" }, 403);
    }
  }
  const account = await db
    .prepare("SELECT e2ee FROM users WHERE id = ?")
    .bind(user.id)
    .first<{ e2ee: number }>();
  if ((account?.e2ee ?? 0) !== 0 && body.ops.some((op) => op.payload.n === "")) {
    return c.json({ error: "e2ee_required" }, 409);
  }

  const row = await db
    .prepare("SELECT seq FROM sync_seqs WHERE user_id = ?")
    .bind(user.id)
    .first<{ seq: number }>();
  const maxOp = await db
    .prepare("SELECT COALESCE(MAX(seq), 0) AS seq FROM ops WHERE user_id = ?")
    .bind(user.id)
    .first<{ seq: number }>();
  const cursor = Math.max(row?.seq ?? 0, maxOp?.seq ?? 0);
  if (cursor > (row?.seq ?? 0)) {
    await db
      .prepare(
        `INSERT INTO sync_seqs (user_id, seq) VALUES (?, ?)
         ON CONFLICT(user_id) DO UPDATE SET seq = MAX(sync_seqs.seq, excluded.seq)`,
      )
      .bind(user.id, cursor)
      .run();
  }
  let lastSeq = cursor;
  const conflicts: unknown[] = [];
  let accepted = 0;
  const now = Date.now();

  for (const op of body.ops) {
    const dup = await db
      .prepare("SELECT 1 FROM ops WHERE user_id = ? AND op_id = ?")
      .bind(user.id, op.op_id)
      .first();
    if (dup) continue;

    // Allocate the next sequence atomically so concurrent pushes from
    // different devices cannot collide on the same seq.
    const allocated = await db
      .prepare(
        `INSERT INTO sync_seqs (user_id, seq) VALUES (?, 1)
         ON CONFLICT(user_id) DO UPDATE SET seq = sync_seqs.seq + 1
         RETURNING seq`,
      )
      .bind(user.id)
      .first<{ seq: number }>();
    if (!allocated) throw new Error("seq allocation failed");
    const seq = allocated.seq;
    const payload = JSON.stringify(op.payload);
    const [inserted] = await db.batch([
      db
        .prepare(
          `INSERT OR IGNORE INTO ops (user_id, seq, op_id, device_id, entity_type, entity_id, hlc, kind, payload, created_at)
           VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
        )
        .bind(user.id, seq, op.op_id, op.device_id, op.entity, op.entity_id,
          op.hlc, op.kind, payload, now),
      db
        .prepare(
          `INSERT INTO entities (user_id, entity_type, entity_id, hlc, deleted, payload, updated_at)
           VALUES (?, ?, ?, ?, ?, ?, ?)
           ON CONFLICT(user_id, entity_type, entity_id)
           DO UPDATE SET hlc = excluded.hlc, deleted = excluded.deleted,
                         payload = excluded.payload, updated_at = excluded.updated_at
           WHERE excluded.hlc > entities.hlc`,
        )
        .bind(user.id, op.entity, op.entity_id, op.hlc,
          op.kind === "delete" ? 1 : 0, payload, now),
    ]);
    if ((inserted.meta?.changes ?? 1) === 0) continue;
    lastSeq = Math.max(lastSeq, seq);
    const cur = await db
      .prepare(
        "SELECT hlc, payload FROM entities WHERE user_id = ? AND entity_type = ? AND entity_id = ?",
      )
      .bind(user.id, op.entity, op.entity_id)
      .first<{ hlc: string; payload: string }>();
    if (!cur || cur.hlc !== op.hlc || cur.payload !== payload) {
      if (cur) conflicts.push({ ...op, hlc: cur.hlc, payload: JSON.parse(cur.payload) });
    }
    accepted += 1;
  }

  await db
    .prepare("UPDATE devices SET last_seq = MAX(last_seq, ?), last_seen_at = ? WHERE id = ? AND user_id = ?")
    .bind(lastSeq, now, body.device_id, user.id)
    .run();

  if (c.env.LIVE) {
    const hub = c.env.LIVE.get(c.env.LIVE.idFromName(user.id));
    c.executionCtx.waitUntil(hub.fetch("https://hub/notify", {
      method: "POST",
      body: JSON.stringify({ seq: lastSeq }),
    }));
  }

  return c.json({ cursor, next_seq: lastSeq, accepted, conflicts });
});

syncRoutes.get("/pull", async (c) => {
  const user = c.get("user");
  const since = Math.max(0, Number(c.req.query("since") ?? 0) || 0);
  const limit = Math.min(1000, Math.max(1, Number(c.req.query("limit") ?? 500) || 500));

  const { results } = await c.env.DB
    .prepare(
      `SELECT seq, op_id, device_id, entity_type, entity_id, hlc, kind, payload
         FROM ops WHERE user_id = ? AND seq > ? ORDER BY seq LIMIT ?`,
    )
    .bind(user.id, since, limit)
    .all<{ seq: number; payload: string; entity_type: string; [k: string]: unknown }>();

  const ops = results.map((r) => ({ ...r, entity: r.entity_type, payload: JSON.parse(r.payload) }));
  const next = results.length ? results[results.length - 1].seq : since;
  return c.json({ ops, next_seq: next, has_more: results.length === limit });
});
