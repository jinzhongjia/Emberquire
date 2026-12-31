// Bookshelf logic (Go `ui/app.go`: shelfFilterMatch, shelfCounts, bookMatches and the sort
// switch), pure so `nsh test` can pin it. The Rust store answers with `ShelfData`; this
// decides what to show.

import type { Book, ShelfData } from "./books";

/** `""` all · `"-"` unfiled · `"reading"` · `"unread"` · `"done"` · `"@tag"` · else a shelf id. */
export type ShelfFilter = string;

export type SortKey = "" | "recent" | "title" | "author" | "progress";

export const SORT_KEYS: SortKey[] = ["", "recent", "title", "author", "progress"];

export function shelfFilterMatch(data: ShelfData, filter: ShelfFilter, bookId: string): boolean {
  const shelf = data.shelfByBook[bookId] ?? "";
  const percent = data.progress[bookId] ?? 0;
  switch (filter) {
    case "":
      return true;
    case "-":
      return shelf === "";
    case "reading":
      return percent > 0 && percent < 1;
    case "unread":
      return percent === 0;
    case "done":
      return percent >= 1;
  }
  if (filter.startsWith("@")) return (data.tags[bookId] ?? []).includes(filter.slice(1));
  return shelf === filter;
}

/** Title, author or tag contains the query (case-insensitive). */
export function bookMatches(data: ShelfData, book: Book, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  if (book.title.toLowerCase().includes(q) || book.author.toLowerCase().includes(q)) return true;
  return (data.tags[book.id] ?? []).some((tag) => tag.toLowerCase().includes(q));
}

export interface ShelfCounts {
  reading: number;
  unread: number;
  done: number;
  unfiled: number;
  byShelf: Record<string, number>;
}

export function shelfCounts(data: ShelfData): ShelfCounts {
  const counts: ShelfCounts = { reading: 0, unread: 0, done: 0, unfiled: 0, byShelf: {} };
  for (const book of data.books) {
    const p = data.progress[book.id] ?? 0;
    if (p >= 1) counts.done++;
    else if (p > 0) counts.reading++;
    else counts.unread++;
    const sid = data.shelfByBook[book.id];
    if (sid) counts.byShelf[sid] = (counts.byShelf[sid] ?? 0) + 1;
    else counts.unfiled++;
  }
  return counts;
}

export function tagCounts(data: ShelfData): { name: string; count: number }[] {
  return data.tagNames.map((name) => ({ name, count: data.books.filter((b) => (data.tags[b.id] ?? []).includes(name)).length }));
}

const lower = (s: string) => s.toLowerCase();

/** The books the shelf shows: format, filter and query applied, then sorted (stable). */
export function visibleBooks(data: ShelfData, opts: { filter: ShelfFilter; query: string; format: string; sort: SortKey }): Book[] {
  const books = data.books.filter(
    (b) => (!opts.format || b.format === opts.format) && shelfFilterMatch(data, opts.filter, b.id) && bookMatches(data, b, opts.query),
  );
  const at = (b: Book) => data.progressAt[b.id] ?? 0;
  const pct = (b: Book) => data.progress[b.id] ?? 0;
  const byTitle = (a: Book, b: Book) => (lower(a.title) < lower(b.title) ? -1 : lower(a.title) > lower(b.title) ? 1 : 0);
  switch (opts.sort) {
    case "recent":
      return books.sort((a, b) => at(b) - at(a));
    case "title":
      return books.sort(byTitle);
    case "author":
      return books.sort((a, b) => {
        const x = lower(a.author.trim());
        const y = lower(b.author.trim());
        if (x === y) return byTitle(a, b);
        if (x === "" || y === "") return y === "" ? -1 : 1; // authorless books last
        return x < y ? -1 : 1;
      });
    case "progress":
      return books.sort((a, b) => (pct(a) === pct(b) ? byTitle(a, b) : pct(b) - pct(a)));
    default:
      return books;
  }
}

/** The most recently read unfinished book, for the "continue reading" strip. */
export function continueReading(data: ShelfData): Book | undefined {
  let best: Book | undefined;
  for (const b of data.books) {
    if (!(b.id in data.progressAt)) continue;
    const p = data.progress[b.id] ?? 0;
    if (p < 1 && (!best || data.progressAt[b.id] > data.progressAt[best.id])) best = b;
  }
  return best;
}

export function formats(data: ShelfData): string[] {
  return [...new Set(data.books.map((b) => b.format).filter(Boolean))].sort();
}

/** The title of the active filter (Go `currentShelfTitle`). */
export function filterTitle(data: ShelfData, filter: ShelfFilter, labels: { all: string; unfiled: string; reading: string; unread: string; done: string }): string {
  switch (filter) {
    case "":
      return labels.all;
    case "-":
      return labels.unfiled;
    case "reading":
      return labels.reading;
    case "unread":
      return labels.unread;
    case "done":
      return labels.done;
  }
  if (filter.startsWith("@")) return `#${filter.slice(1)}`;
  return data.shelves.find((s) => s.id === filter)?.name || labels.unfiled;
}
