import { expect, test } from "nsh/test";
import { blockIndexAt, clampSpine, fracOfBlock, parseLocator, percentLabel, tocTarget, turnPage } from "./reader-model";

test("block index and fraction round trip, layout free", () => {
  for (const n of [1, 2, 7, 40]) {
    for (let i = 0; i < n; i++) expect(blockIndexAt(fracOfBlock(i, n), n)).toBe(i);
  }
  expect(blockIndexAt(5, 10)).toBe(9);
  expect(blockIndexAt(NaN, 10)).toBe(0);
});

test("spine clamps and progress parses", () => {
  expect(clampSpine(9, 3)).toBe(2);
  expect(clampSpine(-1, 3)).toBe(0);
  expect(percentLabel(0.456)).toBe("46%");
  expect(parseLocator("")).toBe(null);
  expect(parseLocator("{bad")).toBe(null);
  expect(parseLocator('{"kind":"epub","spineIndex":2,"y":0.5,"percent":0.3}')?.spineIndex).toBe(2);
});

test("page turns move by a viewport and cross chapters at the ends", () => {
  // a chapter spanning 4 viewports: 4 presses reach its end, the next enters chapter 2
  let pos = { spine: 0, frac: 0 };
  const seen = [pos.frac];
  for (let i = 0; i < 4; i++) {
    pos = turnPage(pos, 1, 4, 3);
    seen.push(pos.frac);
  }
  expect(seen).toEqual([0, 0.25, 0.5, 0.75, 1]);
  expect(turnPage(pos, 1, 4, 3)).toEqual({ spine: 1, frac: 0 });
  // and backwards: chapter 2 start goes to chapter 1 end
  expect(turnPage({ spine: 1, frac: 0 }, -1, 4, 3)).toEqual({ spine: 0, frac: 1 });
  // a one-page chapter (headless default) turns on the second press
  expect(turnPage({ spine: 0, frac: 0 }, 1, 1, 2)).toEqual({ spine: 0, frac: 1 });
  expect(turnPage({ spine: 0, frac: 1 }, 1, 1, 2)).toEqual({ spine: 1, frac: 0 });
  // never leaves the book
  expect(turnPage({ spine: 2, frac: 1 }, 1, 1, 3)).toEqual({ spine: 2, frac: 1 });
  expect(turnPage({ spine: 0, frac: 0 }, -1, 1, 3)).toEqual({ spine: 0, frac: 0 });
  expect(turnPage({ spine: 0, frac: 0.5 }, 1, 0, 3)).toEqual({ spine: 1, frac: 0 });
  expect(turnPage({ spine: 2, frac: 0.5 }, 1, 0, 3)).toEqual({ spine: 2, frac: 1 });
});

test("toc target resolves a fragment to a block", () => {
  const blocks = [{ kind: "p" }, { kind: "h2", id: "x" }, { kind: "p" }];
  expect(tocTarget({ title: "", href: "", spine: 1, depth: 0, fragment: "x" }, blocks)).toEqual({ spine: 1, frac: 0.5 });
  expect(tocTarget({ title: "", href: "", spine: -1, depth: 0 })).toBe(null);
});
