import { expect, test } from "nsh/test";
import { buildAccessibilityGroups, formatBookSize } from "./bookinfo";
import { setLocale } from "./i18n";

test("formatBookSize", () => {
  expect(formatBookSize(0)).toBe("");
  expect(formatBookSize(512)).toBe("512 B");
  expect(formatBookSize(1536)).toBe("1.5 KiB");
  expect(formatBookSize(3 * 1024 * 1024)).toBe("3.0 MiB");
});

test("accessibility metadata groups like the Go dialog", () => {
  setLocale("en");
  expect(buildAccessibilityGroups({})).toEqual([]);
  const groups = buildAccessibilityGroups({
    accessModes: ["textual", "visual"],
    accessModeSufficient: ["textual,visual"],
    accessibilityFeatures: ["alternativeText", "tableOfContents", "mathml", "captions"],
    accessibilityHazards: ["noFlashingHazard"],
    conformsTo: ["EPUB-A11Y-1.1"],
    accessibilitySummary: "  Fully navigable.  ",
  });
  expect(groups.map((g) => g.title)).toEqual(["Ways of Reading", "Visual", "Read Aloud & Auditory", "Navigation", "Other Features", "Hazards", "Conformance", "Accessibility Summary"]);
  expect(groups[0].rows[1].value).toBe("Textual+Visual");
  expect(groups[7].rows[0].value).toBe("Fully navigable.");
  setLocale("zh-Hans");
});
