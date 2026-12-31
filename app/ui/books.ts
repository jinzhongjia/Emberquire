/** The shape of `emberquire_core::Book` as JSON (Go `core.Book`; `addedAt` is RFC 3339). */
export interface Book {
  id: string;
  hash: string;
  format: string;
  path: string;
  size: number;
  title: string;
  author: string;
  cover?: string;
  addedAt: string;
}

export interface Shelf {
  id: string;
  name: string;
  position?: number;
  createdAt: string;
}

/** `emberquire_core::SearchHit`. */
export interface SearchHit {
  book: Book;
  chunkId: string;
  snippet: string;
  cfi?: string;
}

/** `emberquire_core::ShelfData`: everything the bookshelf screen reads, in one call. */
export interface ShelfData {
  books: Book[];
  shelves: Shelf[];
  /** book id → first shelf id. */
  shelfByBook: Record<string, string>;
  /** book id → percent read (0–1). */
  progress: Record<string, number>;
  /** book id → last read (unix ms). */
  progressAt: Record<string, number>;
  /** book id → [bookmarks, annotations]. */
  markCounts: Record<string, [number, number]>;
  tags: Record<string, string[]>;
  tagNames: string[];
  sort: string;
  format: string;
}

export const emptyShelfData: ShelfData = {
  books: [],
  shelves: [],
  shelfByBook: {},
  progress: {},
  progressAt: {},
  markCounts: {},
  tags: {},
  tagNames: [],
  sort: "",
  format: "",
};

export interface AccessibilityInfo {
  accessModes?: string[];
  accessModeSufficient?: string[];
  accessibilityFeatures?: string[];
  accessibilityHazards?: string[];
  accessibilitySummary?: string;
  conformsTo?: string[];
  certifiedBy?: string[];
  certifierCredential?: string[];
  certifierReport?: string[];
  accessibilityAPI?: string[];
  accessibilityControl?: string[];
}

/** `emberquire_core::BookInfo`. */
export interface BookInfo {
  book: Book;
  language?: string;
  identifier?: string;
  publisher?: string;
  description?: string;
  series?: string;
  seriesIndex?: string;
  subjects?: string[];
  date?: string;
  chapters?: number;
  accessibility: AccessibilityInfo;
}
