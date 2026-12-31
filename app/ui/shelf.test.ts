import { expect, test } from "nsh/test";
import { type Book, emptyShelfData, type ShelfData } from "./books";
import { bookMatches, continueReading, filterTitle, formats, shelfCounts, shelfFilterMatch, tagCounts, visibleBooks } from "./shelf";

const b = (id: string, title: string, author: string, format = "epub"): Book => ({ id, hash: id, format, path: "", size: 0, title, author, addedAt: "2026-12-31T00:00:00Z" });

const data: ShelfData = {
  ...emptyShelfData,
  books: [b("1", "Dune", "Herbert"), b("2", "Emma", "Austen", "pdf"), b("3", "Zen", ""), b("4", "Ada", "Zed")],
  shelves: [{ id: "s1", name: "SciFi", createdAt: "" }],
  shelfByBook: { "1": "s1" },
  progress: { "1": 0.5, "2": 1, "4": 0.1 },
  progressAt: { "1": 100, "4": 300 },
  tags: { "2": ["classic"], "3": ["Misc"] },
  tagNames: ["Misc", "classic"],
};
const ids = (books: Book[]) => books.map((x) => x.id);
const all = { filter: "", query: "", format: "", sort: "" } as const;

test("shelfFilterMatch: reading / unread / done / unfiled / shelf / tag", () => {
  const pick = (f: string) => data.books.filter((x) => shelfFilterMatch(data, f, x.id)).map((x) => x.id);
  expect(pick("")).toEqual(["1", "2", "3", "4"]);
  expect(pick("reading")).toEqual(["1", "4"]);
  expect(pick("unread")).toEqual(["3"]);
  expect(pick("done")).toEqual(["2"]);
  expect(pick("-")).toEqual(["2", "3", "4"]);
  expect(pick("s1")).toEqual(["1"]);
  expect(pick("@classic")).toEqual(["2"]);
});

test("bookMatches: title, author and tag, case-insensitive", () => {
  expect(bookMatches(data, data.books[0], " dUnE ")).toBe(true);
  expect(bookMatches(data, data.books[1], "austen")).toBe(true);
  expect(bookMatches(data, data.books[1], "CLASS")).toBe(true);
  expect(bookMatches(data, data.books[0], "emma")).toBe(false);
  expect(bookMatches(data, data.books[0], "")).toBe(true);
});

test("shelfCounts and tagCounts", () => {
  expect(shelfCounts(data)).toEqual({ reading: 2, unread: 1, done: 1, unfiled: 3, byShelf: { s1: 1 } });
  expect(tagCounts(data)).toEqual([{ name: "Misc", count: 1 }, { name: "classic", count: 1 }]);
});

test("visibleBooks sorts like the Go shelf and applies format + query", () => {
  expect(ids(visibleBooks(data, { ...all, sort: "title" }))).toEqual(["4", "1", "2", "3"]);
  expect(ids(visibleBooks(data, { ...all, sort: "author" }))).toEqual(["2", "1", "4", "3"]); // Austen, Herbert, Zed, none last
  expect(ids(visibleBooks(data, { ...all, sort: "progress" }))).toEqual(["2", "1", "4", "3"]);
  expect(ids(visibleBooks(data, { ...all, sort: "recent" }))).toEqual(["4", "1", "2", "3"]);
  expect(ids(visibleBooks(data, { ...all, format: "pdf" }))).toEqual(["2"]);
  expect(ids(visibleBooks(data, { ...all, filter: "reading", query: "ada" }))).toEqual(["4"]);
  expect(ids(visibleBooks(data, all))).toEqual(["1", "2", "3", "4"]);
});

test("continueReading, formats, filterTitle", () => {
  expect(continueReading(data)?.id).toBe("4");
  expect(continueReading({ ...emptyShelfData, books: [b("0", "Opened", "A")], progress: { "0": 0 }, progressAt: { "0": 10 } })?.id).toBe("0");
  expect(continueReading(emptyShelfData)).toBeUndefined();
  expect(formats(data)).toEqual(["epub", "pdf"]);
  const labels = { all: "All", unfiled: "Unfiled", reading: "Reading", unread: "Unread", done: "Done" };
  expect(filterTitle(data, "s1", labels)).toBe("SciFi");
  expect(filterTitle(data, "@x", labels)).toBe("#x");
  expect(filterTitle(data, "gone", labels)).toBe("Unfiled");
});
