# 阅读器选型：WebView（方案 B）

**一句话结论：EPUB 阅读页用 nsh `WebView` 渲染自包含的章节 HTML（方案 B）；Rust 只产出语义块、章节 HTML、目录、搜索和定位，不逐行移植 `paginate.go`。**

- 任务：T-0202（迁移阶段 4）· 分支 `agent/reader-stage4` · 2026-12-31
- 原型代码：`app/ui/reader-native.tsx`（A）、`app/ui/reader-web.tsx`（B）、共用外壳 `app/ui/reader.tsx`
- Rust 侧：`app/core/src/render.rs`（解析与渲染模型）、`app/core/src/render_progress.rs`（进度持久化）

## 为什么要对比

Go + MyGo 版的阅读器自己排版：`ui/reader*.go`、`native_*.go`、`paginate.go`、`vlayout.go`、`ruby.go`，连中文竖排和 ruby 都是自绘的。nsh 的 `Text` 用平台文本引擎（macOS 上是 CoreText），没有 MyGo 那种排版控制。阶段 4 是迁移里风险最大的部分，所以先用同样的书做两个真实原型并排看，再决定阅读页用哪条路、要不要移植分页器。

## 两个原型

两个原型共用同一套外壳（`app/ui/reader.tsx`：翻页、滚动、目录、搜索、脚注弹层、进度保存/恢复），只换渲染器和一个 `mode` 参数：

| | 方案 A：原生 `Text` | 方案 B：`WebView` |
|---|---|---|
| 渲染器 | `app/ui/reader-native.tsx` | `app/ui/reader-web.tsx` |
| Rust 产出 | `Epub::blocks()` → `Block[]`/`Span[]`（`b`/`i`/`rt`/`href`/`note`，图片 `data:` URI 加宽高） | `Epub::chapter_html()` → 自包含 HTML（内联书内 CSS、图片转 `data:`、去掉脚本/iframe/表单/远程 URL） |
| 排版 | 平台文本引擎；`List` + 嵌套 `Text`，ruby 用行内上下两行 `Text` 模拟 | WebKit（WKWebView）用页面 CSS 排版；`READER_JS` 通过 `postMessage` 回传进度、脚注、链接 |
| 翻页 | 外壳按章节比例 `1/pages` 翻页，列表 `scrollToIndex` | 外壳同一套比例翻页，页面脚本滚到比例位置并按 `scrollHeight/clientHeight` 报告 `pages` |
| 脚注 | `note` span 的 `onPress` 打开 `Sheet` | 页面脚本截获指向脚注元素的 `a[href^="#"]`，发 `{t:"note",text}` 打开同一个 `Sheet` |
| 搜索 | Rust `Epub::search()` 在章节纯文本上找；跳到块 | 同一份结果按章节比例跳转，`__eq.find(q)` 用 `<mark class="eq-hl">` 高亮第一个匹配并滚到它 |
| 进度 | 外壳算 `Locator`（`spineIndex`、`y`、`percent`）存 `reading_state` | 同左 |

两个原型都用 `nsh` 的 macOS 窗口真实渲染并截图：`nsh test --target macos` 跑一个临时用例，`app.screenshot(path)` 保存窗口 PNG（900×700 视口）。没有用浏览器截图代替，也没有用 headless 的画面。

## 对比用书

三本都放在 `app/core/tests/fixtures/`（由 `logs/mkepub.py` 生成的小 EPUB，覆盖最容易出问题的排版）：

| 书 | 内容 |
|---|---|
| `vertical.epub` | 中文竖排：`html{writing-mode:vertical-rl}`、`page-progression-direction="rtl"`，3 章 |
| `footnotes.epub` | 2 章英文：粗体/斜体、3 个脚注引用 `[1][2][3]`（脚注正文在 `aside epub:type="footnote"`，书内 CSS `aside{display:none}`）、一张 120×120 红色图片、脚注后的段落 |
| `ruby.epub` | 日文：几乎每个汉字都带 `<ruby><rt>` 注音，2 章 |

## 并排截图

每张图左 = 方案 A（原生 `Text`），右 = 方案 B（`WebView`），同一本书、同样 900×700 视口。

### 竖排中文 `vertical.epub`

![竖排中文：左 A 原生，右 B WebView](reader/vertical-compare.png)

- **A（左）**：只能横排。nsh 的 `Text` 没有 `writing-mode`，`style` 里只有 `writingDirection: "auto" | "ltr" | "rtl"`（基线方向），竖排中文书在原生 `Text` 里退化成从左到右的横排，整页的竖列、右起阅读顺序全部丢失。
- **B（右）**：`html.eq-v{writing-mode:vertical-rl}` 加上书内自己的 `writing-mode`，正文竖列、从右向左排，`第一章` 标题在最右列，窗口第一屏就是书的开头。书内 CSS 的 `p{text-indent:1em}`、`h1{font-size:1.6em}` 也都在。

### 脚注和图片 `footnotes.epub`

![脚注与图片：左 A 原生，右 B WebView](reader/footnotes-compare.png)

- **A（左）**：段落、粗体（`strong`）、斜体（`Emphasis`）都对；脚注引用 `[1]` 是正文里的一个小号蓝色文字 span，点击能打开脚注弹层（headless 测试覆盖了这条路径）；图片单独占一行，是 120×120 的 `Image` 块。
- **B（右）**：`<strong>`/`<em>`、`<sup>` 上标脚注引用、`<img width="120" height="120">` 都按 HTML 原样排版，段内图片与文字的关系和书里一致；点击 `[1]` 由页面脚本发 `{t:"note"}` 给外壳，弹同一个 `Sheet`（脚本逻辑，未在移动端实跑）。

### 日文 ruby `ruby.epub`

![ruby：左 A 原生，右 B WebView](reader/ruby-compare.png)

- **A（左）**：ruby 只能拿一个行内 `View` 把注音 `Text` 和正文 `Text` 上下叠起来。这个行内盒子的基线取第一行（注音）的基线，于是正文比同行其余文字低、行高被撑高，注音和汉字的对齐全看上下文，不能算正确的 ruby。
- **B（右）**：浏览器原生的 `<ruby>/<rt>`，注音在汉字正上方、正文基线和同行其他字对齐，书内 `rt{font-size:.5em}` 生效，行距 `line-height` 也正常。

## 对比结果

| 维度 | A 原生 `Text` | B `WebView` |
|---|---|---|
| 中文竖排 | **做不到**（无 `writing-mode`） | 支持（`vertical-rl`，从右向左） |
| ruby 注音 | 行内叠两行模拟，基线错位、行高变大 | 原生 `<ruby>`，对齐正确 |
| 粗体 / 斜体 | 支持 | 支持 |
| 脚注引用 → 弹层 | `note` span `onPress` → `Sheet` | 页面点击 → `postMessage` → 同一个 `Sheet` |
| 图片 | 独立 `Image` 块（`data:` URI、宽高来自 `width`/`height`） | `<img>` 原样留在段落里，`max-width:100%` |
| 书内 CSS | 不能用，只映射了少量语义 | 直接生效（`@import`/远程 `url()` 被去掉） |
| 搜索命中高亮 | 无（只能跳到块） | `__eq.find()` 用 `<mark>` 高亮并滚动到匹配处 |
| 分页 | 不需要移植 `paginate.go`；按章节比例翻页 | 同左；页面报告视口页数 |
| headless 测试 | 可测（`nsh test` 无头） | WebView 在 headless 里没有页面；外壳（翻页/进度/目录/搜索/脚注）用同一套逻辑在原生原型上测 |

## 结论

**选 B（`WebView`）。** 中文竖排和 ruby 是 Emberquire 书架里真实存在的书，原生 `Text` 这两样都只能退而求其次；`WebView` 直接复用书里的 CSS 和 HTML 语义，阅读页外壳（翻页、目录、搜索、进度、脚注）不依赖渲染器，换渲染器只换 `reader-native.tsx` ↔ `reader-web.tsx` 一个文件。原生原型保留在仓库里作对照（`mode="native"`）和 headless 测试的载体。

## 按结论实现的阅读页

- **入口**：`Bookshelf` 的 epub 书多了一个 `Open` 按钮（有 `path` 时）→ `App.tsx` 调 `Reader.open(book.path)` 并用 `ReaderScreen mode="web"` 打开；`Back` 回到书架。
- **外壳 `app/ui/reader.tsx`**：
  - 状态：`spine`（章节）、`frac`（章节内比例 0..1）、`pages`（视口页数，由页面报告，headless 默认 1）、`percent`（全书进度）。
  - 翻页：`turnPage()`（`reader-model.ts`）把 `frac` 加减 `1/pages`；越过 1 进入下一章开头，越过 0 回到上一章末尾。翻页逻辑在纯函数里，有单测。
  - 目录：`reader.tocJson()`；带 `#fragment` 的条目用 `blocksJson()` 找到对应块的 `id` 算比例，跳到块首。
  - 搜索：`reader.searchJson(q, 50)` 列出命中（章节 + 片段），点一条打开对应章节/比例并高亮；空查询清空。
  - 脚注：页面/原生 span 触发 `note` → 底部 `Sheet` 显示脚注正文。
  - 进度恢复：打开书时读 `library.progressJson(bookId)`（`reading_state.locator`），定位到 `spineIndex` 和章节内比例 `y`；日常滚动/翻页/跳转回写 `library.saveProgressJson()`。
- **Rust `app/core/src/render.rs`**：
  - `Epub::open`：现阶段的适配层，直接读 zip（`container.xml` → OPF manifest/spine → nav/NCX 目录），等阶段 3a 的完整解析合并后替换它，下面的渲染模型不变。
  - `Epub::blocks()`：语义块（`p`/`h*`/`li`/`quote`/`img`），`Span` 带粗体/斜体/ruby 注音/链接/脚注正文。
  - `Epub::chapter_html()`：自包含 HTML。书内 `<link rel=stylesheet>` 与 `<style>` 内联；`<img>` 转 `data:` URI；`<script>`、`<iframe>`、表单、事件属性和 `javascript:` 链接不输出；远程图片/`url()` / `@import` 去掉（EPUB 解析出来的是不可信内容）。
  - `Epub::search()`、`Epub::locator()`/`percent()`、`Locator`（`kind`/`href`/`spineIndex`/`y`/`percent`，与 Go `core.Locator` 的 JSON 键兼容）。
  - `READER_CSS` / `READER_JS`：竖排 class、脚注弹层桥、进度上报、`__eq.seek` / `__eq.find`。
- **进度存储 `app/core/src/render_progress.rs`**：`Store::save_progress` / `Store::progress` 写 `reading_state` 并入 outbox，payload `{bookId, locator}` 与 Go `Store.SaveProgress` 一致；nshm 暴露 `Library.saveProgressJson` / `progressJson`。
- **Sheet 里的列表**：目录和搜索结果的 `List` 给了固定高度（`320` / `300`）；`Sheet` 按内容撑开，虚拟列表没有内容高度时不会画行——真实窗口测试发现后改的。
- **没有移植 `paginate.go`**：原生原型和 WebView 都不做 MyGo 式自绘分页；翻页是章节比例 + 页面报告的视口页数。

## 测试与验证

**Rust core（`app/core`，`cargo test`）：13 passed, 0 failed。** 覆盖 `render.rs` 11 个用例：三本 fixture 的解析（`vertical` 竖排方向/3 章/目录/搜索、`footnotes` 图片 `data:` URI/脚注正文/脚注不进正文/`blocks`、`ruby` 的 `rt` 与 HTML `<ruby>`）、目录嵌套与 spine、图片与 HTML 桥、搜索/进度/`Locator`、base64/路径、HTML 自包含（脚本/iframe/`javascript:`/远程图片/事件属性都不输出）、CSS 远程 `url()`/`@import` 清理；`render_progress.rs` 1 个：进度往返 + outbox 入队 + 非法 percent 拒绝；`store.rs` 2 个既有用例。

**阅读页（`nsh test`，在真实 macOS 开发宿主窗口里跑）：10 passed, 0 failed（25.1s）。**

```text
✓ App.test.tsx › bookshelf adds, filters and removes books through Rust (3.2s)
✓ Ui/reader-model.test.ts › block index and fraction round trip, layout free
✓ Ui/reader-model.test.ts › spine clamps and progress parses
✓ Ui/reader-model.test.ts › page turns move by a viewport and cross chapters at the ends
✓ Ui/reader-model.test.ts › toc target resolves a fragment to a block
✓ Ui/reader.test.tsx › next / previous page: inside a chapter, across chapters, and back (4.1s)
✓ Ui/reader.test.tsx › reading progress is saved to the library and restored on reopen (4.2s)
✓ Ui/reader.test.tsx › table of contents jumps to a chapter (4.3s)
✓ Ui/reader.test.tsx › a footnote reference opens its text in a sheet (4.2s)
✓ Ui/reader.test.tsx › in-book search lists hits and jumps to one (4.4s)
✓ 10 tests: 10 passed, 0 failed (25.1s)
```

- `reader.test.tsx` 打开 `ui/reader-app.tsx`（读 `core/tests/fixtures/footnotes.epub`，`mode="native"`，因为无头/宿主窗口里的 WebView 内容不在 NSH 的可访问树里）：翻页（章内 → 下一章 → 回上一章末尾）、进度恢复（翻到第 2 章 → 关闭阅读页 → 重新打开，读到 `reading_state` 里保存的 locator，标签仍是 `2/2` 且显示第 2 章正文）、目录跳转、点脚注 `[1]` 弹 `Sheet` 并关闭、搜索命中列出来并跳到第 2 章。
- 真机窗口测试抓到两个问题并已修：目录/搜索 `Sheet` 里的 `List` 没给高度时虚拟列表不画行（`Sheet` 按内容撑开，列表没有内容高度）→ 给了固定高度；顶部「Contents / Search」触发改成带 `role="button"` 的 `View onPress + Text`。
- **未跑完的部分**：默认的无头 `nsh test`（不带 `--target`）需要冷编译一份无头 runner，这次时间窗内没编完，以上 10 个用例是在 `--target macos` 宿主上跑通的同一批文件；无头 runner 编好后应再跑一次 `nsh test` 确认（`reader-app.tsx` 与测试不依赖真实宿主）。
- **截图**：6 张 `app.screenshot()` 原始窗口图是 1800×1400（2x），缩到 900×700 放进 `docs/reader/`；`*-compare.png` 用 `ffmpeg -filter_complex hstack` 左右拼接。
- **未验证**：WebView 页面内的交互——滚动上报进度、点 `[1]` 发 `{t:"note"}` 打开 Sheet、`__eq.find` 高亮——没有自动化用例（无头 WebView 没有页面，真实宿主里 WebView 内容也不在可访问树里），只验证了真实 macOS `WebView` 的排版截图；iOS / Android / Windows / Linux 都没跑过。

## 已知限制与风险

- **Windows**：nsh 0.11.1 文档写明 WebView2 是子窗口，NSH 自己的内容（`Sheet`、对话框）画在 WebView 之下；脚注弹层/目录在 Windows 上会被 WebView 盖住。要支持 Windows，应把脚注/目录做成页面内覆盖层（或等 nsh 更新）。macOS / iOS / Android / Linux 没有这个问题（Linux 需 WebKitGTK 6.0）。
- **headless 测试的边界**：`nsh test` 无头环境里 WebView 没有真实页面，所以翻页、进度恢复、目录、搜索、脚注弹层的自动化用例跑在**同一个外壳 + 原生原型**上；`READER_JS`（滚动进度、脚注消息、搜索高亮）只在真实 macOS 窗口截图中验证了渲染，没有自动化交互用例，也没有在 iOS / Android / Windows / Linux 上跑过。
- **阶段 3a 依赖**：`Epub::open` 是临时最小解析（zip + container + OPF spine + nav/NCX）；3a 的完整解析（OPF 元数据、CFI、MathML、deobfuscation 等）合并后替换这个入口。`blocks()`/`chapter_html()`/`search()` 已按章节路径读取，替换时不动。
- **安全**：EPUB 是外部输入。章节 HTML 只输出排版标记，脚本/iframe/表单/事件属性丢弃；图片只保留 EPUB 内部文件的 `data:` URI；书内 CSS 去掉 `@import` 和任何非 `data:`/`#` 的 `url()`；`style` 属性带远程 `url()` 时整条丢弃。`WebView` 只加载内联 HTML，`nsh.json` 的 `capabilities.webview.hosts` 为空数组，不允许任何远程页面。
- **固定版式 / PDF** 不在本次范围（`fixed_reader.go` 是阶段 4 的另一半）。

## 复现

```sh
# core 测试（解析、渲染模型、进度、存储）
cd app/core && mise x rust@1.100.1 -- cargo test

# 阅读页测试（翻页、进度恢复、目录、搜索、脚注）：这次跑在真实 macOS 宿主窗口上
cd app && mise x rust@1.100.1 nsh@0.11.1 -- nsh test ui/reader-model.test.ts ui/reader.test.tsx App.test.tsx --target macos
# 无头版（不写 --target）是同一批测试；本次未跑完（见上）

# 两个原型的真实窗口截图（临时用例 ui/reader-shot.test.tsx，nsh test --target macos）：
# 把 ui/reader-app.tsx 顶部的 BOOK/MODE/START_OPEN 改成对应值，运行
#   nsh test ui/reader-shot.test.tsx --target macos
# 并把保存的窗口 PNG 放进 docs/reader/；两张图用 ffmpeg 横向拼成 *-compare.png。
```
