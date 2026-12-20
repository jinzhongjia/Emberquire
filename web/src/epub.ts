// Minimal zero-dependency EPUB reader for the browser: parses the ZIP
// central directory, inflates entries with DecompressionStream, resolves
// the OPF spine, and sanitizes each XHTML chapter for a sandboxed iframe.

type ZipEntry = { name: string; method: number; data: Uint8Array };

const decoder = new TextDecoder();

function dirOf(path: string): string {
  return path.includes("/") ? path.slice(0, path.lastIndexOf("/") + 1) : "";
}

async function inflate(raw: Uint8Array): Promise<Uint8Array> {
  const ds = new DecompressionStream("deflate-raw");
  const stream = new Blob([raw as BlobPart]).stream().pipeThrough(ds);
  return new Uint8Array(await new Response(stream).arrayBuffer());
}

// unzip reads only the entries listed in the central directory.
export async function unzip(buffer: ArrayBuffer): Promise<Map<string, Uint8Array>> {
  const data = new Uint8Array(buffer);
  const view = new DataView(buffer);
  // Locate the end-of-central-directory record (scan the tail).
  let eocd = -1;
  for (let i = data.length - 22; i >= 0; i--) {
    if (view.getUint32(i, true) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd < 0) throw new Error("不是有效的 ZIP/EPUB 文件");
  const count = view.getUint16(eocd + 10, true);
  let offset = view.getUint32(eocd + 16, true);
  const entries: ZipEntry[] = [];
  for (let i = 0; i < count && offset < data.length - 4; i++) {
    if (view.getUint32(offset, true) !== 0x02014b50) break;
    const method = view.getUint16(offset + 10, true);
    const size = view.getUint32(offset + 20, true);
    const nameLen = view.getUint16(offset + 28, true);
    const extraLen = view.getUint16(offset + 30, true);
    const commentLen = view.getUint16(offset + 32, true);
    const local = view.getUint32(offset + 42, true);
    const name = decoder.decode(data.subarray(offset + 46, offset + 46 + nameLen));
    if (method === 0 || method === 8) {
      const lName = view.getUint16(local + 26, true);
      const lExtra = view.getUint16(local + 28, true);
      const start = local + 30 + lName + lExtra;
      entries.push({ name, method, data: data.subarray(start, start + size) });
    }
    offset += 46 + nameLen + extraLen + commentLen;
  }
  const files = new Map<string, Uint8Array>();
  for (const entry of entries.slice(0, 10000)) {
    files.set(entry.name, entry.method === 8 ? await inflate(entry.data) : entry.data);
  }
  return files;
}

export type Chapter = { href: string; html: string; blobs: string[] };

export class EpubBook {
  title = "";
  spine: string[] = [];
  toc: { label: string; index: number }[] = [];
  private files: Map<string, Uint8Array>;
  private manifest = new Map<string, { href: string; media: string }>();
  private blobs: string[] = [];

  private constructor(files: Map<string, Uint8Array>) {
    this.files = files;
  }

  static async open(buffer: ArrayBuffer): Promise<EpubBook> {
    const files = await unzip(buffer);
    const book = new EpubBook(files);
    const container = files.get("META-INF/container.xml");
    if (!container) throw new Error("缺少 container.xml");
    const cdoc = new DOMParser().parseFromString(decoder.decode(container), "application/xml");
    const opfPath = cdoc.querySelector("rootfile")?.getAttribute("full-path");
    if (!opfPath || !files.has(opfPath)) throw new Error("找不到 OPF 包文件");
    book.base = opfPath.includes("/") ? opfPath.slice(0, opfPath.lastIndexOf("/") + 1) : "";
    const opf = new DOMParser().parseFromString(decoder.decode(files.get(opfPath)!), "application/xml");
    if (opf.querySelector("parsererror")) throw new Error("OPF 解析失败");
    book.title = opf.getElementsByTagNameNS("*", "title")[0]?.textContent?.trim() ?? "";
    for (const item of Array.from(opf.querySelectorAll("manifest > item"))) {
      book.manifest.set(item.getAttribute("id") ?? "", {
        href: book.base + (item.getAttribute("href") ?? ""),
        media: item.getAttribute("media-type") ?? "",
      });
    }
    for (const ref of Array.from(opf.querySelectorAll("spine > itemref"))) {
      const item = book.manifest.get(ref.getAttribute("idref") ?? "");
      if (item) book.spine.push(item.href);
    }
    if (book.spine.length === 0) throw new Error("EPUB spine 为空");
    book.loadTOC(opf);
    return book;
  }

  private base = "";

  get pages() {
    return this.spine.length;
  }

  // loadTOC fills toc from the EPUB3 nav document or the EPUB2 NCX.
  private loadTOC(opf: Document) {
    const nav = this.manifestList(opf).find((i) => (i.properties ?? "").includes("nav"));
    if (nav) {
      const raw = this.files.get(nav.href);
      if (raw) {
        const doc = new DOMParser().parseFromString(decoder.decode(raw), "application/xhtml+xml");
        const navEl = Array.from(doc.querySelectorAll("nav")).find((n) => /toc/.test(n.getAttribute("epub:type") ?? n.getAttributeNS("http://www.idpf.org/2007/ops", "type") ?? ""));
        for (const a of Array.from((navEl ?? doc).querySelectorAll("a"))) {
          this.addTOCEntry(a.textContent ?? "", dirOf(nav.href), a.getAttribute("href") ?? "");
        }
        if (this.toc.length > 0) return;
      }
    }
    const ncx = this.manifestList(opf).find((i) => i.media === "application/x-dtbncx+xml");
    const ncxHref = ncx?.href ?? (opf.querySelector("spine")?.getAttribute("toc") ? this.manifest.get(opf.querySelector("spine")!.getAttribute("toc")!)?.href : undefined);
    if (!ncxHref) return;
    const raw = this.files.get(ncxHref);
    if (!raw) return;
    const doc = new DOMParser().parseFromString(decoder.decode(raw), "application/xml");
    for (const point of Array.from(doc.querySelectorAll("navPoint"))) {
      const label = point.querySelector("navLabel > text, navLabel text")?.textContent ?? "";
      const src = point.querySelector("content")?.getAttribute("src") ?? "";
      this.addTOCEntry(label, dirOf(ncxHref), src);
    }
  }

  private manifestList(opf: Document): { href: string; media: string; properties?: string }[] {
    return Array.from(opf.querySelectorAll("manifest > item")).map((item) => ({
      href: this.base + (item.getAttribute("href") ?? ""),
      media: item.getAttribute("media-type") ?? "",
      properties: item.getAttribute("properties") ?? undefined,
    }));
  }

  private addTOCEntry(label: string, base: string, href: string) {
    const target = this.resolve(base, href.split("#")[0]);
    const index = this.spine.indexOf(target);
    const text = label.trim();
    if (text && index >= 0) {
      this.toc.push({ label: text, index });
    }
  }

  private blobUrl(path: string): string {
    const data = this.files.get(path);
    if (!data) return "";
    const ext = path.slice(path.lastIndexOf(".")).toLowerCase();
    const media =
      ext === ".png" ? "image/png" :
      ext === ".jpg" || ext === ".jpeg" ? "image/jpeg" :
      ext === ".gif" ? "image/gif" :
      ext === ".webp" ? "image/webp" :
      ext === ".svg" ? "image/svg+xml" :
      ext === ".woff" ? "font/woff" :
      ext === ".woff2" ? "font/woff2" :
      ext === ".ttf" ? "font/ttf" :
      ext === ".otf" ? "font/otf" :
      "application/octet-stream";
    const url = URL.createObjectURL(new Blob([data as BlobPart], { type: media }));
    this.blobs.push(url);
    return url;
  }

  private resolve(base: string, href: string): string {
    try {
      return decodeURIComponent(new URL(href, "https://epub/" + base).pathname.slice(1));
    } catch {
      return "";
    }
  }

  // chapter returns sanitized standalone HTML for spine[index]; scale
  // adjusts the injected base font size.
  chapter(index: number, scale = 1, dark = false): string {
    if (index < 0 || index >= this.spine.length) return "";
    const href = this.spine[index];
    const raw = this.files.get(href);
    if (!raw) return "<p>章节缺失。</p>";
    const dir = href.includes("/") ? href.slice(0, href.lastIndexOf("/") + 1) : "";
    const doc = new DOMParser().parseFromString(decoder.decode(raw), "application/xhtml+xml");
    for (const el of Array.from(doc.querySelectorAll("script,iframe,object,embed,form,audio,video,source,link"))) {
      el.remove();
    }
    const walker = doc.createTreeWalker(doc.documentElement, NodeFilter.SHOW_ELEMENT);
    const toStrip: { el: Element; attr: string }[] = [];
    let node = walker.nextNode() as Element | null;
    while (node) {
      for (const attr of Array.from(node.attributes)) {
        if (attr.name.toLowerCase().startsWith("on") || /^https?:/i.test(attr.value.trim())) {
          toStrip.push({ el: node, attr: attr.name });
        }
      }
      node = walker.nextNode() as Element | null;
    }
    for (const { el, attr } of toStrip) el.removeAttribute(attr);
    for (const img of Array.from(doc.querySelectorAll("img, image"))) {
      const src = img.getAttribute("src") ?? img.getAttribute("xlink:href") ?? img.getAttribute("href");
      if (!src) continue;
      const url = this.blobUrl(this.resolve(dir, src));
      if (url) {
        img.setAttribute("src", url);
      } else {
        img.remove();
      }
    }
    for (const styleEl of Array.from(doc.querySelectorAll("style"))) {
      // Rewrite archive-relative url() references; drop external URLs.
      const css = styleEl.textContent ?? "";
      styleEl.textContent = css.replace(/url\((['"]?)([^)'"]+)\1\)/g, (_m, _q, target: string) => {
        if (/^(data:|blob:|https?:)/i.test(target)) return "url(about:blank)";
        const url = this.blobUrl(this.resolve(dir, target));
        return url ? `url(${url})` : "none";
      });
    }
    const style = doc.createElement("style");
    style.textContent =
      `body{max-width:46rem;margin:0 auto;padding:2rem;font:${Math.round(19 * scale)}px/1.9 Georgia,serif;overflow-wrap:anywhere;${dark ? "background:#16181d;color:#d6d8dc;" : ""}}img{max-width:100%;height:auto}`;
    doc.documentElement.querySelector("head")?.appendChild(style) ??
      doc.documentElement.insertBefore(style, doc.documentElement.firstChild);
    return "<!doctype html>" + doc.documentElement.outerHTML;
  }

  close() {
    for (const url of this.blobs) URL.revokeObjectURL(url);
    this.blobs = [];
  }
}
