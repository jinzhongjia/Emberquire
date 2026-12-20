import { describe, expect, it } from "vitest";
import { bearer, call, createEnv, login } from "./env";

describe("Worker skeleton", () => {
  it("returns a health response", async () => {
    const response = await call(createEnv(), "/healthz");
    expect(response.status).toBe(200);
    expect(await response.json()).toEqual({ ok: true, service: "emberquire-sync" });
    expect(response.headers.get("x-content-type-options")).toBe("nosniff");
  });

  it("does not send CORS headers unless WEB_ORIGIN is configured", async () => {
    const preflight = (env: ReturnType<typeof createEnv>) =>
      call(env, "/v1/sync/pull", {
        method: "OPTIONS",
        headers: { Origin: "https://web.example", "Access-Control-Request-Method": "GET" },
      });
    const closed = await preflight(createEnv());
    expect(closed.headers.get("access-control-allow-origin")).toBeNull();
    const open = await preflight(createEnv({ WEB_ORIGIN: "https://web.example" }));
    expect(open.headers.get("access-control-allow-origin")).toBe("https://web.example");
  });

  it("requires auth on sync and book routes", async () => {
    const env = createEnv();
    for (const path of ["/v1/sync/pull", "/v1/books/" + "a".repeat(64)]) {
      const response = await call(env, path);
      expect(response.status).toBe(401);
      expect(await response.json()).toEqual({ error: "unauthorized" });
    }
  });
});

describe("auth", () => {
  it("issues tokens and lets the device pull", async () => {
    const env = createEnv();
    const token = await login(env);
    const pull = await call(env, "/v1/sync/pull", bearer(token));
    expect(pull.status).toBe(200);
    const body = (await pull.json()) as { ops: unknown[]; has_more: boolean };
    expect(body.ops).toEqual([]);
    expect(body.has_more).toBe(false);
  });

  it("refuses to issue codes without email delivery unless dev mode is explicit", async () => {
    const env = createEnv({ DEV_CODES: "" });
    const resp = await call(env, "/v1/auth/code", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ email: "u@t.dev" }),
    });
    expect(resp.status).toBe(503);
    const body = (await resp.json()) as Record<string, unknown>;
    expect(body.error).toBe("email_not_configured");
    expect(body.dev_code).toBeUndefined();
  });

  it("limits login code requests per email even without the RATE binding", async () => {
    const env = createEnv();
    const request = (email: string) =>
      call(env, "/v1/auth/code", {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ email }),
      });
    for (let i = 0; i < 5; i++) expect((await request("rate@t.dev")).status).toBe(200);
    expect((await request("rate@t.dev")).status).toBe(429);
    expect((await request("other@t.dev")).status).toBe(200);
  });

  it("rejects a wrong code", async () => {
    const env = createEnv();
    await call(env, "/v1/auth/code", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ email: "u@t.dev" }),
    });
    const verify = await call(env, "/v1/auth/verify", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        email: "u@t.dev",
        code: "000000",
        device: { id: "01TESTDEVICE00000000000000", name: "t", platform: "macos" },
      }),
    });
    expect(verify.status).toBe(401);
  });
});
