import type { Env } from "./index";

const TOMBSTONE_DAYS = 180;

// runDailyCleanup drops expired auth codes and sessions, and purges op-log
// entries older than the tombstone window that every device has already
// pulled past (min(devices.last_seq)).
export async function runDailyCleanup(db: Env["DB"], now = Date.now()): Promise<void> {
  await db.prepare("DELETE FROM auth_codes WHERE expires_at < ?").bind(now).run();
  await db.prepare("DELETE FROM sessions WHERE expires_at < ? OR (revoked = 1 AND created_at < ?)")
    .bind(now, now - 30 * 24 * 60 * 60 * 1000)
    .run();

  const minSeq = await db
    .prepare("SELECT MIN(last_seq) AS m FROM devices")
    .first<{ m: number | null }>();
  const floor = minSeq?.m ?? 0;
  await db
    .prepare("DELETE FROM ops WHERE created_at < ? AND seq <= ?")
    .bind(now - TOMBSTONE_DAYS * 24 * 60 * 60 * 1000, floor)
    .run();
}
