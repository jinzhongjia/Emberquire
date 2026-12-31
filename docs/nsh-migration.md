# Migration: Go + MyGo  →  Rust + nsh (TSX UI)

Status: stages 0–2 done on branch `agent/nsh-migration` and its stacked PRs. Everything else below is planned, one task per row.
The Go implementation stays in the tree and keeps working until stage 7 (parity), then it is deleted in one PR.

## Decision record

| Question | Choice | Why |
|---|---|---|
| App shape | nsh `mixed` template: TSX UI in `app/`, Rust in `app/core` + `app/ext/emberquire-native` | Owner asked for "Rust nsh + TSX UI". `mixed` is exactly that: TSX on QuickJS with a Rust nshm of its own |
| Where Go logic goes | Ported to Rust, not wrapped | A Go sidecar/cgo lib would defeat iOS/Android/Web targets and "no extra runtime" |
| Layering | `emberquire-core` (pure Rust, no nsh) ← `emberquire-native` (thin nshm binding) ← TSX | Core is testable with plain `cargo test`; UI never holds logic |
| Data crossing Rust→TSX | JSON strings of the serde models, typed once in `ui/*.ts` | Simple, stable; revisit with nsh records if lists get hot |
| Database | **Same SQLite schema**: migrations copied verbatim to `app/core/migrations` | Existing libraries and sync payloads open unchanged; no data migration step |
| Old code | Kept until parity | Never a half-working app on `main` |

## Go → Rust map (lines are non-test Go)

| Go package | Lines | Rust target | Stage | Notes |
|---|---|---|---|---|
| `internal/core` | 181 | `core::model` | 1 (Book done) | serde, same JSON keys |
| `internal/store` | 2337 | `core::store` | 1 (books, outbox, HLC); 2 (everything else: bookmarks, annotations, shelves, tags, conversations/messages, progress, settings, reading time, FTS incl. CJK substrings, snapshot, remote-op merge) | one file per Go file under `core/src/store/`; every case of Go's `store_test.go` has a Rust twin in `store/tests.rs` (same name, snake_case). Timestamps are RFC 3339 on the wire like Go (`core::ts`); the network side of sync stays stage 5 |
| `internal/library` | 571 | `core::library` | 3 | import (hash, dedupe, cover), download/URL open |
| `internal/formats` | 3524 | `core::formats::{epub,mobi,txt,fb2,pdf,cbz}` | 3 | EPUB/TXT first; MOBI/FB2/CBZ parallel tasks. PDF: pdfium via `pdfium-render` (decision needed per platform) |
| `internal/epubcfi`, `mathml` | 2080 | `core::epubcfi`, `core::mathml` | 3 | pure logic, port with the existing Go tests as golden cases |
| `internal/render` | 11554 | `core::render` | 4 | semantic blocks/spans per section (`NativePage`); pagination moves to the UI side |
| `internal/sync` | 664 | `core::sync` | 5 | push/pull, HLC LWW merge, E2EE (Argon2id + AEAD) |
| `internal/ai` | 370 | `core::ai` | 5 | OpenAI-compatible client, SSE, RAG top-4 |
| `internal/export` | 254 | `core::export` | 5 | Markdown / JSON |
| `ui/*.go` (18k) | 18221 | `app/ui/*.tsx` | 2, 4, 6 | see UI table |
| `web/`, `server/` | – | unchanged | – | Cloudflare Worker + web bridge stay as they are; the Rust sync client talks to the same API |

## UI (TSX) plan

| Screen | Go source | Stage |
|---|---|---|
| Bookshelf (collections, reading/unread/done/unfiled filters, tags, sort, format filter, full-text search, continue-reading strip) | `ui/app.go`, `components.go` | 2 done (`app/ui/Bookshelf.tsx`, logic in `shelf.ts`); covers/import wait for stage 3 |
| Book info (file facts, EPUB metadata, accessibility groups), tags | `ui/bookinfo.go` | 2 done (`BookInfoDialog.tsx`, `bookinfo.ts`); the EPUB metadata fields fill in with the parsers in stage 3 |
| Reader: reflowed text, links, footnotes, CJK/vertical/RTL/ruby, spread | `ui/reader*.go`, `native_*.go`, `paginate.go`, `vlayout.go`, `ruby.go` | 4 (largest risk) |
| Reader: PDF page bitmaps, fixed-layout | `ui/fixed_reader.go` | 4 |
| Notes/bookmarks panel, annotations, AI panel | `ui/stage7*.go` | 6 |
| Account / sync / E2EE unlock, settings, theme, fonts, i18n | `ui/account.go`, `theme.go`, `fonts.go`, `locale.go` | 6 |
| Read-aloud / media | `ui/readaloud.go`, `media.go` | 7 |

Reader risk: MyGo draws text itself (go-text typesetting); nsh uses the platform text engine. Prototype both a
`Text`/rich-text block renderer and the `WebView` route for stage 4 and cut on real EPUBs before porting the
paginator; do not port `paginate.go` line by line first.

## Stages and acceptance

0. Scaffold `app/` (nsh `mixed`). Done: `nsh test` builds the Rust crate and runs headless.
1. `emberquire-core`: models, SQLite store (books, outbox, HLC). Done: `cargo test` in `app/core`.
2. Store parity + bookshelf/info screens. Done.
3. Formats + import (EPUB/TXT, then MOBI/FB2/CBZ/PDF), CFI, FTS search.
4. Reader (text, navigation, progress restore, footnotes, search-in-book).
5. Sync, E2EE, AI, export.
6. Annotations, bookmarks, shelves UI, account/settings, i18n.
7. Parity run (open the same library in old and new app, diff), packaging per platform, delete Go.

Each stage ends with: `cargo test` in `app/core` green, `nsh test` in `app/` green, and a screenshot/recording of the
screens it touches (`nsh run app`).

## Build and test

```sh
cd app/core && cargo test            # core, no UI
cd app && nsh check && nsh test      # type check TSX + headless UI tests (builds the Rust nshm)
cd app && nsh run app                # desktop window with hot reload
```
Needs nsh 0.11.1. With mise: `mise x rust@1.100.1 nsh@0.11.1 -- nsh test`.
