import { describe, expect, it } from "vitest";
import { createEnv, login } from "./env";
import { runDailyCleanup } from "../src/cleanup";

function insertOldOp(env: ReturnType<typeof createEnv>, email: string, opId: string, now: number) {
  const user = env.db.prepare("SELECT id FROM users WHERE email = ?").get(email) as { id: string };
  const hlc = "0000000000000001-00000001@01TESTDEVICE00000000000000";
  env.db
    .prepare(
      `INSERT INTO ops (user_id, seq, op_id, device_id, entity_type, entity_id, hlc, kind, payload, created_at)
       VALUES (?, 1, ?, '01TESTDEVICE00000000000000', 'setting', 'k', ?, 'upsert', '{}', ?)`,
    )
    .run(user.id, opId, hlc, now - 181 * 24 * 60 * 60 * 1000);
}

describe("cleanup", () => {
  it("purges old ops per active device floor and ignores revoked devices", async () => {
    const env = createEnv();
    const now = Date.now();
    const deviceAA = "01CLEANDEVICEA00000000000";
    const deviceB = "01CLEANDEVICEB00000000000";
    const deviceC = "01CLEANDEVICEC00000000000";
    await login(env, "a@t.dev", deviceAA);
    await login(env, "b@t.dev", deviceB);
    await login(env, "c@t.dev", deviceC);
    insertOldOp(env, "a@t.dev", "01OLDOPA000000000000000000", now);
    insertOldOp(env, "b@t.dev", "01OLDOPB000000000000000000", now);
    insertOldOp(env, "c@t.dev", "01OLDOPC000000000000000000", now);

    env.db.prepare("UPDATE devices SET last_seq = 1 WHERE id = ?").run(deviceAA);
    env.db.prepare("UPDATE devices SET last_seq = 0 WHERE id = ?").run(deviceB);
    env.db.prepare("UPDATE devices SET revoked = 1 WHERE id = ?").run(deviceC);

    await runDailyCleanup(env.DB, now);
    const remaining = env.db.prepare("SELECT op_id FROM ops ORDER BY op_id").all() as { op_id: string }[];
    expect(remaining.map((r) => r.op_id)).toEqual(["01OLDOPB000000000000000000"]);
  });
});
