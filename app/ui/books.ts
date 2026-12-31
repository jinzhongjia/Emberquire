/** The shape of `emberquire_core::Book` as JSON. */
export interface Book {
  id: string;
  hash: string;
  format: string;
  path: string;
  size: number;
  title: string;
  author: string;
  cover?: string;
  addedAt: number;
}

/** Case-insensitive match on title or author. */
export function filterBooks(books: Book[], query: string): Book[] {
  const q = query.trim().toLowerCase();
  if (!q) return books;
  return books.filter((b) => b.title.toLowerCase().includes(q) || b.author.toLowerCase().includes(q));
}
