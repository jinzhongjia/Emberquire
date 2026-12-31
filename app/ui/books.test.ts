import { expect, test } from "nsh/test";
import { type Book, filterBooks } from "./books";

const b = (id: string, title: string, author: string): Book => ({ id, hash: id, format: "epub", path: "", size: 0, title, author, addedAt: 0 });

test("filterBooks matches title or author, ignoring case", () => {
  const all = [b("1", "Dune", "Herbert"), b("2", "Emma", "Austen")];
  expect(filterBooks(all, "").length).toBe(2);
  expect(filterBooks(all, " dUnE ").map((x) => x.id)).toEqual(["1"]);
  expect(filterBooks(all, "austen").map((x) => x.id)).toEqual(["2"]);
});
