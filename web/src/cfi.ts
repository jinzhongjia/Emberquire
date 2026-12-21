// EPUB CFI subset for the web reader: parses element/text steps and character
// offsets (plus ID assertions) and resolves them in a DOM Document. Temporal
// and spatial offsets are ignored by this reader.

export type CfiStep = { index: number; id?: string };
export type CfiPath = { steps: CfiStep[]; charOffset?: number };

function splitTopLevelCommas(s: string): string[] {
  const out: string[] = [];
  let start = 0;
  let depth = 0;
  let inBracket = false;
  let escaped = false;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (escaped) {
      escaped = false;
      continue;
    }
    if (c === "^") {
      escaped = true;
      continue;
    }
    if (c === "[") {
      inBracket = true;
      depth++;
      continue;
    }
    if (c === "]") {
      inBracket = false;
      depth = Math.max(0, depth - 1);
      continue;
    }
    if (c === "," && !inBracket && depth === 0) {
      out.push(s.slice(start, i));
      start = i + 1;
    }
  }
  out.push(s.slice(start));
  return out;
}

function parseOnePath(path: string): CfiPath | null {
  // Use the portion after the first indirection.
  let body = path;
  let indirection = -1;
  let escaped = false;
  let inBracket = false;
  for (let i = 0; i < body.length; i++) {
    const c = body[i];
    if (escaped) {
      escaped = false;
      continue;
    }
    if (c === "^") {
      escaped = true;
      continue;
    }
    if (c === "[") inBracket = true;
    else if (c === "]") inBracket = false;
    else if (c === "!" && !inBracket) {
      indirection = i;
      break;
    }
  }
  if (indirection >= 0) body = body.slice(indirection + 1);
  // Strip assertions from the body and capture step IDs.
  const steps: CfiStep[] = [];
  let i = 0;
  let charOffset: number | undefined;
  while (i < body.length) {
    const c = body[i];
    if (c === "^") {
      i += 2;
      continue;
    }
    if (c === "[") {
      let depth = 1;
      let j = i + 1;
      while (j < body.length && depth > 0) {
        if (body[j] === "^") {
          j += 2;
          continue;
        }
        if (body[j] === "[") depth++;
        else if (body[j] === "]") depth--;
        j++;
      }
      i = j;
      continue;
    }
    if (c === "/") {
      i++;
      const start = i;
      while (i < body.length && body[i] >= "0" && body[i] <= "9") i++;
      if (i === start) return null;
      const index = Number(body.slice(start, i));
      let id: string | undefined;
      if (body[i] === "[") {
        let j = i + 1;
        let raw = "";
        let esc = false;
        while (j < body.length) {
          const ch = body[j];
          if (esc) {
            raw += ch;
            esc = false;
            j++;
            continue;
          }
          if (ch === "^") {
            esc = true;
            j++;
            continue;
          }
          if (ch === "]") break;
          raw += ch;
          j++;
        }
        if (raw && !raw.includes(",") && !raw.includes(";")) id = raw;
        i = j < body.length ? j + 1 : j;
      }
      steps.push({ index, id });
      continue;
    }
    if (c === ":") {
      i++;
      const start = i;
      while (i < body.length && body[i] >= "0" && body[i] <= "9") i++;
      if (i > start) charOffset = Number(body.slice(start, i));
      continue;
    }
    // Skip temporal/spatial offsets, assertions and separators gracefully.
    i++;
  }
  if (steps.length === 0) return null;
  return { steps, charOffset };
}

// parseCFI parses a CFI point (or the start location of a range) into content
// steps. It returns null for malformed input.
export function parseCFI(cfi: string): CfiPath | null {
  const trimmed = cfi.trim();
  if (!trimmed.startsWith("epubcfi(") || !trimmed.endsWith(")")) return null;
  const inner = trimmed.slice("epubcfi(".length, -1);
  const parts = splitTopLevelCommas(inner);
  if (parts.length === 0) return null;
  if (parts.length === 1) return parseOnePath(parts[0]);
  // Range: concatenate parent and start subpaths if they share a document.
  const parent = parseOnePath(parts[0]);
  if (!parent) return null;
  const startPart = parts[1] ?? "";
  if (!startPart.trim()) return parent;
  const start = parseOnePath(startPart);
  if (!start) return null;
  return { steps: [...parent.steps, ...start.steps], charOffset: start.charOffset };
}

export type ResolvedPoint = {
  node: Node;
  offset: number;
  isText: boolean;
};

function elementChildren(parent: Node): Element[] {
  const out: Element[] = [];
  const children = parent.childNodes;
  for (let i = 0; i < children.length; i++) {
    const n = children[i];
    if (n.nodeType === 1) out.push(n as Element);
  }
  return out;
}

function nodeId(node: Node): string {
  if (node.nodeType !== 1) return "";
  const el = node as Element;
  return el.getAttribute("id") ?? el.getAttribute("xml:id") ?? "";
}

type TextChunk = { text: string; nodes: Text[]; starts: number[] };

function textChunks(parent: Node): TextChunk[] {
  let elementCount = 0;
  for (let i = 0; i < parent.childNodes.length; i++) {
    if (parent.childNodes[i].nodeType === 1) elementCount++;
  }
  const chunks: TextChunk[] = [];
  for (let i = 0; i <= elementCount; i++) chunks.push({ text: "", nodes: [], starts: [] });
  let cur = 0;
  for (let i = 0; i < parent.childNodes.length; i++) {
    const n = parent.childNodes[i];
    if (n.nodeType === 1) {
      cur++;
      continue;
    }
    if (n.nodeType === 3) {
      const ch = chunks[Math.min(cur, chunks.length - 1)];
      ch.starts.push(ch.text.length);
      ch.nodes.push(n as Text);
      ch.text += (n as Text).data ?? "";
    }
  }
  return chunks;
}

// resolveCFI resolves the content path of a CFI against a DOM Document.
export function resolveCFI(doc: Document, cfi: string): ResolvedPoint | null {
  const parsed = parseCFI(cfi);
  if (!parsed || parsed.steps.length === 0) return null;
  let cur: Node | null = doc.documentElement;
  if (!cur) return null;
  let isText = false;
  let chunk: TextChunk | null = null;
  for (let si = 0; si < parsed.steps.length; si++) {
    const step = parsed.steps[si];
    if (!cur) return null;
    if (step.index < 0) return null;
    if (step.index % 2 === 1) {
      const chunks = textChunks(cur);
      const ci = (step.index - 1) / 2;
      if (ci < 0 || ci >= chunks.length) return null;
      chunk = chunks[ci];
      isText = true;
      if (si !== parsed.steps.length - 1) return null;
      break;
    }
    if (step.index === 0) return null;
    const elems = elementChildren(cur);
    let candidate: Element | null = elems[step.index / 2 - 1] ?? null;
    if (step.id) {
      if (!candidate || nodeId(candidate) !== step.id) {
        const found = doc.getElementById(step.id);
        if (!found) return null;
        candidate = found;
      }
    }
    if (!candidate) return null;
    cur = candidate;
  }
  if (isText) {
    if (!chunk || chunk.nodes.length === 0) return null;
    const target = parsed.charOffset ?? 0;
    let node = chunk.nodes[chunk.nodes.length - 1];
    let offset = (node.data ?? "").length;
    for (let i = 0; i < chunk.nodes.length; i++) {
      const start = chunk.starts[i];
      const len = (chunk.nodes[i].data ?? "").length;
      if (target <= start + len) {
        node = chunk.nodes[i];
        offset = Math.max(0, target - start);
        break;
      }
    }
    return { node, offset, isText: true };
  }
  return cur ? { node: cur, offset: 0, isText: false } : null;
}

export function scrollToCFI(frame: HTMLIFrameElement, cfi: string): boolean {
  const doc = frame.contentDocument;
  const win = frame.contentWindow;
  if (!doc || !win) return false;
  const point = resolveCFI(doc, cfi);
  if (!point) return false;
  try {
    let rect: DOMRect | null = null;
    if (point.isText && typeof doc.createRange === "function") {
      const range = doc.createRange();
      const textNode = point.node as Text;
      const len = (textNode.data ?? "").length;
      range.setStart(textNode, Math.min(Math.max(0, point.offset), len));
      range.setEnd(textNode, Math.min(Math.max(0, point.offset), len));
      rect = range.getBoundingClientRect();
      if (rect && rect.width === 0 && rect.height === 0) rect = null;
    }
    if (!rect && point.node.nodeType === 1) {
      rect = (point.node as Element).getBoundingClientRect();
    }
    if (rect) {
      win.scrollTo({ top: Math.max(0, win.scrollY + rect.top - 80) });
    } else if (point.node.nodeType === 1) {
      (point.node as Element).scrollIntoView?.();
    }
    return true;
  } catch {
    return false;
  }
}
