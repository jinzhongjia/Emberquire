import { DatabaseSync } from "node:sqlite";
import { readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import worker from "../src/index";
import type { Env } from "../src/index";

const MIGRATIONS_DIR = path.join(path.dirname(fileURLToPath(import.meta.url)), "..", "migrations");
const MIGRATION_FILES = readdirSync(MIGRATIONS_DIR).filter((name) => name.endsWith(".sql")).sort();

class FakePrepared {
  constructor(private db: DatabaseSync, private query: string, private params: unknown[] = []) {}

  bind(...params: unknown[]) {
    return new FakePrepared(this.db, this.query, params);
  }
  async first<T = unknown>(): Promise<T | null> {
    const stmt = this.db.prepare(this.query);
    return (stmt.get(...(this.params as never[])) as T) ?? null;
  }
  async all<T = unknown>(): Promise<{ results: T[]; success: boolean }> {
    const stmt = this.db.prepare(this.query);
    return { results: stmt.all(...(this.params as never[])) as T[], success: true };
  }
  async run(): Promise<{ success: boolean; meta: object }> {
    const stmt = this.db.prepare(this.query);
    const info = stmt.run(...(this.params as never[]));
    return { success: true, meta: { changes: Number(info.changes), last_row_id: Number(info.lastInsertRowid) } };
  }
  async raw<T = unknown[]>(): Promise<T[]> {
    const stmt = this.db.prepare(this.query);
    return stmt.all(...(this.params as never[])).map((r) => Object.values(r as object)) as T[];
  }
}

function createD1(): D1Database {
  const db = new DatabaseSync(":memory:");
  for (const file of MIGRATION_FILES) {
    db.exec(readFileSync(path.join(MIGRATIONS_DIR, file), "utf8"));
  }
  const api = {
    prepare: (query: string) => new FakePrepared(db, query),
    exec: async (query: string) => {
      db.exec(query);
      return { count: 0, duration: 0 };
    },
    batch: async (stmts: FakePrepared[]) => Promise.all(stmts.map((s) => s.run())),
    dump: async () => new ArrayBuffer(0),
    withSession: () => api,
  };
  return api as unknown as D1Database;
}

interface StoredObject {
  body: Uint8Array;
  httpEtag: string;
}

class FakeR2 implements Partial<R2Bucket> {
  objects = new Map<string, StoredObject>();

  async head(key: string): Promise<R2Object | null> {
    const obj = this.objects.get(key);
    if (!obj) return null;
    return { key, size: obj.body.length, httpEtag: obj.httpEtag } as R2Object;
  }
  async put(key: string, value: unknown, options?: R2PutOptions): Promise<R2Object | null> {
    const bytes =
      typeof value === "string"
        ? new TextEncoder().encode(value)
        : value instanceof ArrayBuffer
          ? new Uint8Array(value)
          : value instanceof Uint8Array
            ? value
            : new Uint8Array(await new Response(value as BodyInit).arrayBuffer());
    if (options?.sha256) {
      const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes.slice().buffer as ArrayBuffer));
      const hex = [...digest].map((b) => b.toString(16).padStart(2, "0")).join("");
      if (hex !== options.sha256) return null;
    }
    const httpEtag = crypto.randomUUID();
    this.objects.set(key, { body: bytes, httpEtag });
    return { key, size: bytes.length, httpEtag } as R2Object;
  }
  async get(key: string, options?: R2GetOptions): Promise<R2ObjectBody | null> {
    const obj = this.objects.get(key);
    if (!obj) return null;
    let body = obj.body;
    const range = options?.range as Headers | undefined;
    const header = range?.get?.("range");
    if (header) {
      const m = /^bytes=(\d*)-(\d*)$/.exec(header);
      if (m) {
        const start = m[1] ? Number(m[1]) : 0;
        const end = m[2] ? Math.min(obj.body.length - 1, Number(m[2])) : obj.body.length - 1;
        body = body.slice(start, end + 1);
      }
    }
    return {
      key,
      size: body.length,
      httpEtag: obj.httpEtag,
      body: new Response(body.slice().buffer as ArrayBuffer).body,
      arrayBuffer: async () => body.slice().buffer as ArrayBuffer,
      text: async () => new TextDecoder().decode(body),
      json: async () => JSON.parse(new TextDecoder().decode(body)),
      blob: async () => new Blob([body.slice().buffer as ArrayBuffer]),
    } as unknown as R2ObjectBody;
  }
  async delete(key: string | string[]): Promise<void> {
    for (const k of [key].flat()) this.objects.delete(k);
  }
}

export function createEnv(overrides: Partial<Env> = {}): Env & { db: DatabaseSync } {
  const db = new DatabaseSync(":memory:");
  for (const file of MIGRATION_FILES) {
    db.exec(readFileSync(path.join(MIGRATIONS_DIR, file), "utf8"));
  }
  const d1 = {
    prepare: (query: string) => new FakePrepared(db, query),
    exec: async (query: string) => {
      db.exec(query);
      return { count: 0, duration: 0 };
    },
    batch: async (stmts: FakePrepared[]) => {
      const results = [];
      for (const stmt of stmts) results.push(await stmt.run());
      return results;
    },
  } as unknown as D1Database;
  return { DB: d1, BUCKET: new FakeR2() as R2Bucket, DEV_CODES: "1", ...overrides, db } as Env & { db: DatabaseSync };
}

const ctx = { waitUntil: (p: Promise<unknown>) => void p, passThroughOnException: () => {} } as unknown as ExecutionContext;

export async function call(env: Env, path: string, init?: RequestInit): Promise<Response> {
  return worker.fetch(new Request(`https://test${path}`, init), env, ctx);
}

export async function login(env: Env, email = "user@test.dev", deviceId = "01TESTDEVICE00000000000000"): Promise<string> {
  const codeResp = await call(env, "/v1/auth/code", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ email }),
  });
  const { dev_code } = (await codeResp.json()) as { dev_code?: string };
  const verify = await call(env, "/v1/auth/verify", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({
      email,
      code: dev_code,
      device: { id: deviceId, name: "test", platform: "macos" },
    }),
  });
  const body = (await verify.json()) as { access_token?: string };
  if (!body.access_token) throw new Error(`login failed: ${verify.status}`);
  return body.access_token;
}

export function bearer(token: string): RequestInit {
  return { headers: { authorization: `Bearer ${token}` } };
}
