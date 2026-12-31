// `nsh test` runs this headless against the real Rust library (in memory).
import { expect, open, test } from "nsh/test";

const sampleTitles = (app: { texts(): string[] }) => app.texts().filter((t) => t.startsWith("Sample book"));

test("bookshelf adds, searches and removes books through Rust", async () => {
  const app = await open("./App.tsx");
  await app.press("Add sample");
  await app.press("Add sample");
  expect(sampleTitles(app).length).toBe(2);
  await app.type("label:搜索", "book 1");
  expect(sampleTitles(app)).toEqual(["Sample book 1"]);
  app.onDialog(() => null);
  await app.press("label:删除 Sample book 1");
  expect(sampleTitles(app)).toEqual(["Sample book 1"]); // dismissing the confirm keeps the book
  app.onDialog((dialog) => (dialog.title === "删除《Sample book 1》？" ? "删除" : null));
  await app.press("label:删除 Sample book 1");
  expect(app.dialogs()[1].title).toBe("删除《Sample book 1》？");
  expect(sampleTitles(app)).toEqual([]);
  await app.press("重置筛选");
  expect(sampleTitles(app)).toEqual(["Sample book 2"]);
});

test("collections group books and the sidebar counts follow", async () => {
  const app = await open("./App.tsx");
  await app.press("Add sample");
  await app.press("Add sample");
  await app.press("label:新建分组");
  await app.type("label:分组名", "科幻");
  await app.press("label:创建");
  // The Move button cycles unfiled → each collection → unfiled.
  await app.press("label:分组 Sample book 1");
  await app.press("label:科幻");
  expect(sampleTitles(app)).toEqual(["Sample book 1"]);
  await app.press("label:重命名分组 科幻");
  await app.clear("label:分组名");
  await app.type("label:分组名", "幻想");
  await app.press("label:保存组名");
  expect(app.texts()).toContain("幻想");
  expect(sampleTitles(app)).toEqual(["Sample book 1"]);
  await app.press("label:未归档");
  expect(sampleTitles(app)).toEqual(["Sample book 2"]);
  await app.press("label:全部");
  expect(sampleTitles(app).length).toBe(2);
  app.onDialog((dialog) => (dialog.title === "删除分组「幻想」？" ? "删除" : null));
  await app.press("label:删除分组 幻想");
  expect(app.dialogs()[0].title).toBe("删除分组「幻想」？");
  expect(sampleTitles(app).length).toBe(2); // books survive their collection
});

test("tags can be added, used as filters and removed", async () => {
  const app = await open("./App.tsx");
  await app.press("Add sample");
  await app.press("label:标签… Sample book 1");
  await app.type("label:标签名", "硬核");
  await app.press("label:添加");
  expect(app.texts()).toContain("#硬核 ×");
  await app.press("# 硬核");
  expect(sampleTitles(app)).toEqual(["Sample book 1"]);
  await app.press("label:删除 #硬核");
  expect(app.texts()).not.toContain("#硬核 ×");
});

test("book info dialog opens and closes", async () => {
  const app = await open("./App.tsx");
  await app.press("Add sample");
  await app.press("label:书籍信息… Sample book 1");
  expect(app.texts()).toContain("书籍信息");
  expect(app.texts()).toContain("本书未提供无障碍元数据。");
  await app.press("label:关闭");
  expect(app.texts()).not.toContain("本书未提供无障碍元数据。");
});

test("sort and format controls persist as synced settings", async () => {
  const app = await open("./App.tsx");
  await app.press("Add sample");
  expect(app.texts()).toContain("排序: 导入时间");
  await app.press("label:排序");
  expect(app.texts()).toContain("排序: 最近阅读");
  await app.press("label:格式");
  expect(app.texts()).toContain("格式: EPUB");
  await app.press("label:格式");
  expect(app.texts()).toContain("格式: 全部");
});
