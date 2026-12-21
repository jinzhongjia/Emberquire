// Emberquire web shelf: code-login against the sync worker, then pull the
// operation log and render book/progress entities. E2EE payloads are
// shown as "已加密" (decryption is not wired yet).
import { EpubBook, unzip } from "./epub";
import { scrollToCFI } from "./cfi";
import { locatorForMark, mergeProgressLocator, type Locator } from "./locator";
import { applyTranslations, setLanguagePref, setThemePref, t } from "./i18n";

type Book = { id: string; title: string; author: string; format: string; hash: string; size: number; encrypted?: boolean; locator?: Locator | null };
type Session = { base: string; access: string; refresh: string; device: string };

type Reader =
  | { kind: "epub"; book: EpubBook; index: number; meta: Book; cfi?: string }
  | { kind: "text"; pages: string[]; index: number; meta: Book }
  | { kind: "comic"; pages: string[]; index: number; meta: Book };
let reader: Reader | null = null;
let comicFiles: Map<string, Uint8Array> | null = null;
let comicBlob: string | null = null;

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

type Mark = { label: string; index?: number; cfi?: string };
const marks = new Map<string, Mark[]>();

async function pullAll(): Promise<Map<string, Book>> {
  const books = new Map<string, Book>();
  marks.clear();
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
      } else if ((op.entity === "bookmark" || op.entity === "annotation") && op.kind !== "delete") {
        const p = decodePayload(op.payload) as any;
        const bookId = p?.bookId ?? p?.book_id;
        const label = p?.label ?? p?.note ?? p?.text ?? "";
        const loc = p?.locator;
        const index = loc ? Number(loc.spineIndex ?? loc.page ?? 0) : undefined;
        const cfi = loc && typeof loc.cfi === "string" ? loc.cfi : undefined;
        if (bookId && label) {
          const list = marks.get(bookId) ?? [];
          list.push({ label, index, cfi });
          marks.set(bookId, list);
        }
      } else if (op.entity === "progress" && op.kind !== "delete") {
        const p = decodePayload(op.payload) as any;
        const book = books.get(p?.bookId ?? op.entity_id);
        if (book && p?.locator) {
          if (typeof p.locator.percent === "number") {
            (book as any).percent = p.locator.percent;
          }
          // Preserve the complete locator (including CFI) so later progress
          // writes can keep a more precise in-chapter position.
          (book as any).locator = { ...p.locator };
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
    note(t("webDownloadFailed", { status: resp.status }));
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
  $("sync-status").textContent = t("webPulling");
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
      title.textContent = book.encrypted ? t("webEncryptedBook") : book.title || t("webNoTitle");
      const sub = document.createElement("span");
      sub.className = "sub";
      const pct = (book as any).percent ? t("webReadProgress", { pct: Math.round((book as any).percent * 100) }) : "";
      sub.textContent = `${book.author || "—"} · ${book.format || "?"} · ${(book.size / 1048576).toFixed(1)} MB${pct}`;
      meta.append(title, sub);
      li.append(meta);
      const bookMarks = marks.get(book.id);
      if (bookMarks && bookMarks.length > 0) {
        const details = document.createElement("details");
        const summary = document.createElement("summary");
        summary.textContent = t("webMarksCount", { count: bookMarks.length });
        details.append(summary);
        const ul = document.createElement("ul");
        for (const mark of bookMarks) {
          const item = document.createElement("li");
          if (mark.index != null && ["epub", "txt", "cbz"].includes(book.format) && !book.encrypted) {
            const jump = document.createElement("button");
            jump.textContent = mark.label;
            const idx = mark.index;
            const markCfi = mark.cfi;
            jump.onclick = () => void openAt(book, idx, markCfi);
            item.append(jump);
          } else {
            item.textContent = mark.label;
          }
          ul.append(item);
        }
        details.append(ul);
        li.append(details);
      }
      if (!book.encrypted && book.hash) {
        const btn = document.createElement("button");
        btn.textContent = t("webDownload");
        btn.onclick = () => void downloadBook(book);
        li.append(btn);
        if (book.format === "epub" || book.format === "txt" || book.format === "cbz") {
          const read = document.createElement("button");
          read.textContent = t("webReadOnline");
          read.onclick = () => void openReader(book);
          li.append(read);
        }
      } else {
        li.classList.add("encrypted");
      }
      const del = document.createElement("button");
      del.textContent = t("commonDelete");
      del.onclick = () => void deleteBook(book, li);
      li.append(del);
      list.append(li);
    }
    $("sync-status").textContent = t("shelfBookCount", { count: books.size });
  } catch (err) {
    $("sync-status").textContent = t("webSyncFailed", { err: String(err) });
  }
}

function validServerBase(base: string): boolean {
  try {
    const u = new URL(base);
    if (u.protocol === "https:") return true;
    return u.protocol === "http:" && ["localhost", "127.0.0.1", "::1"].includes(u.hostname);
  } catch {
    return false;
  }
}

async function sendCode() {
  const base = input("server").value.trim().replace(/\/$/, "");
  const email = input("email").value.trim();
  if (!base || !email) return;
  if (!validServerBase(base)) {
    note(t("webHTTPSRequired"));
    return;
  }
  note(t("statusSendingCode"));
  const resp = await fetch(`${base}/auth/code`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email }),
  });
  if (!resp.ok) {
    note(t("webSendFailed", { status: resp.status }));
    return;
  }
  const data = (await resp.json()) as { dev_code?: string };
  $("code-row").hidden = false;
  $("login-btn").hidden = false;
  note(data.dev_code ? t("statusDevCode", { code: data.dev_code }) : t("statusCodeSent"));
}

async function login() {
  const base = input("server").value.trim().replace(/\/$/, "");
  const email = input("email").value.trim();
  const code = input("code").value.trim();
  if (!validServerBase(base)) {
    note(t("webHTTPSRequired"));
    return;
  }
  const device = ulid();
  const resp = await fetch(`${base}/auth/verify`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      email, code,
      device: { id: device, name: "Web", platform: "web" },
    }),
  });
  if (!resp.ok) {
    note(t("webLoginFailed", { status: resp.status }));
    return;
  }
  const data = (await resp.json()) as { access_token: string; refresh_token: string };
  saveSession({ base, access: data.access_token, refresh: data.refresh_token, device });
  showShelf();
}

async function fetchBookBytes(book: Book): Promise<ArrayBuffer | null> {
  const s = state.session!;
  const resp = await fetch(`${s.base}/books/${book.hash}`, {
    headers: { Authorization: `Bearer ${s.access}` },
  });
  if (!resp.ok) {
    note(t("webDownloadFailed", { status: resp.status }));
    return null;
  }
  return resp.arrayBuffer();
}

async function openReader(book: Book) {
  note(t("webLoadingBook", { title: book.title }));
  const bytes = await fetchBookBytes(book);
  if (!bytes) return;
  try {
    if (book.format === "epub") {
      const epub = await EpubBook.open(bytes);
      reader = { kind: "epub", book: epub, index: 0, meta: book };
    } else if (book.format === "cbz") {
      const files = await unzip(bytes);
      const isImage = /\.(jpe?g|png|gif|webp|avif|bmp)$/i;
      const pages = [...files.keys()].filter((n) => isImage.test(n)).sort();
      if (pages.length === 0) throw new Error(t("webNoImagesInArchive"));
      comicFiles = files;
      reader = { kind: "comic", pages, index: 0, meta: book };
    } else {
      const text = decodeText(bytes);
      reader = { kind: "text", pages: text.split(/\n\s*\n/).filter((p) => p.trim()), index: 0, meta: book };
    }
  } catch (err) {
    note(t("webOpenFailed", { err: String(err) }));
    return;
  }
  const toc = $("reader-toc") as HTMLSelectElement;
  toc.replaceChildren();
  if (reader.kind === "epub" && reader.book.toc.length > 0) {
    toc.hidden = false;
    for (const entry of reader.book.toc) {
      const opt = document.createElement("option");
      opt.value = String(entry.index);
      opt.textContent = entry.label;
      toc.append(opt);
    }
  } else {
    toc.hidden = true;
  }
  const total = reader.kind === "epub" ? reader.book.pages : reader.pages.length;
  const loc = book.locator;
  const pct = (book as { percent?: number }).percent;
  const pagey = reader.kind === "comic" || book.format === "pdf" || book.format === "cbz" || book.format === "cbr";
  if (loc) {
    const requested = pagey ? loc.page : loc.spineIndex;
    if (typeof requested === "number") {
      reader.index = Math.max(0, Math.min(total - 1, requested));
    }
  } else if (pct && pct > 0 && pct < 1) {
    reader.index = Math.min(total - 1, Math.floor(pct * total));
  }
  if (reader.kind === "epub" && loc?.cfi && typeof loc.spineIndex === "number" && reader.index === loc.spineIndex) {
    reader.cfi = loc.cfi;
  }
  $("shelf").hidden = true;
  $("reader").hidden = false;
  showPage();
}

// openAt opens a book straight at a synced bookmark location.
async function openAt(book: Book, index: number, cfi?: string) {
  await openReader(book);
  if (reader) {
    const total = reader.kind === "epub" ? reader.book.pages : reader.pages.length;
    reader.index = Math.max(0, Math.min(total - 1, index));
    if (reader.kind === "epub") {
      reader.cfi = cfi && cfi.trim() !== "" ? cfi : undefined;
    }
    showPage();
  }
}

function decodeText(bytes: ArrayBuffer): string {
  const raw = new Uint8Array(bytes);
  for (const label of ["utf-8", "utf-16", "gb18030"]) {
    try {
      const text = new TextDecoder(label as never, { fatal: true }).decode(raw);
      if (text.trim()) return text;
    } catch {
      // try the next encoding
    }
  }
  return new TextDecoder().decode(raw);
}

const esc = (s: string) => s.replace(/[&<>"]/g, (ch) => `&#${ch.charCodeAt(0)};`);

let fontScale = Number(localStorage.getItem("eq.font") ?? "1") || 1;
let darkMode = localStorage.getItem("eq.dark") === "1";

function showPage() {
  if (!reader) return;
  const frame = $("reader-page") as HTMLIFrameElement;
  const total = reader.kind === "epub" ? reader.book.pages : reader.pages.length;
  if (reader.kind === "epub") {
    frame.onload = () => {
      if (reader?.kind === "epub" && reader.cfi) {
        scrollToCFI(frame, reader.cfi);
      }
    };
    frame.srcdoc = reader.book.chapter(reader.index, fontScale, darkMode);
  } else if (reader.kind === "comic") {
    frame.onload = null;
    if (comicBlob) URL.revokeObjectURL(comicBlob);
    const name = reader.pages[reader.index];
    const data = comicFiles?.get(name);
    comicBlob = data ? URL.createObjectURL(new Blob([data as BlobPart])) : "";
    frame.srcdoc = `<!doctype html><html><body style="margin:0;background:#111;text-align:center"><img src="${comicBlob}" style="max-width:100%;height:auto"></body></html>`;
  } else {
    frame.onload = null;
    frame.srcdoc = `<!doctype html><html><body style="max-width:46rem;margin:0 auto;padding:2rem;font:${Math.round(19 * fontScale)}px/1.9 Georgia,serif;${darkMode ? "background:#16181d;color:#d6d8dc;" : ""}"><p>${esc(reader.pages[reader.index] ?? "").replace(/\n/g, "<br>")}</p></body></html>`;
  }
  $("reader-pos").textContent = `${reader.index + 1} / ${total}`;
  if (reader.kind === "epub" && reader.book.toc.length > 0) {
    ($("reader-toc") as HTMLSelectElement).value = String(reader.index);
  }
  ($("reader-prev") as HTMLButtonElement).disabled = reader.index === 0;
  ($("reader-next") as HTMLButtonElement).disabled = reader.index + 1 >= total;
}

function moveReader(delta: number) {
  if (!reader) return;
  const total = reader.kind === "epub" ? reader.book.pages : reader.pages.length;
  reader.index = Math.max(0, Math.min(total - 1, reader.index + delta));
  if (reader.kind === "epub") reader.cfi = undefined;
  showPage();
  void pushProgress(reader.meta, reader.index, total);
}

// --- Progress sync -----------------------------------------------------

const B32 = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";
function ulid(): string {
  let t = Date.now(), out = "";
  for (let i = 0; i < 10; i++) {
    out = B32[t % 32] + out;
    t = Math.floor(t / 32);
  }
  const rand = crypto.getRandomValues(new Uint8Array(10));
  for (const b of rand) out += B32[b % 32] + B32[Math.floor(b / 32) % 32];
  return out.slice(0, 26);
}

function hlc(): string {
  const key = "eq.hlc";
  let prev = { p: 0, l: 0 };
  try {
    prev = JSON.parse(localStorage.getItem(key) ?? "null") ?? prev;
  } catch { /* fresh */ }
  let { p, l } = prev;
  const now = Date.now();
  if (now > p) {
    p = now;
    l = 0;
  } else {
    l = (l + 1) & 0xffffffff;
    if (l === 0) p++;
  }
  localStorage.setItem(key, JSON.stringify({ p, l }));
  const device = state.session?.device ?? ulid();
  return `${p.toString(16).padStart(16, "0")}-${l.toString(16).padStart(8, "0")}@${device}`;
}

// pushProgress reports the current reading position to the sync worker.
async function pushProgress(book: Book, index: number, total: number) {
  const s = state.session;
  if (!s) return;
  if (!/^[0-9A-Z]{26}$/.test(s.device)) {
    s.device = ulid();
    saveSession(s);
  }
  const locator = mergeProgressLocator(book.format, index, total, book.locator);
  const op = {
    op_id: ulid(),
    device_id: s.device,
    entity: "progress",
    entity_id: book.id,
    hlc: hlc(),
    kind: "upsert",
    payload: { v: 1, n: "", c: btoa(JSON.stringify({ bookId: book.id, locator })) },
  };
  try {
    await api("/sync/push", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ device_id: s.device, ops: [op] }),
    });
    book.locator = locator as Locator;
  } catch {
    // progress is best-effort; the next desktop pull reconciles anyway
  }
}

function readerLocator(book: Book, index: number, total: number): Record<string, unknown> {
  return locatorForMark(book.format, index, total, book.locator);
}

// pushBookmark saves the current page as a synced bookmark entity.
async function pushBookmark() {
  const s = state.session;
  if (!s || !reader) return;
  if (!/^[0-9A-Z]{26}$/.test(s.device)) {
    s.device = ulid();
    saveSession(s);
  }
  const total = reader.kind === "epub" ? reader.book.pages : reader.pages.length;
  const locator = readerLocator(reader.meta, reader.index, total);
  if (reader.kind === "epub" && reader.cfi) {
    locator.cfi = reader.cfi;
  }
  const mark = {
    id: ulid(),
    bookId: reader.meta.id,
    locator,
    label: `${reader.meta.title} · ${reader.index + 1}/${total}`,
    createdAt: new Date().toISOString(),
  };
  const op = {
    op_id: ulid(),
    device_id: s.device,
    entity: "bookmark",
    entity_id: mark.id,
    hlc: hlc(),
    kind: "upsert",
    payload: { v: 1, n: "", c: btoa(JSON.stringify(mark)) },
  };
  try {
    await api("/sync/push", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ device_id: s.device, ops: [op] }),
    });
    $("reader-status").textContent = t("webBookmarked");
  } catch {
    $("reader-status").textContent = t("webBookmarkFailed");
  }
}

// pushNote saves a section-level note as a synced annotation entity.
async function pushNote() {
  const s = state.session;
  if (!s || !reader) return;
  const text = prompt(t("webNotePrompt"));
  if (!text?.trim()) return;
  if (!/^[0-9A-Z]{26}$/.test(s.device)) {
    s.device = ulid();
    saveSession(s);
  }
  const total = reader.kind === "epub" ? reader.book.pages : reader.pages.length;
  const now = new Date().toISOString();
  const locator = readerLocator(reader.meta, reader.index, total);
  if (reader.kind === "epub" && reader.cfi) {
    locator.cfi = reader.cfi;
  }
  const ann = {
    id: ulid(),
    bookId: reader.meta.id,
    locator,
    color: "yellow",
    note: text.trim(),
    createdAt: now,
    updatedAt: now,
  };
  const op = {
    op_id: ulid(),
    device_id: s.device,
    entity: "annotation",
    entity_id: ann.id,
    hlc: hlc(),
    kind: "upsert",
    payload: { v: 1, n: "", c: btoa(JSON.stringify(ann)) },
  };
  try {
    await api("/sync/push", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ device_id: s.device, ops: [op] }),
    });
    $("reader-status").textContent = t("webNoteSaved");
  } catch {
    $("reader-status").textContent = t("webNoteFailed");
  }
}

function closeReader() {
  if (reader?.kind === "epub") reader.book.close();
  if (comicBlob) URL.revokeObjectURL(comicBlob);
  comicBlob = null;
  comicFiles = null;
  reader = null;
  ($("reader-page") as HTMLIFrameElement).srcdoc = "";
  $("reader").hidden = true;
  $("shelf").hidden = false;
}

$("reader-back").onclick = () => closeReader();
$("reader-toc").onchange = () => {
  if (reader) {
    reader.index = Number(($("reader-toc") as HTMLSelectElement).value);
    if (reader.kind === "epub") reader.cfi = undefined;
    showPage();
    void pushProgress(reader.meta, reader.index, reader.kind === "epub" ? reader.book.pages : reader.pages.length);
  }
};
$("reader-prev").onclick = () => moveReader(-1);
$("reader-next").onclick = () => moveReader(1);

function showShelf() {
  $("login").hidden = true;
  $("shelf").hidden = false;
  void refresh();
}

async function logout() {
  const s = state.session;
  if (s) {
    try {
      await fetch(`${s.base}/auth/logout`, {
        method: "POST",
        headers: { Authorization: `Bearer ${s.access}` },
      });
    } catch {
      // best effort: clear local session even if the server is unreachable
    }
  }
  localStorage.removeItem("eq.session");
  state.session = null;
  location.reload();
}

$("send-code").onclick = () => void sendCode();
$("login-btn").onclick = () => void login();
$("refresh").onclick = () => void refresh();
$("logout-btn").onclick = () => void logout();

applyTranslations();
const themeSelect = $("theme-select") as HTMLSelectElement | null;
if (themeSelect) {
  themeSelect.onchange = () => {
    setThemePref(themeSelect.value);
  };
}
const langSelect = $("lang-select") as HTMLSelectElement | null;
if (langSelect) {
  langSelect.onchange = () => {
    setLanguagePref(langSelect.value);
    applyTranslations();
    if (reader) {
      showPage();
    } else if (state.session) {
      void refresh();
    }
  };
}

const saved = loadSession();
if (saved) {
  state.session = saved;
  showShelf();
}
$("reader-mark").onclick = () => void pushBookmark();
$("reader-note").onclick = () => void pushNote();

$("font-down").onclick = () => changeFont(-0.1);
$("font-up").onclick = () => changeFont(0.1);

function toggleDark() {
  darkMode = !darkMode;
  localStorage.setItem("eq.dark", darkMode ? "1" : "0");
  showPage();
}

function changeFont(delta: number) {
  fontScale = Math.min(2, Math.max(0.6, Math.round((fontScale + delta) * 10) / 10));
  localStorage.setItem("eq.font", String(fontScale));
  showPage();
}
$("reader-dark").onclick = () => toggleDark();

// deleteBook pushes a book delete op so the removal reaches every device.
async function deleteBook(book: Book, li: HTMLLIElement) {
  const s = state.session;
  if (!s || !confirm(t("webDeleteConfirm", { title: book.title }))) return;
  if (!/^[0-9A-Z]{26}$/.test(s.device)) {
    s.device = ulid();
    saveSession(s);
  }
  const op = {
    op_id: ulid(),
    device_id: s.device,
    entity: "book",
    entity_id: book.id,
    hlc: hlc(),
    kind: "delete",
    payload: { v: 1, n: "", c: btoa(JSON.stringify({ id: book.id })) },
  };
  try {
    await api("/sync/push", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ device_id: s.device, ops: [op] }),
    });
    li.remove();
  } catch (err) {
    $("sync-status").textContent = t("webDeleteFailed", { err: String(err) });
  }
}

$("upload-btn").onclick = () => input("upload").click();
$("upload").onchange = async () => {
  const files = input("upload").files;
  if (!files || !state.session) return;
  for (const file of Array.from(files)) {
    await uploadBook(file);
  }
  input("upload").value = "";
  await refresh();
};

const extFormat: Record<string, string> = {
  epub: "epub", pdf: "pdf", txt: "txt", mobi: "mobi", azw3: "azw3", cbz: "cbz", cbr: "cbr", fb2: "fb2", md: "md", markdown: "md", html: "html", htm: "html",
};

// uploadBook hashes the file, uploads the bytes, then announces the book
// through the op log so every device sees it.
async function uploadBook(file: File) {
  const s = state.session!;
  const format = extFormat[file.name.split(".").pop()?.toLowerCase() ?? ""];
  if (!format) {
    note(t("webUnsupportedFormat", { name: file.name }));
    return;
  }
  if (file.size <= 0 || file.size > 200 * 1024 * 1024) {
    note(t("webFileSizeLimit", { name: file.name }));
    return;
  }
  note(t("webUploading", { name: file.name }));
  if (!/^[0-9A-Z]{26}$/.test(s.device)) {
    s.device = ulid();
    saveSession(s);
  }
  const bytes = await file.arrayBuffer();
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  const hash = [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, "0")).join("");
  const put = await fetch(`${s.base}/books/${hash}?format=${format === "azw3" ? "azw3" : format}`, {
    method: "PUT",
    headers: { Authorization: `Bearer ${s.access}`, "content-length": String(file.size) },
    body: bytes,
  });
  if (!put.ok) {
    note(t("webUploadFailed", { name: file.name, status: put.status }));
    return;
  }
  const book = {
    id: hash,
    hash,
    format,
    path: "",
    size: file.size,
    title: file.name.replace(/\.[^.]+$/, ""),
    author: "",
    addedAt: new Date().toISOString(),
  };
  const op = {
    op_id: ulid(),
    device_id: s.device,
    entity: "book",
    entity_id: book.id,
    hlc: hlc(),
    kind: "upsert",
    payload: { v: 1, n: "", c: btoa(JSON.stringify(book)) },
  };
  await api("/sync/push", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ device_id: s.device, ops: [op] }),
  });
  note(t("webUploaded", { name: file.name }));
}
