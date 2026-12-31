import { mount, signal, Text, View } from "nsh";
import { Button } from "nsh/base";
import { Window } from "nsh/desktop";
import { Library, Reader } from "emberquire-native";
import { ReaderScreen, type ReaderMode } from "./reader";

/**
 * A reader-only entry for the prototype screenshots and `nsh test`: opens a
 * fixture EPUB from `core/tests/fixtures` in the chosen renderer. The real app
 * opens books from the bookshelf (`App.tsx`); both end in `ReaderScreen`.
 *
 * It starts on a small fixture shelf so a test can close the reader and open
 * the book again — reading progress must survive that round trip.
 */
const BOOK: string = "footnotes";
const MODE: ReaderMode = "native";
const START_OPEN: boolean = false;

const library = new Library();
library.addBookJson(
  JSON.stringify({ id: "fixture", hash: BOOK, format: "epub", path: "", size: 0, title: BOOK, author: "", addedAt: 1 }),
);

function openFixture(): Reader {
  let last = "";
  for (const dir of ["core/tests/fixtures", "../core/tests/fixtures", "app/core/tests/fixtures"]) {
    try {
      return Reader.open(`${dir}/${BOOK}.epub`);
    } catch (e) {
      last = String(e);
    }
  }
  throw new Error(`fixture ${BOOK}.epub not found: ${last}`);
}

function Harness() {
  const opened = signal(START_OPEN ? 1 : 0);
  return (
    <Window id="main">
      {() => {
        if (opened() === 0) {
          return (
            <View class="flex-1 items-center justify-center gap-3 bg-background p-6">
              <Text class="text-foreground">{`Fixture: ${BOOK} (${MODE})`}</Text>
              <Button accessibilityLabel="Open book" onPress={() => opened.set(opened() + 1)}>
                Open book
              </Button>
            </View>
          );
        }
        return (
          <ReaderScreen
            library={library}
            reader={openFixture()}
            bookId="fixture"
            mode={MODE}
            onClose={() => opened.set(0)}
          />
        );
      }}
    </Window>
  );
}

mount(() => <Harness />);
