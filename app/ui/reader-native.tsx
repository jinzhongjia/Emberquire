import { Image, List, type ListRef, Text, View } from "nsh";
import type { Block, Controls, Span } from "./reader-model";
import { blockIndexAt, fracOfBlock } from "./reader-model";

/**
 * Prototype A: semantic blocks drawn with nsh `Text` spans. The platform text
 * engine lays the text out; there is no paginator, a "page" is a viewport of
 * scrolling.
 *
 * Limits this prototype shows on the fixture books (see docs/reader-decision.md):
 * `Text` has no vertical writing mode, so vertical-rl books draw horizontally;
 * a ruby span is an inline stacked view whose baseline is the annotation's, so
 * the base glyphs sit low and the line grows; images are separate rows, not
 * inline in a paragraph.
 */
export function NativeChapter(props: {
  blocks: Block[];
  startFrac: number;
  controls: Controls;
  onProgress: (frac: number, pages: number) => void;
  onNote: (text: string) => void;
  onLink: (href: string) => void;
}) {
  const { blocks } = props;
  let list!: ListRef;
  const first = blockIndexAt(props.startFrac, blocks.length);

  props.controls.seek = (f) => {
    if (list) list.scrollToIndex({ index: blockIndexAt(f, blocks.length), animated: false, viewPosition: 0 });
  };
  props.controls.find = () => {};

  const span = (s: Span) => {
    if (s.rt) {
      return (
        <View style={{ flexDirection: "column", alignItems: "center" }}>
          <Text style={{ fontSize: 9, lineHeight: 11, color: "#666666" }}>{s.rt}</Text>
          <Text style={{ fontSize: 17, fontWeight: s.b ? "700" : "400" }}>{s.t}</Text>
        </View>
      );
    }
    if (s.note !== undefined) {
      return (
        <Text style={{ fontSize: 11, color: "#1a5fb4" }} onPress={() => props.onNote(s.note as string)}>
          {s.t}
        </Text>
      );
    }
    if (s.href) {
      return (
        <Text style={{ fontSize: 15, color: "#1a5fb4", textDecorationLine: "underline" }} onPress={() => props.onLink(s.href as string)}>
          {s.t}
        </Text>
      );
    }
    return <Text style={{ fontWeight: s.b ? "700" : "400", fontStyle: s.i ? "italic" : "normal" }}>{s.t}</Text>;
  };

  return (
    <List
      ref={list}
      each={blocks}
      estimatedItemSize={72}
      class="flex-1"
      initialScrollIndex={first}
      keyExtractor={(_, i) => String(i)}
      onViewableItemsChange={({ viewableItems }) => {
        const shown = viewableItems.filter((v) => v.isViewable).map((v) => v.index);
        if (shown.length === 0) return;
        props.onProgress(fracOfBlock(Math.min(...shown), blocks.length), 1);
      }}
    >
      {(block) => {
        const b = block();
        if (b.kind === "img") {
          return (
            <View class="px-5 py-2">
              <Image src={b.src ?? ""} style={{ width: b.w ?? 120, height: b.h ?? 120 }} />
            </View>
          );
        }
        const heading = b.kind.startsWith("h");
        return (
          <Text
            class="py-1 text-foreground"
            style={{
              fontSize: heading ? 24 : 17,
              lineHeight: heading ? 34 : 29,
              fontWeight: heading ? "700" : "400",
              fontStyle: b.kind === "quote" ? "italic" : "normal",
              paddingLeft: b.kind === "li" || b.kind === "quote" ? 34 : 20,
              paddingRight: 20,
            }}
          >
            {(b.spans ?? []).map(span)}
          </Text>
        );
      }}
    </List>
  );
}
