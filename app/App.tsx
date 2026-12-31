import { mount, signal } from "nsh";
import { Window } from "nsh/desktop";
import { Library, Reader } from "emberquire-native";
import { Bookshelf } from "./ui/Bookshelf";
import type { Book } from "./ui/books";
import { ReaderScreen } from "./ui/reader";

// The library lives in Rust (`core/`, via `ext/emberquire-native`).
const library = new Library();
const current = signal<{ book: Book; reader: Reader } | null>(null);

mount(() => (
  <Window id="main">
    {() => {
      const c = current();
      if (!c) {
        return <Bookshelf library={library} onOpen={(book) => current.set({ book, reader: Reader.open(book.path) })} />;
      }
      return <ReaderScreen library={library} reader={c.reader} bookId={c.book.id} mode="web" onClose={() => current.set(null)} />;
    }}
  </Window>
));
