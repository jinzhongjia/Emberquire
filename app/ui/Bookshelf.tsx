import { List, signal, Text, View } from "nsh";
import { Button, Input } from "nsh/base";
import type { Library } from "emberquire-native";
import { type Book, filterBooks } from "./books";

/** The library screen: search box, the books newest first, add / remove. */
export function Bookshelf(props: { library: Library; onOpen?: (book: Book) => void }) {
  const { library } = props;
  const load = (): Book[] => JSON.parse(library.booksJson());
  const books = signal<Book[]>(load());
  const query = signal("");
  const refresh = () => books.set(load());

  // Placeholder until import is ported (see docs/nsh-migration.md, stage 3).
  let counter = 0;
  const addSample = () => {
    counter += 1;
    const n = books().length + counter;
    library.addBookJson(
      JSON.stringify({
        id: `sample-${Date.now()}-${n}`,
        hash: `sample-hash-${Date.now()}-${n}`,
        format: "epub",
        path: "",
        size: 0,
        title: `Sample book ${n}`,
        author: "Emberquire",
        addedAt: Date.now(),
      } satisfies Book),
    );
    refresh();
  };

  return (
    <View class="flex-1 gap-3 p-4">
      <View class="flex-row items-center gap-3">
        <Input
          class="flex-1"
          placeholder="Search title or author"
          accessibilityLabel="Search books"
          value={query()}
          onChange={({ value }) => query.set(value)}
        />
        <Button class="rounded-full bg-primary px-4 py-2" onPress={addSample}>
          Add sample
        </Button>
      </View>
      <List each={filterBooks(books(), query())} estimatedItemSize={56} class="flex-1" keyExtractor={(b) => b.id}>
        {(book) => (
          <View class="flex-row items-center gap-3 py-2">
            <View class="flex-1">
              <Text class="text-foreground">{book().title}</Text>
              <Text class="text-muted-foreground">{book().author}</Text>
            </View>
            {props.onOpen && book().format === "epub" && book().path ? (
              <Button accessibilityLabel={`Open ${book().title}`} onPress={() => props.onOpen?.(book())}>
                Open
              </Button>
            ) : null}
            <Button
              accessibilityLabel={`Remove ${book().title}`}
              onPress={() => {
                library.deleteBook(book().id);
                refresh();
              }}
            >
              Remove
            </Button>
          </View>
        )}
      </List>
    </View>
  );
}
