import { List, signal, Text, View } from "nsh";
import { Button, Input, Sheet } from "nsh/base";
import type { Library, Reader } from "emberquire-native";
import { NativeChapter } from "./reader-native";
import { WebChapter } from "./reader-web";
import {
  type Block,
  type BookInfo,
  type Controls,
  type Locator,
  type SearchHit,
  type TocEntry,
  clamp01,
  clampSpine,
  parseLocator,
  percentLabel,
  tocTarget,
  turnPage,
} from "./reader-model";

export type ReaderMode = "native" | "web";

/**
 * The reading page. One shell over two renderers (`mode`: the `WebView` chosen
 * in docs/reader-decision.md, or the native `Text` prototype kept for the
 * comparison): page turns and scrolling, table of contents, in-book search
 * with highlighting, a footnote sheet, and progress saved to `reading_state`
 * (through `Library.saveProgressJson`) and restored when the book is opened.
 *
 * The shell owns the reading position (`spine` + `frac`, a layout-free
 * fraction of the chapter); a renderer only seeks to it and reports where the
 * reader scrolled. Page turns move `frac` by one viewport (`1 / pages`), so
 * they work the same on both renderers and in headless tests, where a WebView
 * has no page.
 */
export function ReaderScreen(props: {
  library: Library;
  reader: Reader;
  bookId: string;
  mode: ReaderMode;
  onClose: () => void;
}) {
  const { library, reader, bookId } = props;
  const info: BookInfo = JSON.parse(reader.infoJson());
  const toc: TocEntry[] = JSON.parse(reader.tocJson());

  const saved = parseLocator(library.progressJson(bookId));
  const startSpine = clampSpine(saved?.spineIndex ?? 0, info.spineLength);
  const startAt = clamp01(saved?.y ?? 0);

  const spine = signal(startSpine);
  const frac = signal(startAt);
  const startFrac = signal(startAt);
  const pages = signal(1);
  const percent = signal(saved?.percent ?? 0);
  const highlight = signal("");
  const note = signal<string | null>(null);
  const tocOpen = signal(false);
  const searchOpen = signal(false);
  const query = signal("");
  const hits = signal<SearchHit[]>([]);
  const controls: Controls = { seek: () => {}, find: () => {} };

  const save = (s: number, f: number) => {
    try {
      const loc = JSON.parse(reader.locatorJson(s, f)) as Locator;
      percent.set(loc.percent);
      library.saveProgressJson(bookId, JSON.stringify(loc));
    } catch (e) {
      console.log("reader: could not save progress", String(e));
    }
  };

  const open = (s: number, f: number, find: string) => {
    const next = clampSpine(s, info.spineLength);
    const at = clamp01(f);
    spine.set(next);
    startFrac.set(at);
    frac.set(at);
    pages.set(1);
    highlight.set(find);
    save(next, at);
    // A chapter change re-renders the renderer with the new chapter's blocks:
    // seek it once that update is in (the WebView also seeks on its `ready`).
    setTimeout(() => controls.seek(at), 0);
  };

  const onProgress = (f: number, n: number) => {
    const count = Math.max(1, Math.floor(n) || 1);
    if (pages() !== count) pages.set(count);
    const at = clamp01(f);
    if (Math.abs(at - frac()) < 0.0005) return;
    frac.set(at);
    save(spine(), at);
  };

  const turn = (dir: 1 | -1) => {
    const from = { spine: spine(), frac: frac() };
    const next = turnPage(from, dir, pages(), info.spineLength);
    if (next.spine !== from.spine) {
      open(next.spine, next.frac, "");
      return;
    }
    frac.set(next.frac);
    highlight.set("");
    controls.seek(next.frac);
    save(next.spine, next.frac);
  };

  const jump = (e: TocEntry) => {
    let target = tocTarget(e);
    if (e.fragment && e.spine >= 0) {
      try {
        const blocks = JSON.parse(reader.blocksJson(e.spine)) as Block[];
        target = tocTarget(e, blocks);
      } catch {
        // a fragment we cannot resolve opens the chapter at its start
      }
    }
    if (target) open(target.spine, target.frac, "");
    tocOpen.set(false);
  };

  const link = (href: string) => {
    const [file, fragment] = href.split("#");
    const e = toc.find((t) => file !== "" && t.href.split("#")[0].endsWith(file));
    if (e) jump({ ...e, fragment: fragment || e.fragment });
  };

  const runSearch = () => {
    const q = query().trim();
    if (!q) {
      hits.set([]);
      return;
    }
    try {
      hits.set(JSON.parse(reader.searchJson(q, 50)) as SearchHit[]);
    } catch (e) {
      console.log("reader: search failed", String(e));
      hits.set([]);
    }
  };

  const goHit = (h: SearchHit) => {
    const q = query().trim();
    searchOpen.set(false);
    open(h.spine, h.frac, q);
  };

  return (
    <View class="flex-1 bg-background">
      <View class="flex-row items-center gap-2 border-b border-border px-3 py-2">
        <Button accessibilityLabel="Close reader" onPress={props.onClose}>
          Back
        </Button>
        <Text class="flex-1 text-foreground" style={{ numberOfLines: 1 }}>
          {info.title}
        </Text>
        <View role="button" accessibilityLabel="Open contents" onPress={() => tocOpen.set(true)} class="px-2 py-1">
          <Text class="text-primary">Contents</Text>
        </View>
        <View role="button" accessibilityLabel="Open search" onPress={() => searchOpen.set(true)} class="px-2 py-1">
          <Text class="text-primary">Search</Text>
        </View>
      </View>

      <View class="flex-1">
        {() => {
          const s = spine();
          const common = {
            startFrac: startFrac(),
            controls,
            onProgress,
            onNote: (t: string) => note.set(t),
            onLink: link,
          };
          return props.mode === "web" ? (
            <WebChapter html={reader.chapterHtml(s)} highlight={highlight()} {...common} />
          ) : (
            <NativeChapter blocks={JSON.parse(reader.blocksJson(s)) as Block[]} {...common} />
          );
        }}
      </View>

      <View class="flex-row items-center gap-2 border-t border-border px-3 py-2">
        <Button accessibilityLabel="Previous page" onPress={() => turn(-1)}>
          Prev
        </Button>
        <Text class="flex-1 text-center text-muted-foreground">
          {`${spine() + 1}/${info.spineLength} · ${percentLabel(percent())}`}
        </Text>
        <Button accessibilityLabel="Next page" onPress={() => turn(1)}>
          Next
        </Button>
      </View>

      <Sheet
        open={note() !== null}
        onOpenChange={(e) => !e.open && note.set(null)}
        popupClass="gap-2 rounded-t-2xl bg-card p-5"
        backdropClass="bg-black/30"
      >
        <Text class="text-muted-foreground">Footnote</Text>
        <Text class="text-foreground" style={{ fontSize: 16, lineHeight: 24 }}>
          {note() ?? ""}
        </Text>
        <Button accessibilityLabel="Close footnote" onPress={() => note.set(null)}>
          Close
        </Button>
      </Sheet>

      <Sheet
        open={tocOpen()}
        onOpenChange={(e) => tocOpen.set(e.open)}
        popupClass="max-h-[80%] gap-2 rounded-t-2xl bg-card p-4"
        backdropClass="bg-black/30"
      >
        <Text class="font-semibold text-foreground">Contents</Text>
        <List each={toc} estimatedItemSize={40} style={{ height: 320 }} keyExtractor={(_, i) => String(i)}>
          {(e) => (
            <View
              class="py-2"
              style={{ paddingLeft: e().depth * 16 }}
              onPress={() => jump(e())}
              accessibilityLabel={`Go to ${e().title}`}
            >
              <Text class="text-foreground">{e().title}</Text>
            </View>
          )}
        </List>
      </Sheet>

      <Sheet
        open={searchOpen()}
        onOpenChange={(e) => searchOpen.set(e.open)}
        popupClass="max-h-[80%] gap-2 rounded-t-2xl bg-card p-4"
        backdropClass="bg-black/30"
      >
        <View class="flex-row items-center gap-2">
          <Input
            class="flex-1"
            placeholder="Search in book"
            accessibilityLabel="Search in book"
            value={query()}
            onChange={({ value }) => query.set(value)}
            onSubmit={runSearch}
          />
          <Button accessibilityLabel="Run search" onPress={runSearch}>
            Go
          </Button>
        </View>
        <List each={hits()} estimatedItemSize={48} style={{ height: 300 }} keyExtractor={(_, i) => String(i)}>
          {(h) => (
            <View
              class="py-2"
              accessibilityLabel={`Hit ${h().spine + 1}: ${h().snippet}`}
              onPress={() => goHit(h())}
            >
              <Text class="text-foreground">{h().snippet}</Text>
              <Text class="text-muted-foreground">{`Chapter ${h().spine + 1}`}</Text>
            </View>
          )}
        </List>
      </Sheet>
    </View>
  );
}
