// `nsh test` runs this headless against the real Rust library (in memory).
import { expect, open, test } from "nsh/test";

test("bookshelf adds, filters and removes books through Rust", async () => {
  const app = await open("./App.tsx");
  await app.press("Add sample");
  await app.press("Add sample");
  expect(app.texts().filter((t) => t.startsWith("Sample book")).length).toBe(2);
  await app.press("Remove Sample book 1");
  expect(app.texts().filter((t) => t.startsWith("Sample book")).length).toBe(1);
});
