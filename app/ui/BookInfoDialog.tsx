import { Scroll, Text, View } from "nsh";
import { Button, Dialog } from "nsh/base";
import { buildAccessibilityGroups, formatBookSize } from "./bookinfo";
import type { BookInfo } from "./books";
import { t } from "./i18n";

/** The book-details dialog (Go `renderBookInfoDialog`): file facts, EPUB metadata and the
 * accessibility groups. `info` is `null` while loading, an error string if loading failed. */
export function BookInfoDialog(props: { open: boolean; info: BookInfo | null; error: string; onClose: () => void }) {
  return (
    <Dialog
      open={props.open}
      accessibilityLabel={t("bookInfoTitle")}
      onOpenChange={({ open }) => {
        if (!open) props.onClose();
      }}
      backdropClass="bg-black/40"
      class="w-full max-w-[540px] max-h-[640px] gap-3 rounded-xl border border-border bg-card p-5"
    >
      <View class="flex-row items-center gap-2">
        <Text class="flex-1 text-base font-bold text-foreground">{t("bookInfoTitle")}</Text>
        <Button accessibilityLabel={t("commonClose")} class="rounded-md px-3 py-1" onPress={props.onClose}>
          {t("commonClose")}
        </Button>
      </View>
      {() => {
        if (props.error) return <Text class="text-destructive">{t("bookInfoLoadFailed", { err: props.error })}</Text>;
        const info = props.info;
        if (!info) return <Text class="text-muted-foreground">{t("bookInfoLoading")}</Text>;
        return <InfoBody info={info} />;
      }}
    </Dialog>
  );
}

function Row(props: { label: string; value: string }) {
  if (!props.value.trim()) return <View />;
  return (
    <View class="flex-row items-start gap-3">
      <Text class="w-20 text-xs text-muted-foreground">{props.label}</Text>
      <Text class="flex-1 text-sm text-foreground">{props.value}</Text>
    </View>
  );
}

function InfoBody(props: { info: BookInfo }) {
  const { info } = props;
  const { book } = info;
  let meta = book.format.toUpperCase();
  const size = formatBookSize(book.size);
  if (size) meta += ` · ${size}`;
  if (info.chapters) meta += ` · ${t("bookInfoChapters", { count: info.chapters })}`;
  const series = [info.series?.trim(), info.seriesIndex?.trim() ? `#${info.seriesIndex.trim()}` : ""].filter(Boolean).join(" ");
  const groups = buildAccessibilityGroups(info.accessibility ?? {});
  return (
    <Scroll class="max-h-[520px]">
      <View class="gap-3">
        <View class="gap-1">
          <Text class="text-base font-semibold text-foreground">{book.title || t("commonUntitled")}</Text>
          {book.author ? <Text class="text-sm text-muted-foreground">{book.author}</Text> : <View />}
          <Text class="text-xs text-muted-foreground">{meta}</Text>
        </View>
        <View class="h-px bg-border" />
        <View class="gap-1">
          <Row label={t("bookInfoAuthor")} value={book.author} />
          <Row label={t("bookInfoLanguage")} value={info.language ?? ""} />
          <Row label={t("bookInfoPublisher")} value={info.publisher ?? ""} />
          <Row label={t("bookInfoSeries")} value={series} />
          <Row label={t("bookInfoIdentifier")} value={info.identifier ?? ""} />
          <Row label={t("bookInfoSubjects")} value={(info.subjects ?? []).join("、")} />
          <Row label={t("bookInfoDescription")} value={info.description ?? ""} />
        </View>
        <View class="h-px bg-border" />
        <Text class="text-sm font-semibold text-foreground">{t("accessibilityTitle")}</Text>
        {groups.length === 0 ? (
          <Text class="text-sm text-muted-foreground">{t("accessibilityNone")}</Text>
        ) : (
          groups.map((g) => (
            <View class="gap-1 rounded-lg bg-muted p-3">
              <Text class="text-xs font-semibold text-foreground">{g.title}</Text>
              {g.rows.map((r) => (
                <View class="flex-row items-start gap-2">
                  <Text class="w-24 text-xs text-muted-foreground">{r.label}</Text>
                  <Text class="flex-1 text-xs text-foreground">{r.value}</Text>
                </View>
              ))}
            </View>
          ))
        )}
      </View>
    </Scroll>
  );
}
