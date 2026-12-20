import { describe, expect, it } from "vitest";
import { bearer, call, createEnv, login } from "./env";

async function hashHex(bytes: Uint8Array): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", bytes.buffer as ArrayBuffer);
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

describe("books", () => {
  it("uploads, dedups and downloads a book", async () => {
    const env = createEnv();
    const token = await login(env);
    const content = new TextEncoder().encode("fake epub bytes for test");
    const hash = await hashHex(content);

    const put = await call(env, `/v1/books/${hash}?format=epub`, {
      method: "PUT",
      headers: {
        authorization: `Bearer ${token}`,
        "content-length": String(content.length),
      },
      body: content,
    });
    expect(put.status).toBe(201);

    const again = await call(env, `/v1/books/${hash}?format=epub`, {
      method: "PUT",
      headers: {
        authorization: `Bearer ${token}`,
        "content-length": String(content.length),
      },
      body: content,
    });
    expect(again.status).toBe(200);
    expect(((await again.json()) as { dedup: boolean }).dedup).toBe(true);

    const get = await call(env, `/v1/books/${hash}`, bearer(token));
    expect(get.status).toBe(200);
    expect(new Uint8Array(await get.arrayBuffer())).toEqual(content);
  });

  it("serves byte ranges", async () => {
    const env = createEnv();
    const token = await login(env);
    const content = new TextEncoder().encode("0123456789abcdef");
    const hash = await hashHex(content);
    await call(env, `/v1/books/${hash}?format=txt`, {
      method: "PUT",
      headers: { authorization: `Bearer ${token}`, "content-length": String(content.length) },
      body: content,
    });
    const get = await call(env, `/v1/books/${hash}`, {
      headers: { authorization: `Bearer ${token}`, range: "bytes=4-9" },
    });
    expect(new TextDecoder().decode(await get.arrayBuffer())).toBe("456789");
  });

  it("rejects upload beyond the storage quota", async () => {
    const env = createEnv();
    const token = await login(env);
    env.db.prepare("UPDATE users SET quota_bytes = 8").run();
    const content = new TextEncoder().encode("more than eight bytes");
    const hash = await hashHex(content);
    const put = await call(env, `/v1/books/${hash}?format=pdf`, {
      method: "PUT",
      headers: { authorization: `Bearer ${token}`, "content-length": String(content.length) },
      body: content,
    });
    expect(put.status).toBe(413);
    expect(((await put.json()) as { error: string }).error).toBe("quota_exceeded");
  });

  it("rejects a corrupt upload hash", async () => {
    const env = createEnv();
    const token = await login(env);
    const content = new TextEncoder().encode("data");
    const bad = "f".repeat(64);
    const put = await call(env, `/v1/books/${bad}?format=epub`, {
      method: "PUT",
      headers: { authorization: `Bearer ${token}`, "content-length": String(content.length) },
      body: content,
    });
    expect(put.status).toBe(400); // hash format ok; R2 sha256 check rejects content
    const get = await call(env, `/v1/books/${bad}`, bearer(token));
    expect(get.status).toBe(404);
  });

  it("returns 404 for unknown hash", async () => {
    const env = createEnv();
    const token = await login(env);
    const get = await call(env, `/v1/books/${"0".repeat(64)}`, bearer(token));
    expect(get.status).toBe(404);
  });
  it("accepts comic archive formats", async () => {
    const env = createEnv();
    const token = await login(env);
    const body = new TextEncoder().encode("comic bytes");
    const hash = [...new Uint8Array(await crypto.subtle.digest("SHA-256", body))]
      .map((b) => b.toString(16).padStart(2, "0")).join("");
    const put = await call(env, `/v1/books/${hash}?format=cbz`, {
      ...bearer(token),
      method: "PUT",
      headers: { authorization: `Bearer ${token}`, "content-length": String(body.length) },
      body,
    });
    expect(put.status).toBe(201);
  });
});
