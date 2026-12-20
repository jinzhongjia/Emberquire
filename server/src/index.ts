import { Hono } from "hono";
import { secureHeaders } from "hono/secure-headers";
import { authRoutes, keyRoutes, requireAuth } from "./auth";
import { syncRoutes } from "./sync";
import { bookRoutes } from "./books";
import { runDailyCleanup } from "./cleanup";

export type Env = {
  DB: D1Database;
  BUCKET: R2Bucket;
  RATE?: RateLimit;
  RESEND_API_KEY?: string;
  LIVE?: DurableObjectNamespace;
};

export interface Vars {
  user: { id: string; deviceId: string };
}

const app = new Hono<{ Bindings: Env; Variables: Vars }>();

app.use("*", secureHeaders());

app.route("/v1/auth", authRoutes);

const authed = new Hono<{ Bindings: Env; Variables: Vars }>();
authed.use("*", requireAuth);
authed.route("/sync", syncRoutes);
authed.route("/books", bookRoutes);
authed.route("/account", keyRoutes);
app.route("/v1", authed);

app.get("/healthz", (c) => c.json({ ok: true, service: "emberquire-sync" }));
app.notFound((c) => c.json({ error: "not_found" }, 404));
app.onError((_error, c) => c.json({ error: "internal_error" }, 500));

export default {
  fetch: app.fetch,
  async scheduled(_event: ScheduledEvent, env: Env, ctx: ExecutionContext) {
    ctx.waitUntil(runDailyCleanup(env.DB));
  },
};
