import { WebView, type WebViewRef } from "nsh";
import type { Controls } from "./reader-model";

interface PageMessage {
  t: string;
  frac?: number;
  pages?: number;
  text?: string;
  href?: string;
}

/**
 * Prototype B (kept for the reader): the chapter as self-contained HTML in a
 * `WebView`. The page's CSS does the typesetting (vertical-rl, ruby, images,
 * superscript footnote refs); the script in core `render.rs` (`READER_JS`)
 * reports `{t:"ready"|"progress", frac, pages}`, `{t:"note", text}` and
 * `{t:"link", href}`, and takes `__eq.seek(frac)` / `__eq.find(text)`.
 */
export function WebChapter(props: {
  html: string;
  startFrac: number;
  highlight: string;
  controls: Controls;
  onProgress: (frac: number, pages: number) => void;
  onNote: (text: string) => void;
  onLink: (href: string) => void;
}) {
  let web!: WebViewRef;
  const call = (js: string) => {
    try {
      if (web) web.injectJavaScript(js);
    } catch {
      // the page is between loads; `ready` seeks again
    }
  };
  props.controls.seek = (f) => call(`window.__eq&&window.__eq.seek(${Number(f.toFixed(4))});true;`);
  props.controls.find = (t) => call(`window.__eq&&window.__eq.find(${JSON.stringify(t)});true;`);

  return (
    <WebView
      ref={web}
      html={props.html}
      style={{ flex: 1 }}
      onMessage={(e) => {
        let m: PageMessage;
        try {
          m = JSON.parse(e.data) as PageMessage;
        } catch {
          return;
        }
        if (m.t === "ready") {
          // the page is laid out: put it where this chapter was opened, then
          // highlight the search term if we came from a hit. `seek` reports
          // the progress back, which is what moves the shell's state.
          props.controls.seek(props.startFrac);
          if (props.highlight) props.controls.find(props.highlight);
        } else if (m.t === "progress") {
          props.onProgress(m.frac ?? 0, m.pages ?? 1);
        } else if (m.t === "note") {
          props.onNote(m.text ?? "");
        } else if (m.t === "link") {
          props.onLink(m.href ?? "");
        }
      }}
    />
  );
}
