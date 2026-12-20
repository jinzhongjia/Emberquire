import type { Env } from "./index";

const TOMBSTONE_DAYS = 180;

// runDailyCleanup drops expired auth codes and sessions, and purges op-log
// entries older than the tombstone window that every device has already
// pulled past (min(devices.last_seq)).
export async function runDailyCleanup(db: Env["DB"], now = Date.now()): Promise<void> {
  await db.prepare("DELETE FROM auth_codes WHERE expires_at < ?").bind(now).run();
  await db.prepare("DELETE FROM auth_requests WHERE window_start < ?").bind(now - 24 * 60 * 60 * 1000).run();
  await db.prepare("DELETE FROM sessions WHERE expires_at < ? OR (revoked = 1 AND created_at < ?)")
    .bind(now, now - 30 * 24 * 60 * 60 * 1000)
    .run();

  const cutoff = now - TOMBSTONE_DAYS * 24 * 60 * 60 * 1000;
  // Per-user floor: only ops every active device of that user has pulled
  // are purged. Revoked devices no longer block cleanup.
  await db
    .prepare(
      `DELETE FROM ops
        WHERE created_at < ?
          AND (
            (SELECT MIN(d.last_seq) FROM devices d
              WHERE d.user_id = ops.user_id AND d.revoked = 0) IS NULL
            OR seq <= (SELECT MIN(d.last_seq) FROM devices d
                        WHERE d.user_id = ops.user_id AND d.revoked = 0)
          )`,
    )
    .bind(cutoff)
    .run();
}
