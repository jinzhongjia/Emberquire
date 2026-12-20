import { Hono } from "hono";
import { cors } from "hono/cors";
import { secureHeaders } from "hono/secure-headers";
import { authRoutes, deviceRoutes, keyRoutes, requireAuth } from "./auth";
import { syncRoutes } from "./sync";
import { bookRoutes } from "./books";
import { runDailyCleanup } from "./cleanup";

export type Env = {
  DB: D1Database;
  BUCKET: R2Bucket;
  RATE?: RateLimit;
  RESEND_API_KEY?: string;
  LIVE?: DurableObjectNamespace;
  WEB_ORIGIN?: string; // e.g. https://reader.emberquire.app; "*" allows any origin
  DEV_CODES?: string; // "1" returns login codes without email delivery; local dev/tests only
};

export interface Vars {
  user: { id: string; deviceId: string };
}

const app = new Hono<{ Bindings: Env; Variables: Vars }>();

app.use("*", secureHeaders());
// The standalone web app calls the API cross-origin; only enable CORS when
// WEB_ORIGIN is configured (a blank value disables cross-origin browser calls).
app.use("/v1/*", async (c, next) => {
  const origin = c.env.WEB_ORIGIN;
  if (!origin) return next();
  return cors({
    origin,
    allowHeaders: ["Authorization", "Content-Type"],
    allowMethods: ["GET", "POST", "PUT", "OPTIONS"],
    maxAge: 86400,
  })(c, next);
});

app.route("/v1/auth", authRoutes);

const authed = new Hono<{ Bindings: Env; Variables: Vars }>();
authed.use("*", requireAuth);
authed.route("/sync", syncRoutes);
authed.route("/books", bookRoutes);
authed.route("/account", keyRoutes);
authed.route("/devices", deviceRoutes);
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
