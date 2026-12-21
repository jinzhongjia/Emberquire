import { describe, expect, it } from "vitest";
import { mergeProgressLocator, locatorForMark } from "./locator";
import { parseCFI, resolveCFI } from "./cfi";

describe("web locator cfi preservation", () => {
  it("preserves cfi and percent when writing the same chapter", () => {
    const previous = { kind: "epub", spineIndex: 2, cfi: "epubcfi(/6/4!/4/2/1:7)", percent: 0.42 };
    const next = mergeProgressLocator("epub", 2, 10, previous);
    expect(next.cfi).toBe(previous.cfi);
    expect(next.spineIndex).toBe(2);
    expect(next.percent).toBe(0.42);
  });

  it("drops cfi when the chapter changes", () => {
    const previous = { kind: "epub", spineIndex: 2, cfi: "epubcfi(/6/4!/4/2/1:7)", percent: 0.42 };
    const next = mergeProgressLocator("epub", 3, 10, previous);
    expect(next.cfi).toBeUndefined();
    expect(next.spineIndex).toBe(3);
    expect(next.percent).toBeCloseTo(0.4);
  });

  it("does not attach cfi to old locators or page formats", () => {
    expect(mergeProgressLocator("epub", 0, 4, { spineIndex: 0 }).cfi).toBeUndefined();
    const pdf = mergeProgressLocator("pdf", 2, 10, { kind: "pdf", spineIndex: 2, cfi: "x", percent: 0.5 });
    expect(pdf.cfi).toBeUndefined();
    expect(pdf.page).toBe(2);
  });

  it("marks use the same preservation rule", () => {
    const mark = locatorForMark("epub", 1, 3, { spineIndex: 1, cfi: "epubcfi(/6/4!/4/2/1:0)", percent: 0.5 });
    expect(mark.cfi).toBe("epubcfi(/6/4!/4/2/1:0)");
    expect(locatorForMark("epub", 2, 3, { spineIndex: 1, cfi: "epubcfi(/6/4!/4/2/1:0)" }).cfi).toBeUndefined();
  });
});

describe("web cfi subset parser", () => {
  it("parses element steps and character offsets after indirection", () => {
    const parsed = parseCFI("epubcfi(/6/4[idref]!/4/2/1:12)");
    expect(parsed).not.toBeNull();
    expect(parsed!.steps).toEqual([{ index: 4, id: undefined }, { index: 2, id: undefined }, { index: 1, id: undefined }]);
    expect(parsed!.charOffset).toBe(12);
  });

  it("ignores text assertion parameters and escapes", () => {
    const parsed = parseCFI("epubcfi(/6/2!/4/2/1:3[pre,post;s=b])");
    expect(parsed!.steps.map((s) => s.index)).toEqual([4, 2, 1]);
    expect(parsed!.charOffset).toBe(3);
  });

  it("uses the start subpath of a range", () => {
    const parsed = parseCFI("epubcfi(/6/2!/4/2,/1:1,/1:8)");
    expect(parsed!.steps[parsed!.steps.length - 1].index).toBe(1);
    expect(parsed!.charOffset).toBe(1);
  });

  it("resolves steps and offsets against a minimal DOM", () => {
    type FakeNode = {
      nodeType: number;
      data?: string;
      childNodes: FakeNode[];
      getAttribute?: (name: string) => string | null;
    };
    const text = (s: string): FakeNode => ({ nodeType: 3, data: s, childNodes: [] });
    const el = (id: string, children: FakeNode[]): FakeNode => ({
      nodeType: 1,
      childNodes: children,
      getAttribute: (name: string) => (name === "id" ? id : null),
    });
    const body = el("body", [text("hello"), el("p", [text("world")])]);
    const head = el("head", []);
    const html = el("html", [head, body]);
    const doc = { documentElement: html, getElementById: (id: string) => (id === "body" ? body : null) } as unknown as Document;
    const point = resolveCFI(doc, "epubcfi(/6/2!/4/2/1:3)");
    expect(point).not.toBeNull();
    expect(point!.isText).toBe(true);
    expect((point!.node as unknown as FakeNode).data).toBe("world");
    expect(point!.offset).toBe(3);
  });
});
