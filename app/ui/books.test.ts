import { expect, test } from "nsh/test";
import { t, setLocale } from "./i18n";

test("messages: plurals and placeholders follow the Go catalog", () => {
  setLocale("zh-Hans");
  expect(t("shelfBookCount", { count: 3 })).toBe("3 本书");
  expect(t("shelfDeleteCollectionConfirm", { name: "科幻" })).toBe("删除分组「科幻」？");
  setLocale("en");
  expect(t("shelfBookCount", { count: 1 })).toBe("1 book");
  expect(t("shelfBookCount", { count: 2 })).toBe("2 books");
  expect(t("shelfFilterReading")).toBe("Reading");
  setLocale("zh-Hans");
});
