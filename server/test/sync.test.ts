import { describe, expect, it } from "vitest";
import { bearer, call, createEnv, login } from "./env";

const DEVICE = "01TESTDEVICE00000000000000";

function op(seq: number, overrides: Partial<Record<string, unknown>> = {}) {
  return {
    op_id: `01OP${String(seq).padStart(22, "0")}`,
    device_id: DEVICE,
    entity: "progress",
    entity_id: "book-1",
    hlc: `00000000000000${String(10 + seq)}-00000001@${DEVICE}`,
    kind: "upsert",
    payload: { v: 1, n: "bm9uY2U=", c: `Y2lwaGVy${seq}` },
    ...overrides,
  };
}

async function push(env: Parameters<typeof call>[0], token: string, ops: unknown[]) {
  const resp = await call(env, "/v1/sync/push", {
    method: "POST",
    headers: { "content-type": "application/json", authorization: `Bearer ${token}` },
    body: JSON.stringify({ device_id: DEVICE, ops }),
  });
  return { status: resp.status, body: (await resp.json()) as Record<string, unknown> };
}

describe("sync", () => {
  it("pushes ops and pulls them back with seqs", async () => {
    const env = createEnv();
    const token = await login(env, "a@t.dev", DEVICE);
    const { status, body } = await push(env, token, [op(1), op(2)]);
    expect(status).toBe(200);
    expect(body.cursor).toBe(0);
    expect(body.next_seq).toBe(2);
    expect(body.accepted).toBe(2);

    const pull = await call(env, "/v1/sync/pull?since=0", bearer(token));
    const out = (await pull.json()) as { ops: { seq: number; op_id: string }[]; next_seq: number };
    expect(out.ops.map((o) => o.op_id)).toEqual([op(1).op_id, op(2).op_id]);
    expect(out.ops[0].seq).toBe(1);
    expect(out.next_seq).toBe(2);
  });

  it("accepts bookmark and shelf membership ops", async () => {
    const env = createEnv();
    const token = await login(env, "a@t.dev", DEVICE);
    const { status, body } = await push(env, token, [
      op(1, { entity: "bookmark", entity_id: "01BOOKMARK0000000000000000" }),
      op(2, { entity: "shelf_item", entity_id: "01SHELF000000000000000000:01BOOKMARK0000000000000000" }),
    ]);
    expect(status).toBe(200);
    expect(body.accepted).toBe(2);
  });

  it("concurrent pushes allocate distinct sequence numbers", async () => {
    const env = createEnv();
    const token = await login(env, "a@t.dev", DEVICE);
    const [first, second] = await Promise.all([
      push(env, token, [op(10)]),
      push(env, token, [op(11)]),
    ]);
    expect(first.status).toBe(200);
    expect(second.status).toBe(200);
    const pull = await call(env, "/v1/sync/pull?since=0", bearer(token));
    const out = (await pull.json()) as { ops: { seq: number; op_id: string }[] };
    expect(out.ops).toHaveLength(2);
    expect(new Set(out.ops.map((o) => o.seq)).size).toBe(2);
  });

  it("deduplicates by op_id", async () => {
    const env = createEnv();
    const token = await login(env, "a@t.dev", DEVICE);
    await push(env, token, [op(1)]);
    const { body } = await push(env, token, [op(1), op(3)]);
    expect(body.accepted).toBe(1);
    expect(body.next_seq).toBe(2);
  });

  it("reports conflicts when an older hlc loses", async () => {
    const env = createEnv();
    const token = await login(env, "a@t.dev", DEVICE);
    await push(env, token, [op(1, { hlc: `00000000000000ff-00000001@${DEVICE}` })]);
    const { body } = await push(env, token, [
      op(2, { hlc: `0000000000000001-00000001@${DEVICE}` }),
    ]);
    const conflicts = body.conflicts as { hlc: string }[];
    expect(conflicts).toHaveLength(1);
    expect(conflicts[0].hlc).toBe(`00000000000000ff-00000001@${DEVICE}`);
  });

  it("rejects ops from another device_id", async () => {
    const env = createEnv();
    const token = await login(env, "a@t.dev", DEVICE);
    const resp = await call(env, "/v1/sync/push", {
      method: "POST",
      headers: { "content-type": "application/json", authorization: `Bearer ${token}` },
      body: JSON.stringify({ device_id: "01OTHERDEVICE000000000000", ops: [op(1)] }),
    });
    expect(resp.status).toBe(403);
  });

  it("refresh rotates tokens and reuse revokes the device", async () => {
    const env = createEnv();
    const codeResp = await call(env, "/v1/auth/code", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ email: "r@t.dev" }),
    });
    const { dev_code } = (await codeResp.json()) as { dev_code: string };
    const verify = await call(env, "/v1/auth/verify", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        email: "r@t.dev",
        code: dev_code,
        device: { id: DEVICE, name: "t", platform: "macos" },
      }),
    });
    const tokens = (await verify.json()) as { access_token: string; refresh_token: string };

    const refresh = await call(env, "/v1/auth/refresh", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ refresh_token: tokens.refresh_token }),
    });
    expect(refresh.status).toBe(200);
    const rotated = (await refresh.json()) as { refresh_token: string };
    expect(rotated.refresh_token).not.toBe(tokens.refresh_token);

    const reuse = await call(env, "/v1/auth/refresh", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ refresh_token: tokens.refresh_token }),
    });
    expect(reuse.status).toBe(403);

    const pull = await call(env, "/v1/sync/pull", bearer(tokens.access_token));
    expect([401, 403]).toContain(pull.status);
  });
});

describe("e2ee and device isolation", () => {
  it("requires encrypted envelopes once e2ee is enabled", async () => {
    const env = createEnv();
    const token = await login(env, "e@t.dev", DEVICE);
    const before = await push(env, token, [op(1)]);
    expect(before.status).toBe(200);
    const keyBody = { kdf_salt: "c2FsdHNhbHRzYWx0", wrapped_key: "d3JhcHBlZC1rZXk=", key_check: "Y2hlY2tzdW0xMjM0" };
    const putKey = await call(env, "/v1/account/key", {
      method: "PUT",
      headers: { "content-type": "application/json", ...bearer(token).headers },
      body: JSON.stringify(keyBody),
    });
    expect(putKey.status).toBe(200);
    const history = await call(env, "/v1/sync/pull?since=0", bearer(token));
    expect(((await history.json()) as { ops: unknown[] }).ops).toEqual([]);
    const overwrite = await call(env, "/v1/account/key", {
      method: "PUT",
      headers: { "content-type": "application/json", ...bearer(token).headers },
      body: JSON.stringify(keyBody),
    });
    expect(overwrite.status).toBe(409);

    const rejected = await push(env, token, [op(2, { payload: { v: 1, n: "", c: "cGxhaW50ZXh0" } })]);
    expect(rejected.status).toBe(409);
    expect(rejected.body.error).toBe("e2ee_required");
    const pull = await call(env, "/v1/sync/pull?since=0", bearer(token));
    const out = (await pull.json()) as { ops: unknown[] };
    expect(out.ops).toEqual([]);

    const accepted = await push(env, token, [op(3)]);
    expect(accepted.status).toBe(200);
    expect(accepted.body.next_seq).toBe(2);
  });

  it("keeps device rows and revocations isolated per account", async () => {
    const env = createEnv();
    const tokenA = await login(env, "a@t.dev", DEVICE);
    const tokenB = await login(env, "b@t.dev", DEVICE);
    expect((await call(env, "/v1/sync/pull", bearer(tokenA))).status).toBe(200);
    expect((await call(env, "/v1/sync/pull", bearer(tokenB))).status).toBe(200);

    const other = "01OTHERDEVICE000000000000";
    const tokenB2 = await login(env, "b@t.dev", other);
    const revoke = await call(env, `/v1/devices/${DEVICE}/revoke`, {
      method: "POST",
      headers: bearer(tokenB2).headers,
    });
    expect(revoke.status).toBe(200);
    expect([401, 403]).toContain((await call(env, "/v1/sync/pull", bearer(tokenB))).status);
    expect((await call(env, "/v1/sync/pull", bearer(tokenA))).status).toBe(200);
  });
});

describe("devices", () => {
  it("lists devices and revokes another device", async () => {
    const env = createEnv();
    const deviceB = "01SECONDDEVICE000000000000";
    const tokenA = await login(env, "a@t.dev", DEVICE);
    const tokenB = await login(env, "a@t.dev", deviceB);

    const list = await call(env, "/v1/devices", bearer(tokenA));
    expect(list.status).toBe(200);
    const data = (await list.json()) as { devices: { id: string; current: boolean }[] };
    expect(data.devices).toHaveLength(2);
    expect(data.devices.find((d) => d.id === DEVICE)?.current).toBe(true);
    expect(data.devices.find((d) => d.id === deviceB)?.current).toBe(false);

    const self = await call(env, `/v1/devices/${DEVICE}/revoke`, { method: "POST", headers: bearer(tokenA).headers });
    expect(self.status).toBe(400);
    const revoke = await call(env, `/v1/devices/${deviceB}/revoke`, { method: "POST", headers: bearer(tokenA).headers });
    expect(revoke.status).toBe(200);

    const denied = await call(env, "/v1/sync/pull?since=0", bearer(tokenB));
    expect([401, 403]).toContain(denied.status);
    const after = (await (await call(env, "/v1/devices", bearer(tokenA))).json()) as { devices: { id: string }[] };
    expect(after.devices.map((d) => d.id)).toEqual([DEVICE]);
    const missing = await call(env, "/v1/devices/01MISSING0000000000000000/revoke", { method: "POST", headers: bearer(tokenA).headers });
    expect(missing.status).toBe(404);
  });
});
