import "./style.css";

export type Locator = {
  kind: "epub" | "pdf";
  cfi?: string;
  page?: number;
  x?: number;
  y?: number;
  percent: number;
};

export interface ReaderBridge {
  relocate(bookId: string, locator: Locator): Promise<void>;
}
