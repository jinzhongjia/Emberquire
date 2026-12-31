# PDF 方案决策（nsh 迁移阶段 3b）

状态：已定稿，尚未实现。对应任务 T-0201；阶段 3 只落定引擎与各平台接入方式，`app/core/src/formats/pdf.rs` 与阅读器 PDF 位图在后续阶段实现。

## 结论

**PDF 引擎用 PDFium，经 `pdfium-render` 0.9.8 接入，面向 nsh 的全部原生目标（macOS、iOS、Android、Windows、Linux）。nsh 的 Web 目标不接 `pdfium-render`：Web 端 PDF 用 PDF.js（沿用 `docs/design.md` 的 Web 方案），本轮不实现。**

一句话理由：PDFium 一个库同时给出位图、文字层（检索/索引/RAG 需要）、书签大纲与元数据，渲染质量与现版 Go 实现同源；`pdfium-render` 的原生绑定已在本机 macOS 实测跑通，iOS 走静态库可行；Android 需要 APK 多带一个 `libpdfium.so` 或自建静态库，属于打包改动，不需要换引擎；Web 上 `pdfium-render` 需要额外的 Emscripten `pdfium.js` + `pdfium.wasm` 和页面级 JS 引导，且现成 WASM 构建有已知堆限制，接进 nsh 自己的 wasm 运行时风险和体积都不划算。

## 现状（Go 版要替代的东西）

`internal/formats/pdf` 用 `go-pdfium` 的 **WebAssembly 后端**（wazero 在进程内沙箱执行 PDFium）：

- `Validate`：检查 `%PDF-1.x` 头和尾部 1 KiB 内有 `%%EOF`，大小上限 200 MiB（`internal/library`）。
- `Open`：30 秒超时、256 MiB WASM 内存上限、空 `FSConfig`；取页数、Title/Author。
- `Outlines`：书签树 → `(Title, Page, Depth)`；`Text(page)`：整页文本，用于全文索引/搜索；`RenderSize(page, w, h)`：默认 1400×1800，最大 4096×4096，返回 RGBA 位图。
- 原生阅读在 `internal/render/native.go` 用 `RenderSize(index, 1400*zoom, 1800*zoom)` 取位图。

迁移后上述能力都要保留；`pdfium-render` 对应为 `PdfDocument`（`pages().len()`、`metadata()`、`bookmarks()`）、`PdfPage::text()`（含 `chars()` 字符框，可支撑阶段 4 的 PDF 选区）、`PdfPage::render_with_config(&PdfRenderConfig::new().set_target_width(1400))`（RGBA）。

## 候选引擎对比

| | `pdfium-render` 0.9.8 + PDFium | `hayro` 0.10（纯 Rust） |
|---|---|---|
| 渲染 | PDFium（Chromium 同源），成熟 | 纯 Rust，支持大部分 PDF，弱在透明组/特殊特性 |
| 文字提取 / 字符框 | 有（`page.text()`、`chars()`） | 无提取 API（只有语法层与渲染） |
| 书签大纲 / 元数据 | 有 | 元数据有；书签需自己做 |
| 原生依赖 | 每平台带 PDFium 动态库（6–7 MB）或静态链接（iOS 16 MB/架构） | 无，编译进二进制 |
| Web (wasm32) | 需 Emscripten 模块 + 页面 JS 引导，见下 | 直接编译进 nsh 的 wasm 运行时 |
| 实测速度（macOS，见下） | 首屏 38–160 ms，后续页 10–33 ms | 首屏 25–39 ms，后续页 2–33 ms |
| 许可 | pdfium-render MIT/Apache-2.0；PDFium BSD-3-Clause | Apache-2.0/MIT |

`hayro` 实测渲染质量与 PDFium 在 3 个样本上肉眼一致、速度更快，但它不提供文字层与书签，不能单独满足导入索引、页内搜索和 PDF 选区；本次不作为主引擎，只在「Web 端不接 PDF.js」时作为备选（需要接受无文字检索）。

## 实测数据（macOS arm64，release 构建）

环境：Apple Silicon macOS，`rustc 1.100.1`，`cargo build --release`；PDFium 为 bblanchon/pdfium-binaries `chromium/8244`（PDFium 162.0.8244.0），`libpdfium.dylib` 7,623,872 字节，`pdfium-render` 0.9.8 默认特性（`pdfium_latest` = 8179 绑定 + `thread_safe`），运行时 `Pdfium::bind_to_library` 动态加载；`hayro` 0.10 默认特性，白底。每页 render 到目标宽 1400 px（对应 Go `RenderSize` 的默认宽度），单进程重复 3 次取中位数。基准程序与原始输出留在 `~/.noop/work/T-0201-pdf`（`bench/`、`fixtures/`、`out/`）。

样本：

- `synthetic-40p.pdf`：程序生成的 40 页文字 + 矢量图（29 KB）。
- `Acknowledgments.pdf`：系统自带真实文档，231 页，546 KB，纯文字 + 字体。
- `rime.pdf`：系统自带真实文档，1 页，320 KB，位图/路径图形，无文字层。

| 文档 | 引擎 | 打开 | 第 0 页 | 中间页 | 末页 | 文字层 |
|---|---|---|---|---|---|---|
| synthetic-40p (40 页) | pdfium-render | 0.27 ms | 158 ms | 19 ms（p20） | 18 ms（p39） | 1.4–3.4 ms，2403/2448/2482 字 |
| | hayro | 0.3–1.6 ms | 26 ms | 16 ms | 18 ms | 无 API |
| Acknowledgments (231 页) | pdfium-render | 2.5 ms | 41 ms | 32 ms（p115） | 26 ms（p230） | 1.4–4.8 ms，2734/2808/2185 字 |
| | hayro | 1.4–4.0 ms | 33 ms | 23 ms | 19 ms | 无 API |
| rime (1 页) | pdfium-render | 4.2 ms | 11 ms | – | – | 0 字（图形页） |
| | hayro | 0.1–2.4 ms | 3.9 ms | – | – | 无 API |

其他实测与观察：

- `Pdfium::bind_to_library` 首次绑定 `dlopen` 耗时 64–84 ms（3 次），之后进程内全局复用。
- 输出位图：1400×1812 RGBA = 9,909 KiB（约 9.7 MiB）/页；rime 页为 1400×1018 = 5,567 KiB。`Acknowledgments` 与 `synthetic` 第 0 页明显偏慢（123–160 ms / 38–41 ms）是 PDFium 首次渲染的字体/图形懒初始化，后续页 10–33 ms，说明**首屏预热成本要算进打开到首屏的预算**，但离 `docs/design.md` 的 300–500 ms 目标仍有余量。
- 文字层提取 1–5 ms/页、约 2.2–2.8 千字/页，逐页建全文索引成本可接受。
- 视觉抽查：pdfium-render 与 hayro 的 synthetic p21、Acknowledgments p115、rime p0 转 PNG 后肉眼一致（rime 的白色镂空在 hayro 透明底上初始显示为空白，改白底后一致；正式实现必须指定白底，PDFium 位图本身不透明）。
- 机器上同时有其他 Rust 构建时首轮数字会偏高（同一次 PDFium p0 曾测到 322 ms），上表是空载重复 3 次的中位数。

## 各平台可行性（nsh）

| 平台 | 方式 | 产物大小（实测下载） | 结论 |
|---|---|---|---|
| macOS | `pdfium-render` 动态加载 `libpdfium.dylib`（或静态 `libpdfium.a`） | bblanchon `mac-arm64`：tgz 3,755,454 B，解压 dylib 7,623,872 B | 已实测可用。nsh macOS 是 Rust 二进制 `.app`：dylib 要放进 app bundle 并签名（hardened runtime 下需同 team 签名），或自建静态库用 `static` 特性。 |
| Windows | 动态加载 `pdfium.dll`（`libloading`） | bblanchon `win-x64` tgz 4,169,121 B、`win-arm64` 3,852,739 B | 可行，未在本机验证。dll 随 exe 分发。 |
| Linux | 动态加载 `libpdfium.so` | bblanchon `linux-x64`/`linux-arm64` tgz 同量级 | 可行，未在本机验证。 |
| iOS | `pdfium-render` 的 `static` 特性静态链接，需同时开 `libc++`（Apple 另有 `core_graphics` 特性） | bblanchon `ios-device-arm64.tgz` 6,867,331 B（framework 内二进制 7,180,920 B）；paulocoutinhox `ios.zip` 58,718,222 B：`libpdfium_arm64-device.a` 16,312,032 B、arm64 模拟器 16,444,792 B、x64 模拟器 17,337,112 B | 路径明确但**未编译/未上真机**：nsh iOS 把 Rust 编成静态库交给 Xcode 宿主，`PDFIUM_STATIC_LIB_PATH_aarch64_apple_ios` 指向设备 `.a` 即可把 PDFium 链进去；需 Xcode 构建脚本、真机增量体积与 App Store 审核实测。 |
| Android | 只有 `libpdfium.so` 动态库可用；静态链接需自行从 PDFium 源码构建 `.a` | bblanchon `android-arm64.tgz` 3,635,879 B，解压 `libpdfium.so` 6,732,416 B；paulocoutinhox `android.zip` 12,551,528 B 仅含 4 个 ABI 的 `.so`（arm64-v8a 6,426,896 B、x86_64 6,672,504 B、armeabi-v7a 4,246,460 B、x86 6,129,056 B），无 `.a` | 可行但**要改打包**：nsh 的 Android 打包目前每个 ABI 只放生成的 `libnsh.so`（`crates/nsh-cli/src/rust_app.rs` 把 app 的 cdylib 装成 `libnsh.so`）。方案 A（推荐）：给 nsh 打包加「额外原生库」入口，把 `libpdfium.so` 放进 APK 的 `lib/<abi>/`，`pdfium-render` 动态绑定按平台库名加载；方案 B：自建 PDFium 静态库走 `static` 特性，不改打包但维护成本高。`aarch64-linux-android` 的 `cargo check` 已通过，**未在设备/模拟器实际加载 `.so`**。 |
| Web | `pdfium-render` 在 wasm32 上编译为 `Pdfium::bind_to_system_library()`（`cargo check --target wasm32-unknown-unknown` 已通过），但运行时必须先由页面 JS 加载 Emscripten 的 `pdfium.js` + `pdfium.wasm` 并调用 `initialize_pdfium_render()`，否则返回 `PdfiumWasmModuleNotInitialized` | bblanchon `wasm.tgz` 2,816,800 B：`pdfium.wasm` 5,627,481 B + `pdfium.js` 166,092 B；paulocoutinhox `wasm.zip` 13,414,692 B 只有 Emscripten 静态库 `libpdfium.a` 16,823,828 B + node 示例 | **不推荐**。障碍：(1) 需要页面级 JS 引导与第二个 WASM 运行时，超出 nsh web 打包（nsh 只产自己的 `nsh.wasm` + `nsh.js`）；(2) pdfium-render 的 wasm 绑定依赖 `wasm-bindgen`（`= "0"`，本次解析到 0.2.131），而 nsh 0.11.1 的 web glue 固定按 0.2.129 处理；(3) pdfium-render README 明确警告 bblanchon 的 WASM 构建是不可增长的堆，打开超过几页的文档会 OOM，推荐用 paulocoutinhox 构建，而 paulocoutinhox 的 wasm 包并非浏览器可直接加载的 `js+wasm`。 |

### Web 的决定

nsh Web 端本轮不接 `pdfium-render`。如果阶段 4 要让 nsh Web 也能读 PDF，用 **PDF.js**（Apache-2.0，`docs/design.md` 已选型），在页面层渲染，不经过 `app/core`。另一个不需要额外 JS 运行时/动态库的备选是 `hayro` 0.10（纯 Rust；本次未单独验证其 wasm32 构建），但需要接受没有文字层/书签；作为备选记录，不选。

## 安全与资源边界

- PDFium 解析不可信 PDF：原生进程内运行，没有 Go 版 wazero 的 WASM 内存沙箱与「30 秒取消」能力。PDFium 是 Chromium 的 PDF 引擎、持续修 CVE，但桌面端一个 PDFium 崩溃会带走整个 app。缓解：固定并定期升级 PDFium 版本（本次评估 162.0.8244.0，2026-12-29 发布）；`Validate` 先挡明显坏文件与 >200 MiB；渲染/解析放独立工作线程，单页尺寸上限沿用 4096×4096；实例单线程（`thread_safe` 特性串行化），同一时间只保留 1–2 张位图（每张 ~9.7 MiB），离屏页及时释放；PDFium 不执行 JavaScript/XFA（`pdfium_enable_v8`/`pdfium_enable_xfa` 都不开）。
- 不做进程外沙箱；如果后续要求「PDFium 崩溃不拖垮 app」，再评估把渲染挪到辅助进程（桌面）或 wasm 沙箱，不在本轮范围。
- 许可：PDFium BSD-3-Clause（随二进制附 LICENSE），`pdfium-render` MIT/Apache-2.0，均与项目现有许可兼容；iOS/Android 包体分别约 +7 MB（动态）或 +16 MB/架构（iOS 静态）。

## 后续实现落点（不在本任务）

1. `app/core/src/formats/pdf.rs`：纯 Rust 的 `validate()`（与 Go 同规则）+ `cfg(not(target_arch = "wasm32"))` 的 `Document` 封装 `pdfium-render`（页数、元数据、大纲、文本、`render(index, width, height)` → RGBA）；wasm32 下返回明确的不支持错误。
2. `app/ext/emberquire-native`：启动时绑定 PDFium（macOS `.app` 内 dylib 路径或静态链接；Android `System.loadLibrary`/`dlopen("libpdfium.so")`；iOS 静态）。
3. 打包：macOS 把 `libpdfium.dylib` 放进 `Contents/Frameworks` 并随 app 签名；Android 给 nsh 打包加额外 `.so` 入口（或改静态）；iOS Xcode 工程加 `libpdfium_arm64-device.a` 并按设备/模拟器选片。
4. 阶段 4 阅读器：1400×1812（缩放 ×zoom）RGBA → nsh `ImageData::from_rgba` / 图片组件；首屏前预热绑定与首页；文字框用 `PdfPageTextChar` 支撑选区与搜索。

## 未验证 / 风险

- iOS 静态链接（真机 + 模拟器）未编译、未跑（本机没有 `aarch64-apple-ios` target）；Windows/Linux 未跑；Web 未做 pdfium-render 的运行时集成（结论是不接，不投入）。
- 已做的编译验证（`pdfium-render 0.9.8` 默认特性、`thread_safe`，`cargo check --lib`）：`aarch64-linux-android` 通过（41 s，`libloading` 正常编译，说明动态绑定路径在 Android 目标可编译）；`wasm32-unknown-unknown` 通过（2 min 11 s，解析到 `wasm-bindgen 0.2.131`、`web-sys 0.3.108`，只证明能编过，不等于 nsh web 运行时能加载）。
- `pdfium-render` 0.9.8 默认按 PDFium API 8179 生成绑定，实测库是 8244；本次用到的接口正常，但新 API 不在绑定里，后续需要新接口时升级 `pdfium-render` 特性或换 `pdfium_future`。
- Go 版的 WASM 沙箱隔离在原生方案中没有了（见「安全」）。
