/** Shapes of `emberquire_core::render` as JSON, and the reader's pure helpers. */

export interface Span {
  t: string;
  b?: boolean;
  i?: boolean;
  /** Ruby annotation above `t`. */
  rt?: string;
  href?: string;
  /** Footnote body: this span is a note reference. */
  note?: string;
}

export interface Block {
  kind: string;
  spans?: Span[];
  src?: string;
  alt?: string;
  /** `img`: size in CSS pixels when the book states it. */
  w?: number;
  h?: number;
  id?: string;
}

export interface TocEntry {
  title: string;
  href: string;
  spine: number;
  depth: number;
  fragment?: string;
}

export interface SearchHit {
  spine: number;
  offset: number;
  frac: number;
  snippet: string;
}

export interface Locator {
  kind: string;
  href?: string;
  spineIndex: number;
  /** Fraction inside the chapter. */
  y: number;
  /** Fraction of the book. */
  percent: number;
}

export interface BookInfo {
  title: string;
  author: string;
  language: string;
  direction: "ltr" | "rtl" | "vertical-rl";
  spineLength: number;
}

export interface Position {
  spine: number;
  frac: number;
}

/** What a renderer (native text or WebView) gives the reader shell, and takes from it. */
export interface Controls {
  /** Shows a fraction of the current chapter (0 = start, 1 = end). */
  seek: (frac: number) => void;
  /** Highlights `text` in the chapter where the renderer can. */
  find: (text: string) => void;
}

export function clamp01(n: number): number {
  return Number.isFinite(n) ? Math.min(1, Math.max(0, n)) : 0;
}

export function clampSpine(i: number, len: number): number {
  return Math.min(Math.max(0, Math.floor(i) || 0), Math.max(0, len - 1));
}

export function percentLabel(p: number): string {
  return `${Math.round(clamp01(p) * 100)}%`;
}

/** Block index for a chapter fraction, and back: progress is stored layout-free. */
export function blockIndexAt(frac: number, count: number): number {
  if (count <= 1) return 0;
  return Math.min(count - 1, Math.round(clamp01(frac) * (count - 1)));
}

export function fracOfBlock(index: number, count: number): number {
  return count <= 1 ? 0 : clamp01(index / (count - 1));
}

/**
 * One page turn, in reading order. `pages` is how many viewports the chapter
 * spans: a page moves `1 / pages` of the chapter, and past either end the
 * position lands in the adjacent chapter (or stays at the book's ends).
 * Layout-free, so the shell decides and the renderer only seeks.
 */
export function turnPage(pos: Position, dir: 1 | -1, pages: number, spineLength: number): Position {
  const len = Math.max(1, Math.floor(spineLength) || 1);
  const here = clampSpine(pos.spine, len);
  const step = 1 / Math.max(1, Math.floor(pages) || 1);
  const f = clamp01(pos.frac) + dir * step;
  if (f > 1 + 1e-9) {
    return here + 1 < len ? { spine: here + 1, frac: 0 } : { spine: here, frac: 1 };
  }
  if (f < -1e-9) {
    return here > 0 ? { spine: here - 1, frac: 1 } : { spine: 0, frac: 0 };
  }
  return { spine: here, frac: clamp01(f) };
}

/** The chapter a TOC entry opens, with the place inside it when its fragment is known. */
export function tocTarget(e: TocEntry, blocks?: Block[]): Position | null {
  if (e.spine < 0) return null;
  if (e.fragment && blocks) {
    const at = blocks.findIndex((b) => b.id === e.fragment);
    if (at >= 0) return { spine: e.spine, frac: fracOfBlock(at, blocks.length) };
  }
  return { spine: e.spine, frac: 0 };
}

export function parseLocator(json: string): Locator | null {
  if (!json) return null;
  try {
    const l = JSON.parse(json) as Locator;
    return typeof l.spineIndex === "number" ? l : null;
  } catch {
    return null;
  }
}
