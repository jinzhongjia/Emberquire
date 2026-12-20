import { Hono } from "hono";
import { secureHeaders } from "hono/secure-headers";

const app = new Hono();

app.use("*", secureHeaders());
app.get("/healthz", (c) => c.json({ ok: true, service: "emberquire-sync" }));
app.notFound((c) => c.json({ error: "not_found" }, 404));
app.onError((_error, c) => c.json({ error: "internal_error" }, 500));

export default app;
