// `nsh test` runs this headless against the real Rust core and fixtures
// (`reader-app.tsx` opens `core/tests/fixtures/<book>.epub`). The native
// renderer is used here because a headless WebView has no page to click; the
// shell (page turns, progress, contents, search, footnote sheet) is the same
// one the app runs with the WebView renderer.
import { expect, open, test } from "nsh/test";

test("next / previous page: inside a chapter, across chapters, and back", async () => {
  const app = await open("./reader-app.tsx");
  await app.press("Open book");
  expect(app.shows("Chapter One")).toBe(true);
  expect(app.texts().some((t) => t.startsWith("1/2"))).toBe(true);

  // headless a chapter is one viewport (pages = 1): the first press reaches
  // the end of chapter 1, the second enters chapter 2
  await app.press("Next page");
  expect(app.texts().some((t) => t.startsWith("1/2"))).toBe(true);
  await app.press("Next page");
  await app.waitFor("text:/^Second chapter text/");
  expect(app.texts().some((t) => t.startsWith("2/2"))).toBe(true);

  // back from the start of chapter 2 lands at the end of chapter 1
  await app.press("Previous page");
  expect(app.texts().some((t) => t.startsWith("1/2"))).toBe(true);
  await app.waitFor("text:After the image.");
});

test("reading progress is saved to the library and restored on reopen", async () => {
  const app = await open("./reader-app.tsx");
  await app.press("Open book");
  expect(app.texts().some((t) => t.startsWith("1/2"))).toBe(true);
  await app.press("Next page");
  await app.press("Next page");
  await app.waitFor("text:/^Second chapter text/");
  expect(app.texts().some((t) => t.startsWith("2/2"))).toBe(true);

  await app.press("Close reader");
  expect(app.shows("Open book")).toBe(true);
  await app.press("Open book");
  // the fresh ReaderScreen loads the locator saved in reading_state
  expect(app.texts().some((t) => t.startsWith("2/2"))).toBe(true);
  await app.waitFor("text:/^Second chapter text/");
});

test("table of contents jumps to a chapter", async () => {
  const app = await open("./reader-app.tsx");
  await app.press("Open book");
  await app.press("Open contents");
  await app.waitFor("text:Chapter Two");
  await app.press("Go to Chapter Two");
  await app.waitFor("text:/^Second chapter text/");
  expect(app.texts().some((t) => t.startsWith("2/2"))).toBe(true);
});

test("a footnote reference opens its text in a sheet", async () => {
  const app = await open("./reader-app.tsx");
  await app.press("Open book");
  await app.press("[1]");
  await app.waitFor("text:1. Footnote text number 1.");
  await app.press("Close footnote");
  await app.waitFor("text:1. Footnote text number 1.", { state: "gone" });
});

test("in-book search lists hits and jumps to one", async () => {
  const app = await open("./reader-app.tsx");
  await app.press("Open book");
  await app.press("Open search");
  await app.type("label:Search in book", "second chapter");
  await app.press("Run search");
  await app.waitFor("text:Chapter 2");
  await app.press("Chapter 2");
  await app.waitFor("text:/^Second chapter text/");
  expect(app.texts().some((t) => t.startsWith("2/2"))).toBe(true);
});
