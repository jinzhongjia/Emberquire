import { Scroll, signal, Text, View } from "nsh";
import { AlertDialog, Button, Input } from "nsh/base";
import type { Library } from "emberquire-native";
import { BookInfoDialog } from "./BookInfoDialog";
import { type Book, type BookInfo, type SearchHit, type ShelfData } from "./books";
import { t } from "./i18n";
import { continueReading, filterTitle, formats, SORT_KEYS, type ShelfFilter, shelfCounts, type SortKey, tagCounts, visibleBooks } from "./shelf";

const sortLabel = (key: SortKey) =>
  ({ "": t("shelfSortAdded"), recent: t("shelfSortRecent"), title: t("shelfSortTitle"), author: t("shelfSortAuthor"), progress: t("shelfSortProgress") })[key];

/** The library screen (Go `ui/app.go` shelf): sidebar of filters, collections and tags; search,
 * sort and format controls; the books with their progress; full-text results; book info. */
export function Bookshelf(props: { library: Library }) {
  const { library } = props;
  const load = (): ShelfData => JSON.parse(library.shelfDataJson());

  const data = signal<ShelfData>(load());
  const filter = signal<ShelfFilter>("");
  const query = signal("");
  const hits = signal<SearchHit[] | null>(null);
  const error = signal("");
  const draft = signal(""); // new collection name
  const creating = signal(false);
  const renaming = signal(""); // shelf id being renamed
  const renameDraft = signal("");
  const tagBookId = signal(""); // book receiving tags
  const tagDraft = signal("");
  const infoId = signal("");
  const info = signal<BookInfo | null>(null);
  const infoError = signal("");
  const sortKey = (): SortKey => (SORT_KEYS.includes(data().sort as SortKey) ? (data().sort as SortKey) : "");

  const refresh = () => data.set(load());
  /** Runs a store write, reloads the shelf, shows a failure instead of throwing. */
  const act = (fn: () => void) => {
    try {
      fn();
      error.set("");
    } catch (e) {
      error.set(String(e));
    }
    refresh();
  };

  const openInfo = (id: string) => {
    infoId.set(id);
    info.set(null);
    infoError.set("");
    try {
      info.set(JSON.parse(library.bookInfoJson(id)));
    } catch (e) {
      infoError.set(String(e));
    }
  };

  // Placeholder until import is ported (docs/nsh-migration.md, stage 3).
  let counter = 0;
  const addSample = () =>
    act(() => {
      counter += 1;
      const n = counter;
      library.addBookJson(
        JSON.stringify({
          id: `sample-${Date.now()}-${n}`,
          hash: `sample-hash-${Date.now()}-${n}`,
          format: "epub",
          path: "",
          size: 0,
          title: `Sample book ${n}`,
          author: "Emberquire",
          addedAt: new Date().toISOString(),
        } satisfies Book),
      );
    });

  const labels = () => ({ all: t("shelfTitleAll"), unfiled: t("shelfFilterUnfiled"), reading: t("shelfFilterReading"), unread: t("shelfFilterUnread"), done: t("shelfFilterDone") });
  const books = () => visibleBooks(data(), { filter: filter(), query: query(), format: data().format, sort: sortKey() });

  const searchFullText = () => {
    try {
      hits.set(JSON.parse(library.searchJson(query())));
    } catch (e) {
      error.set(String(e));
    }
  };

  const nextShelf = (bookId: string): string => {
    const order = ["", ...data().shelves.map((s) => s.id)];
    const at = order.indexOf(data().shelfByBook[bookId] ?? "");
    return order[(at + 1) % order.length];
  };

  const destructiveConfirm = async (title: string, description: string): Promise<boolean> => {
    const { action } = await AlertDialog.show({
      title,
      description,
      actions: [
        { label: t("commonCancel"), role: "cancel", id: "cancel" },
        { label: t("commonDelete"), role: "destructive", id: "delete" },
      ],
      closeOnEscape: true,
      closeOnBackdropPress: true,
    });
    return action === "delete";
  };

  const confirmDeleteShelf = async (id: string, name: string) => {
    if (!(await destructiveConfirm(t("shelfDeleteCollectionConfirm", { name }), t("shelfDeleteCollectionDetail")))) return;
    act(() => {
      library.deleteShelf(id);
      if (filter() === id) filter.set("");
    });
  };

  const confirmDeleteBook = async (book: Book) => {
    if (!(await destructiveConfirm(t("bookDeleteConfirmTitle", { title: book.title }), t("bookDeleteConfirmDetail")))) return;
    act(() => library.deleteBook(book.id));
  };

  const SideItem = (p: { id: ShelfFilter; label: string; count?: number }) => (
    <Button
      accessibilityLabel={p.label}
      class={`flex-row items-center gap-2 rounded-md px-3 py-2 ${filter() === p.id ? "bg-accent" : ""}`}
      onPress={() => {
        filter.set(p.id);
        hits.set(null);
      }}
    >
      <Text class="flex-1 text-sm text-foreground">{p.label}</Text>
      {p.count === undefined ? <View /> : <Text class="text-xs text-muted-foreground">{String(p.count)}</Text>}
    </Button>
  );

  return (
    <View class="flex-1 flex-row bg-background">
      <View class="w-56 gap-1 border-r border-border bg-card p-3">
        <Text class="px-3 pb-1 text-xs font-semibold text-muted-foreground">{t("shelfSectionLibrary")}</Text>
        {() => {
          const c = shelfCounts(data());
          return (
            <View class="gap-1">
              <SideItem id="" label={t("shelfFilterAll")} count={data().books.length} />
              <SideItem id="reading" label={t("shelfFilterReading")} count={c.reading} />
              <SideItem id="unread" label={t("shelfFilterUnread")} count={c.unread} />
              <SideItem id="done" label={t("shelfFilterDone")} count={c.done} />
              <Text class="px-3 pb-1 pt-3 text-xs font-semibold text-muted-foreground">{t("shelfSectionCollections")}</Text>
              {data().shelves.map((s, i) =>
                renaming() === s.id ? (
                  <View class="flex-row items-center gap-1 px-1">
                    <Input
                      class="flex-1"
                      accessibilityLabel={t("shelfCollectionLabel")}
                      value={renameDraft()}
                      onChange={({ value }) => renameDraft.set(value)}
                    />
                    <Button
                      accessibilityLabel={t("shelfSaveCollectionName")}
                      onPress={() => {
                        const name = renameDraft().trim();
                        if (!name) return;
                        act(() => library.renameShelf(s.id, name));
                        renaming.set("");
                      }}
                    >
                      {t("commonSave")}
                    </Button>
                    <Button accessibilityLabel={t("shelfCancelRename")} onPress={() => renaming.set("")}>×</Button>
                  </View>
                ) : (
                  <View class="flex-row items-center">
                    <View class="flex-1">
                      <SideItem id={s.id} label={s.name || t("commonUntitled")} count={c.byShelf[s.id] ?? 0} />
                    </View>
                    <Button accessibilityLabel={`${t("shelfMoveUp")} ${s.name}`} onPress={() => act(() => library.reorderShelf(s.id, -1))}>
                      {i === 0 ? "" : "↑"}
                    </Button>
                    <Button accessibilityLabel={`${t("shelfMoveDown")} ${s.name}`} onPress={() => act(() => library.reorderShelf(s.id, 1))}>
                      {i === data().shelves.length - 1 ? "" : "↓"}
                    </Button>
                    <Button
                      accessibilityLabel={`${t("shelfRenameCollection")} ${s.name}`}
                      onPress={() => {
                        renaming.set(s.id);
                        renameDraft.set(s.name);
                      }}
                    >
                      ✎
                    </Button>
                    <Button accessibilityLabel={`${t("shelfDeleteCollection")} ${s.name}`} onPress={() => void confirmDeleteShelf(s.id, s.name || t("commonUntitled"))}>
                      ×
                    </Button>
                  </View>
                ),
              )}
              {data().shelves.length > 0 ? <SideItem id="-" label={t("shelfFilterUnfiled")} count={c.unfiled} /> : <View />}
              {creating() ? (
                <View class="gap-1 px-1">
                  <Input
                    placeholder={t("shelfCollectionPlaceholder")}
                    accessibilityLabel={t("shelfCollectionLabel")}
                    value={draft()}
                    onChange={({ value }) => draft.set(value)}
                  />
                  <Button
                    class="rounded-md bg-primary px-3 py-1"
                    accessibilityLabel={t("commonCreate")}
                    onPress={() => {
                      const name = draft().trim();
                      if (!name) return;
                      act(() => library.createShelf(name));
                      draft.set("");
                      creating.set(false);
                    }}
                  >
                    {t("commonCreate")}
                  </Button>
                </View>
              ) : (
                <Button accessibilityLabel={t("shelfNewCollection")} class="px-3 py-2" onPress={() => creating.set(true)}>
                  {`+ ${t("shelfNewCollection")}`}
                </Button>
              )}
              {data().tagNames.length > 0 ? <Text class="px-3 pb-1 pt-3 text-xs font-semibold text-muted-foreground">{t("shelfSectionTags")}</Text> : <View />}
              {tagCounts(data()).map((tag) => (
                <SideItem id={`@${tag.name}`} label={`# ${tag.name}`} count={tag.count} />
              ))}
            </View>
          );
        }}
      </View>

      <View class="flex-1 gap-3 p-4">
        <View class="flex-row flex-wrap items-center gap-3">
          <Text class="text-lg font-bold text-foreground">{() => filterTitle(data(), filter(), labels())}</Text>
          <Text class="flex-1 text-sm text-muted-foreground">{() => t("shelfBookCount", { count: books().length })}</Text>
          <Button accessibilityLabel={t("shelfSort")} class="rounded-md border border-border px-3 py-1" onPress={() => act(() => library.setSyncedSetting("shelf.sort", SORT_KEYS[(SORT_KEYS.indexOf(sortKey()) + 1) % SORT_KEYS.length]))}>
            {() => `${t("shelfSort")}: ${sortLabel(sortKey())}`}
          </Button>
          <Button
            accessibilityLabel={t("shelfFormat")}
            class="rounded-md border border-border px-3 py-1"
            onPress={() => {
              const all = ["", ...formats(data())];
              act(() => library.setSyncedSetting("shelf.format", all[(all.indexOf(data().format) + 1) % all.length]));
            }}
          >
            {() => `${t("shelfFormat")}: ${data().format ? data().format.toUpperCase() : t("commonAll")}`}
          </Button>
          <Button class="rounded-full bg-primary px-4 py-2" onPress={addSample}>
            Add sample
          </Button>
        </View>
        <View class="flex-row items-center gap-3">
          <Input
            class="flex-1"
            placeholder={t("shelfSearchPlaceholder")}
            accessibilityLabel={t("shelfSearchLabel")}
            value={query()}
            onChange={({ value }) => {
              query.set(value);
              hits.set(null);
            }}
          />
          <Button accessibilityLabel={t("shelfFullTextSearch")} class="rounded-md border border-border px-3 py-1" onPress={searchFullText}>
            {t("shelfFullTextSearch")}
          </Button>
        </View>
        {() => {
          const id = tagBookId();
          const book = data().books.find((b) => b.id === id);
          if (!book) return <View />;
          const tags = data().tags[id] ?? [];
          return (
            <View class="flex-row flex-wrap items-center gap-2 rounded-lg bg-muted p-2">
              <Text class="text-xs text-muted-foreground">{t("bookAddTagHeader", { title: book.title })}</Text>
              {tags.map((name) => (
                <Button
                  class="rounded-full border border-border px-2 py-1 text-xs"
                  accessibilityLabel={`${t("commonDelete")} #${name}`}
                  onPress={() => act(() => library.untagBook(id, name))}
                >
                  {`#${name} ×`}
                </Button>
              ))}
              <Input
                class="w-32"
                placeholder={t("bookTagPlaceholder")}
                accessibilityLabel={t("bookTagPlaceholder")}
                value={tagDraft()}
                onChange={({ value }) => tagDraft.set(value)}
              />
              <Button
                accessibilityLabel={t("commonAdd")}
                onPress={() => {
                  const name = tagDraft().trim();
                  if (!name) return;
                  act(() => library.tagBook(id, name));
                  tagDraft.set("");
                }}
              >
                {t("commonAdd")}
              </Button>
              <Button
                accessibilityLabel={t("commonCancel")}
                onPress={() => {
                  tagBookId.set("");
                  tagDraft.set("");
                }}
              >
                {t("commonCancel")}
              </Button>
            </View>
          );
        }}
        {() => (error() ? <Text class="text-destructive">{error()}</Text> : <View />)}
        <Scroll class="flex-1">
          {() => {
            const found = hits();
            if (found) return <SearchResults hits={found} onClear={() => hits.set(null)} onInfo={openInfo} />;
            const shown = books();
            if (data().books.length === 0) return <Text class="p-6 text-muted-foreground">{t("shelfEmptyTitle")}</Text>;
            if (shown.length === 0) {
              return (
                <View class="items-start gap-2 p-6">
                  <Text class="text-muted-foreground">{t("shelfFilteredEmpty")}</Text>
                  <Button
                    class="rounded-md border border-border px-3 py-1"
                    onPress={() => {
                      filter.set("");
                      query.set("");
                      act(() => library.setSyncedSetting("shelf.format", ""));
                    }}
                  >
                    {t("commonResetFilters")}
                  </Button>
                </View>
              );
            }
            const last = filter() === "" && !query().trim() && !data().format ? continueReading(data()) : undefined;
            return (
              <View class="gap-4">
                {last ? (
                  <View class="flex-row items-center gap-3 rounded-lg bg-muted p-3">
                    <Text class="text-sm text-muted-foreground">{t("shelfContinueReading")}</Text>
                    <Text class="flex-1 text-sm font-semibold text-foreground">{last.title}</Text>
                    <Text class="text-sm text-muted-foreground">{`${Math.round((data().progress[last.id] ?? 0) * 100)}%`}</Text>
                  </View>
                ) : (
                  <View />
                )}
                <View class="flex-row flex-wrap gap-4">
                  {shown.map((book) => (
                    <BookCard
                      book={book}
                      data={data()}
                      onInfo={() => openInfo(book.id)}
                      onMove={() => act(() => library.moveBookToShelf(book.id, nextShelf(book.id)))}
                      onTag={() => {
                        tagBookId.set(book.id);
                        tagDraft.set("");
                      }}
                      onRemove={() => void confirmDeleteBook(book)}
                    />
                  ))}
                </View>
              </View>
            );
          }}
        </Scroll>
      </View>

      {() => <BookInfoDialog open={infoId() !== ""} info={info()} error={infoError()} onClose={() => infoId.set("")} />}
    </View>
  );
}

function BookCard(props: { book: Book; data: ShelfData; onInfo: () => void; onMove: () => void; onTag: () => void; onRemove: () => void }) {
  const { book, data } = props;
  const percent = data.progress[book.id] ?? 0;
  const shelf = data.shelves.find((s) => s.id === data.shelfByBook[book.id]);
  const marks = data.markCounts[book.id] ?? [0, 0];
  const tags = data.tags[book.id] ?? [];
  return (
    <View class="w-44 gap-1">
      <View class="h-56 w-44 items-center justify-center rounded-lg bg-muted">
        <Text class="text-4xl font-bold text-muted-foreground">{Array.from(book.title)[0]?.toUpperCase() ?? "?"}</Text>
        <Text class="absolute right-2 top-2 rounded bg-card px-1 text-xs text-muted-foreground">{book.format.toUpperCase()}</Text>
      </View>
      <View class="h-1 w-44 overflow-hidden rounded-full bg-border">
        <View class="h-1 bg-primary" style={{ width: `${Math.round(percent * 100)}%` }} />
      </View>
      <Text class="text-sm font-semibold text-foreground">{book.title}</Text>
      <Text class="text-xs text-muted-foreground">{book.author || " "}</Text>
      <Text class="text-xs text-muted-foreground">
        {[percent > 0 ? `${Math.round(percent * 100)}%` : "", shelf ? shelf.name : "", marks[0] + marks[1] > 0 ? `🔖${marks[0]} ✎${marks[1]}` : "", ...tags.map((x) => `#${x}`)].filter(Boolean).join(" · ") || " "}
      </Text>
      <View class="flex-row gap-2">
        <Button accessibilityLabel={`${t("bookInfoEllipsis")} ${book.title}`} onPress={props.onInfo}>
          {t("bookInfoTitle")}
        </Button>
        <Button accessibilityLabel={`${t("shelfSectionCollections")} ${book.title}`} onPress={props.onMove}>
          {t("shelfSectionCollections")}
        </Button>
        <Button accessibilityLabel={`${t("bookTagsEllipsis")} ${book.title}`} onPress={props.onTag}>
          {t("shelfSectionTags")}
        </Button>
        <Button accessibilityLabel={`${t("commonDelete")} ${book.title}`} onPress={props.onRemove}>
          {t("commonDelete")}
        </Button>
      </View>
    </View>
  );
}

function SearchResults(props: { hits: SearchHit[]; onClear: () => void; onInfo: (id: string) => void }) {
  return (
    <View class="gap-2">
      <View class="flex-row items-center gap-2">
        <Text class="flex-1 font-semibold text-foreground">{t("shelfSearchResults", { count: props.hits.length })}</Text>
        <Button onPress={props.onClear}>{t("commonClearResults")}</Button>
      </View>
      {props.hits.map((hit) => (
        <Button class="items-start gap-1 rounded-lg bg-muted p-3" accessibilityLabel={t("shelfOpenBook", { title: hit.book.title })} onPress={() => props.onInfo(hit.book.id)}>
          <Text class="font-semibold text-foreground">{hit.book.title}</Text>
          <Text class="text-sm text-muted-foreground">{hit.snippet}</Text>
        </Button>
      ))}
    </View>
  );
}
