export type Locator = {
  kind?: string;
  cfi?: string;
  href?: string;
  spineIndex?: number;
  page?: number;
  x?: number;
  y?: number;
  percent?: number;
};

const PAGE_FORMATS = new Set(["pdf", "cbz", "cbr"]);

export function isPageFormat(format: string): boolean {
  return PAGE_FORMATS.has(format);
}

// mergeProgressLocator builds a progress locator for the current chapter/page.
// When the current chapter matches the previous locator's spineIndex, its
// more precise CFI is preserved; changing chapter intentionally drops it.
export function mergeProgressLocator(
  format: string,
  index: number,
  total: number,
  previous?: Locator | null,
): Record<string, unknown> {
  const pagey = isPageFormat(format);
  const percent = total > 0 ? Math.min(1, (index + 1) / total) : 0;
  const locator: Record<string, unknown> = { kind: format, percent };
  if (pagey) {
    locator.page = index;
  } else {
    locator.spineIndex = index;
  }
  if (
    !pagey &&
    previous &&
    typeof previous.cfi === "string" &&
    previous.cfi.length > 0 &&
    previous.spineIndex === index
  ) {
    locator.cfi = previous.cfi;
    if (typeof previous.percent === "number" && previous.percent >= 0 && previous.percent <= 1) {
      locator.percent = previous.percent;
    }
  }
  return locator;
}

// locatorForMark builds a bookmark/note locator using the same CFI
// preservation rule as progress.
export function locatorForMark(
  format: string,
  index: number,
  total: number,
  previous?: Locator | null,
): Record<string, unknown> {
  return mergeProgressLocator(format, index, total, previous);
}

export function locatorFromBook(book: { format: string; locator?: Locator | null }): Locator | null {
  if (!book.locator || typeof book.locator !== "object") return null;
  return book.locator;
}
