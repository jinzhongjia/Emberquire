// Emberquire web shelf: code-login against the sync worker, then pull the
// operation log and render book/progress entities. E2EE payloads are
// shown as "已加密" (decryption is not wired yet).
type Book = { id: string; title: string; author: string; format: string; hash: string; size: number; encrypted?: boolean };
type Session = { base: string; access: string; refresh: string; device: string };

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
const note = (msg: string) => ($("status").textContent = msg);
const input = (id: string) => document.getElementById(id) as HTMLInputElement;
const state: { session: Session | null } = { session: null };

function saveSession(s: Session) {
  state.session = s;
  localStorage.setItem("eq.session", JSON.stringify(s));
}
function loadSession(): Session | null {
  try {
    const raw = localStorage.getItem("eq.session");
    return raw ? (JSON.parse(raw) as Session) : null;
  } catch {
    return null;
  }
}

async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const s = state.session;
  const resp = await fetch(s!.base + path, {
    ...init,
    headers: { ...(init?.headers ?? {}), Authorization: `Bearer ${s!.access}` },
  });
  if (resp.status === 401) {
    const r = await fetch(`${s!.base}/auth/refresh`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ refresh_token: s!.refresh }),
    });
    if (r.ok) {
      const data = (await r.json()) as { access_token: string; refresh_token: string };
      saveSession({ ...s!, access: data.access_token, refresh: data.refresh_token });
      return api(path, init);
    }
  }
  if (!resp.ok) throw new Error(`${resp.status} ${await resp.text()}`);
  return (await resp.json()) as T;
}

function decodePayload(env: { n?: string; c?: string }): unknown {
  if (!env || env.n !== "") return undefined; // E2EE sealed
  try {
    return JSON.parse(atob(env.c ?? ""));
  } catch {
    return undefined;
  }
}

async function pullAll(): Promise<Map<string, Book>> {
  const books = new Map<string, Book>();
  let cursor = 0;
  for (;;) {
    const resp = await api<{ ops: any[]; next_seq: number; has_more: boolean }>(
      `/sync/pull?since=${cursor}&limit=500`,
    );
    for (const op of resp.ops) {
      if (op.entity === "book") {
        if (op.kind === "delete") {
          books.delete(op.entity_id);
          continue;
        }
        const p = decodePayload(op.payload) as any;
        books.set(op.entity_id, {
          id: op.entity_id,
          title: p?.title ?? "",
          author: p?.author ?? "",
          format: p?.format ?? "",
          hash: p?.hash ?? "",
          size: p?.size ?? 0,
          encrypted: p === undefined,
        });
      } else if (op.entity === "progress" && op.kind !== "delete") {
        const p = decodePayload(op.payload) as any;
        const book = books.get(p?.bookId ?? op.entity_id);
        if (book && p?.locator?.percent != null) {
          (book as any).percent = p.locator.percent;
        }
      }
    }
    cursor = resp.next_seq;
    if (!resp.has_more) break;
  }
  return books;
}

async function downloadBook(book: Book) {
  const s = state.session!;
  const resp = await fetch(`${s.base}/books/${book.hash}`, {
    headers: { Authorization: `Bearer ${s.access}` },
  });
  if (!resp.ok) {
    note(`下载失败：${resp.status}`);
    return;
  }
  const blob = await resp.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = `${book.title || book.hash}.${book.format || "bin"}`;
  a.click();
  URL.revokeObjectURL(url);
}

async function refresh() {
  $("sync-status").textContent = "正在拉取…";
  try {
    const books = await pullAll();
    const list = $("books");
    list.replaceChildren();
    for (const book of books.values()) {
      const li = document.createElement("li");
      const meta = document.createElement("div");
      meta.className = "meta";
      const title = document.createElement("span");
      title.className = "title";
      title.textContent = book.encrypted ? "（端到端加密的书）" : book.title || "(无标题)";
      const sub = document.createElement("span");
      sub.className = "sub";
      const pct = (book as any).percent ? ` · 读到 ${Math.round((book as any).percent * 100)}%` : "";
      sub.textContent = `${book.author || "—"} · ${book.format || "?"} · ${(book.size / 1048576).toFixed(1)} MB${pct}`;
      meta.append(title, sub);
      li.append(meta);
      if (!book.encrypted && book.hash) {
        const btn = document.createElement("button");
        btn.textContent = "下载";
        btn.onclick = () => void downloadBook(book);
        li.append(btn);
      } else {
        li.classList.add("encrypted");
      }
      list.append(li);
    }
    $("sync-status").textContent = `共 ${books.size} 本书`;
  } catch (err) {
    $("sync-status").textContent = `同步失败：${err}`;
  }
}

async function sendCode() {
  const base = input("server").value.trim().replace(/\/$/, "");
  const email = input("email").value.trim();
  if (!base || !email) return;
  note("正在发送验证码…");
  const resp = await fetch(`${base}/auth/code`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email }),
  });
  if (!resp.ok) {
    note(`发送失败：${resp.status}`);
    return;
  }
  const data = (await resp.json()) as { dev_code?: string };
  $("code-row").hidden = false;
  $("login-btn").hidden = false;
  note(data.dev_code ? `开发模式验证码：${data.dev_code}` : "验证码已发送。");
}

async function login() {
  const base = input("server").value.trim().replace(/\/$/, "");
  const email = input("email").value.trim();
  const code = input("code").value.trim();
  const device = `web-${Math.random().toString(36).slice(2, 12)}`;
  const resp = await fetch(`${base}/auth/verify`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      email, code,
      device: { id: device, name: "Web", platform: "web" },
    }),
  });
  if (!resp.ok) {
    note(`登录失败：${resp.status}`);
    return;
  }
  const data = (await resp.json()) as { access_token: string; refresh_token: string };
  saveSession({ base, access: data.access_token, refresh: data.refresh_token, device });
  showShelf();
}

function showShelf() {
  $("login").hidden = true;
  $("shelf").hidden = false;
  void refresh();
}

function logout() {
  localStorage.removeItem("eq.session");
  state.session = null;
  location.reload();
}

$("send-code").onclick = () => void sendCode();
$("login-btn").onclick = () => void login();
$("refresh").onclick = () => void refresh();
$("logout-btn").onclick = () => void logout();

const saved = loadSession();
if (saved) {
  state.session = saved;
  showShelf();
}
