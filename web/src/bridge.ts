import "./style.css";

export type Locator = {
  kind: "epub" | "pdf" | string;
  cfi?: string;
  href?: string;
  spineIndex?: number;
  page?: number;
  x?: number;
  y?: number;
  percent: number;
};

export interface ReaderBridge {
  relocate(bookId: string, locator: Locator): Promise<void>;
}
