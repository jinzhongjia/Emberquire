import { describe, expect, it } from "vitest";
import app from "../src/index";

describe("Worker skeleton", () => {
  it("returns a health response", async () => {
    const response = await app.request("http://localhost/healthz");
    expect(response.status).toBe(200);
    expect(await response.json()).toEqual({ ok: true, service: "emberquire-sync" });
    expect(response.headers.get("x-content-type-options")).toBe("nosniff");
  });

  it("does not expose unfinished sync or book routes", async () => {
    for (const path of ["/v1/sync/pull", "/v1/books/test", "/v1/auth/code"]) {
      const response = await app.request(`http://localhost${path}`);
      expect(response.status).toBe(404);
      expect(await response.json()).toEqual({ error: "not_found" });
    }
  });
});
