# 跨平台电子书阅读器设计方案

## 1. 目标与范围

本项目是一个本地优先的跨平台电子书阅读器。客户端覆盖 macOS、Windows、Linux、iOS、Android 和 Web，书库、阅读进度、标注、备注和 AI 对话在多端之间通过 Cloudflare 同步。墨水屏显示器与墨水屏阅读器（Kindle、Kobo、文石等）是正式支持目标。

| 类别 | 目标 |
|---|---|
| 格式 | EPUB、PDF、MOBI、AZW3、FB2、TXT、Markdown、HTML、CBZ/CBR |
| 核心功能 | 书架管理、目录、全文搜索、阅读进度、标注高亮、备注、标签、书签、标注导出 |
| AI 功能 | 划词问答、段落/章节解读、章节摘要、全书问答（RAG）、AI 标注回链 |
| 同步 | 三端以上本地优先同步，离线可用，支持端到端加密 |
| 平台 | 桌面（macOS/Windows/Linux）、移动（iOS/Android）、Web、墨水屏 |
| 非目标 | DRM 加密书（KFX、Adobe DRM）、手写笔迹标注（后续版本）、有声书 |

设计上的硬约束：

- 内存要小。桌面端空闲内存目标是原生 UI 模式低于 60 MB。
- 性能要高。翻页、打开书、同步都要求低延迟。
- 墨水屏优先。翻页是整页刷新，禁用动画，支持二值或 16 级灰度显示。
- 纯 Go。客户端全栈 Go，桌面与移动端不依赖 cgo，任意机器可以交叉编译。
- 离线优先。没有网络时所有功能可用，联网后自动收敛。

## 2. 总体架构

```mermaid
flowchart TB
    subgraph Client["Go 客户端（桌面 / iOS / Android / Web）"]
        UI["ui：MyGo 视图<br/>书架 · 目录 · 笔记 · AI 面板"]
        Page["web：书页 WebView<br/>foliate-js · PDF.js · 桥接脚本"]
        Native["native：原生渲染<br/>go-pdfium 位图 · 自绘排版 · 墨水屏抖动"]
        Core["core / formats / anchors<br/>领域模型 · 解析 · 锚点"]
        Store[("store：SQLite<br/>业务表 · outbox · sync_state")]
        Sync["sync：同步引擎<br/>push · pull · 合并 · 加密"]
        AI["ai：LLM 客户端 · RAG<br/>本地索引与检索"]
        UI --> Core
        Page --> Core
        Native --> Core
        Core --> Store
        Core --> Sync
        Core --> AI
    end
    subgraph CF["Cloudflare"]
        Worker["Workers：Hono + TypeScript<br/>auth · sync · books"]
        D1[("D1：SQLite<br/>users · devices · ops · entities · books")]
        R2[("R2：书籍文件与封面")]
        DO["Durable Object（可选）<br/>实时推送"]
        Worker --> D1
        Worker --> R2
        Worker -.-> DO
    end
    Sync -- "HTTPS JSON" --> Worker
    AI -- "HTTPS SSE" --> LLM[("OpenAI 兼容 API<br/>DeepSeek · Kimi · Ollama · Claude")]
```

```mermaid
flowchart TB
    subgraph Client["Go 客户端（桌面 / iOS / Android / Web）"]
        UI["ui：MyGo 视图<br/>书架 · 目录 · 笔记 · AI 面板"]
        Page["web：书页 WebView<br/>foliate-js · PDF.js · 桥接脚本"]
        Native["native：原生渲染<br/>go-pdfium 位图 · 自绘排版 · 墨水屏抖动"]
        Core["core / formats / anchors<br/>领域模型 · 解析 · 锚点"]
        Store[("store：SQLite<br/>业务表 · outbox · sync_state")]
        Sync["sync：同步引擎<br/>push · pull · 合并 · 加密"]
        AI["ai：LLM 客户端 · RAG<br/>本地索引与检索"]
        UI --> Core
        Page --> Core
        Native --> Core
        Core --> Store
        Core --> Sync
        Core --> AI
    end

    subgraph CF["Cloudflare"]
        Worker["Workers：Hono + TypeScript<br/>auth · sync · books"]
        D1[("D1：SQLite<br/>users · devices · ops · entities · books")]
        R2[("R2：书籍文件与封面")]
        DO["Durable Object（可选）<br/>实时推送"]
        Worker --> D1
        Worker --> R2
        Worker -.-> DO
    end

    Sync -- "HTTPS JSON" --> Worker
    AI -- "HTTPS SSE" --> LLM[("OpenAI 兼容 API<br/>DeepSeek · Kimi · Ollama · Claude")]
```

客户端所有平台共用 `core` 以下的 Go 代码，只有 `ui` 层按平台写不同的布局。书页统一用系统 WebView 渲染，只有墨水屏和低内存场景走 `native` 路线。

## 3. 技术选型

| 模块 | 选型 | 许可证 | 选择理由 |
|---|---|---|---|
| 应用框架 | `github.com/egoist/mygo` | MIT | 原生 UI 加内嵌 WebView；跨段落选区；纯 Go 无 cgo；自带打包、签名、自动更新 |
| EPUB/MOBI/AZW3/FB2/CBZ 渲染 | foliate-js | MIT | 翻页、CFI、搜索、标注覆盖层、TOC 全部内置；PDF 适配器为实验性，PDF 单独处理 |
| PDF 渲染（Web） | PDF.js | Apache-2.0 | 文本层、选区、缩放成熟 |
| PDF 渲染（原生/墨水屏） | `github.com/klippa-app/go-pdfium`（webassembly 后端） | PDFium 为 BSD-3-Clause；绑定库见其仓库 | PDFium 编译为 WASM 内嵌在二进制中，无需 cgo，支持 amd64/arm64 编译器；比 cgo 慢约 2 倍，页面渲染可接受 |
| EPUB 解析（Go 侧） | `github.com/readium/go-toolkit` | BSD-3-Clause | 元数据、spine、manifest、目录解析 |
| XHTML 解析 | `golang.org/x/net/html` | BSD-3-Clause | 标准库维护的 HTML5 解析器 |
| 自绘排版（墨水屏原生路线） | `github.com/go-text/typesetting` + `github.com/rivo/uniseg` | Unlicense / MIT | HarfBuzz 的 Go 移植；Unicode 断行与字素切分 |
| SQLite | `modernc.org/sqlite` | BSD-3-Clause | 纯 Go，桌面、iOS、Android、ARM 墨水屏全部可编译 |
| 中文分词 | `github.com/go-ego/gse` | Apache-2.0 | 纯 Go，用于 FTS 预分词 |
| 全文检索 | SQLite FTS5 | SQLite | 与业务库同文件，事务一致 |
| 向量检索 | 暴力检索 → `github.com/coder/hnsw` | MIT | 单本书的块数通常几千以内，暴力检索足够；跨库再换 HNSW |
| LLM 客户端 | `github.com/openai/openai-go` | Apache-2.0 | 官方 SDK，支持流式、JSON Schema 结构化输出；兼容 DeepSeek、Kimi、Ollama |
| 加密 | `golang.org/x/crypto`（argon2、chacha20poly1305） | BSD-3-Clause | Argon2id 派生密钥，XChaCha20-Poly1305 加密载荷 |
| 后端运行时 | Cloudflare Workers + Hono + zod | MIT | 边缘部署；Workers 不支持 WASI，服务端用 TypeScript 是唯一低摩擦方案 |
| 服务端存储 | D1 + R2 | Cloudflare | D1 存同步日志与元数据，R2 存书籍文件 |
| 协议定义 | OpenAPI 3.1 + `oapi-codegen` | MIT | Go 客户端代码从协议生成，服务端用 zod 校验，两端类型一致 |

几个明确排除的选项：

- **Go 直接运行在 Cloudflare Workers 上**：Workers 不是 WASI 环境，`wasm32-wasip1` 模块会因 WASI 导入无法满足而实例化失败。TinyGo 加自定义 shim 可以勉强运行，但 Go 运行时内存模型与每请求隔离模型冲突，长期维护成本高。同步服务用 TypeScript 写，Go 客户端通过生成的代码共享协议。
- **MuPDF（`gen2brain/go-fitz` 等 cgo 绑定）**：AGPL-3.0，会让整个应用被迫开源，且无法上架 App Store。
- **cgo 版 PDFium**：会破坏“任意机器交叉编译”和移动端构建；WASM 后端速度足够渲染单页。

## 4. 仓库结构

```text
reader/
├── AGENTS.md                    # AI 编码助手的项目约定
├── CLAUDE.md                    # 同上（指向 AGENTS.md）
├── go.mod
├── mygo.config.ts               # MyGo 打包配置：签名、公证、更新
├── cmd/
│   └── reader/main.go           # 桌面入口；移动端由 MyGo 生成宿主
├── internal/
│   ├── core/                    # Book、Locator、Annotation、Note 等领域模型（不依赖 mygo/ui）
│   ├── formats/
│   │   ├── epub/                # readium 解析、章节抽取、文本归一化
│   │   ├── pdf/                 # go-pdfium 封装：页数、渲染、字符框
│   │   └── text/                # TXT/MD/HTML → 章节模型
│   ├── anchors/                 # 锚点解析、文本引用匹配、模糊兜底
│   ├── library/                 # 导入、哈希、元数据、封面、去重
│   ├── store/                   # SQLite 迁移、业务查询、outbox 写入
│   ├── sync/                    # 同步引擎、HLC、密封/解封
│   ├── api/                     # oapi-codegen 生成的客户端 + 手写 HTTP 封装
│   ├── ai/                      # LLM 客户端、分块、索引、RAG、提示词
│   ├── render/                  # WebView 协议、JS↔Go 桥接服务
│   ├── native/                  # 原生渲染：go-pdfium 位图、自绘分页
│   └── eink/                    # 抖动、灰度、刷新策略
├── ui/
│   ├── app.go                   # 窗口、菜单、快捷键、绑定注册
│   ├── shelf/                   # 书架（桌面网格 / 手机列表）
│   ├── reader/                  # 阅读视图（WebView / 原生）
│   ├── notes/                   # 标注与备注面板
│   └── chat/                    # AI 对话面板
├── web/                         # 书页前端（TypeScript + Vite）
│   ├── src/bridge.ts            # 选区、高亮、进度 → Go
│   └── src/foliate/             # foliate-js 适配层（submodule 引入，不改源码）
├── schema/
│   ├── openapi.yaml             # 同步与书库 API 协议
│   └── oapi-codegen.yaml
├── server/                      # Cloudflare Worker（独立 npm 包）
│   ├── wrangler.jsonc
│   ├── migrations/              # D1 迁移 SQL
│   ├── src/
│   │   ├── index.ts             # Hono 路由
│   │   ├── auth.ts              # 验证码、令牌、中间件
│   │   ├── sync.ts              # push / pull
│   │   ├── books.ts             # R2 上传下载
│   │   └── live.ts              # Durable Object（可选）
│   └── test/                    # vitest + workers pool
└── testdata/
    ├── epub/                    # 竖排、ruby、多语言、复杂 CSS 样本
    ├── pdf/                     # 中文、扫描版、加密、大页面
    └── golden/                  # 锚点解析的期望输出
```

## 5. 客户端分层与依赖规则

依赖只能向下：

```text
ui ───────────────┐
web(桥接服务) ──────┤
native ────────────┼──> core / formats / anchors ──> store ──> sync ──> api
eink ──────────────┘                              └──> ai
```

- `internal/core` 只定义领域模型和接口，不依赖 MyGo、SQLite 或 HTTP。它是整个项目最稳定的部分。
- `internal/store` 是唯一直接操作 SQLite 的包。所有写操作在同一个事务里同时写业务表和 `outbox`。
- `internal/sync` 只依赖 `store` 和 `api`，不知道 UI 的存在，可以在纯 `go test` 里做多设备收敛模拟。
- `ui` 与 `render` 之间的交互只通过 `core` 定义的服务接口，方便以后替换 UI 框架，或者给墨水屏设备写独立的 framebuffer 前端。

## 6. 阅读渲染

系统有两个渲染路线，共用同一套锚点、存储和同步逻辑。

### 6.1 WebView 渲染路线（桌面、手机、Web 默认）

书页区域放一个 MyGo `ui.WebView`，页面里运行 foliate-js（EPUB 族）或 PDF.js（PDF）。原生 UI 画在 WebView 上方，划词菜单、AI 面板、对话框都是原生组件。

**书籍资源供给。** Go 侧注册自定义协议（如 `book://<bookID>/<path>`），按需从本地文件或 R2 缓存读取 EPUB 内部资源并返回。这样不用解压落盘，打开大书也快。

**安全。** EPUB 内容是用户提供的 HTML，必须按不可信内容处理：

- WebView 页面使用 `PageOptions.Untrusted`。
- 页面设置严格 CSP：`default-src 'none'; img-src book: data:; style-src 'self' 'unsafe-inline'; font-src book:; script-src 'self'`。foliate-js 不支持 EPUB 内嵌脚本，必须屏蔽。
- 不允许外部网络请求。图片链接等外部资源全部拦截。

**桥接接口。** 书页通过 MyGo 生成的 TypeScript 客户端调用 Go。Go 侧绑定一个 `Reader` 服务：

```go
// internal/render/service.go
package render

import (
	"context"

	"github.com/egoist/mygo"
	"reader/internal/core"
)

// Locator 是阅读位置。EPUB 用 CFI，PDF 用页码 + 页内偏移。
type Locator struct {
	Kind    string  `json:"kind"`            // "epub" | "pdf"
	CFI     string  `json:"cfi,omitempty"`
	Page    int     `json:"page,omitempty"`  // 0-based
	X       float64 `json:"x,omitempty"`     // 归一化 0..1
	Y       float64 `json:"y,omitempty"`
	Percent float64 `json:"percent"`         // 全书进度 0..1
}

// Selection 是用户在书页里选中的文字。
type Selection struct {
	BookID string  `json:"bookId"`
	Text   string  `json:"text"`
	Anchor core.Anchor `json:"anchor"`       // 桥接脚本已经换算好的锚点
}

// Reader 是书页 WebView 调用的服务。
type Reader struct {
	lib   *library.Library
	store *store.Store
	sync  *sync.Engine
}

// Relocate 记录阅读进度。
func (r *Reader) Relocate(ctx context.Context, bookID string, loc Locator) error {
	return r.lib.SaveProgress(ctx, bookID, loc)
}

// Selected 在用户松开选区后调用，创建标注。
func (r *Reader) Selected(ctx context.Context, sel Selection, color string) (core.Annotation, error) {
	ann, err := r.lib.CreateAnnotation(ctx, sel.BookID, sel.Anchor, color)
	if err != nil {
		return core.Annotation{}, err
	}
	HighlightsChanged.Emit(mygo.CallerWindow(ctx), []core.Annotation{ann})
	r.sync.Kick()
	return ann, nil
}

// HighlightsChanged 通知书页重新绘制高亮。
var HighlightsChanged = mygo.NewEvent[[]core.Annotation]("highlights-changed")
```

**书页桥接脚本（TypeScript 示意）：**

```ts
// web/src/bridge.ts
import "./foliate/view.js";
import { CFI } from "./foliate/epubcfi.js";
import { Reader, events } from "./mygo"; // mygo generate 生成

const view = document.createElement("foliate-view");
document.body.append(view);

// Go 通过自定义协议提供书籍
await view.open(new URL(location.hash.slice(1), "book://").href);

view.addEventListener("create-overlayer", (e: any) => {
  e.detail.attach(makeOverlay(e.detail.doc));
});

view.addEventListener("load", (e: any) => {
  applyHighlights(e.detail.doc, highlights);
  // 选区事件在章节 iframe 的 document 上监听
  e.detail.doc.addEventListener("selectionchange", debounce(onSelect, 200));
});

view.addEventListener("relocate", (e: any) => {
  const { range, index, fraction } = e.detail;
  Reader.relocate(bookID, {
    kind: "epub",
    cfi: CFI.fromRange(range),
    percent: fraction * spineWeights[index],
  });
});

events.highlightsChanged.on((list) => {
  highlights = mergeById(highlights, list);
  redrawAll();
});

async function onSelect() {
  const sel = view.getSelection(); // foliate-js 提供跨 iframe 的选区换算
  if (!sel || sel.isCollapsed) return;
  const range = sel.getRangeAt(0);
  const text = range.toString();
  if (!text.trim()) return;
  const anchor = {
    kind: "epub",
    epub: {
      cfi: CFI.fromRange(range),
      spineIndex: view.lastLocation.index,
      quote: { exact: text, prefix: ctxBefore(range, 32), suffix: ctxAfter(range, 32) },
    },
  };
  nativeMenu.show(sel.boundingRect, anchor); // 原生划词菜单（由 Go 弹出）
}
```

**PDF 选区。** PDF.js 的选区落在文本层上。换算时用 `pageViewport.convertToPdfPoint(x, y)` 把屏幕坐标转成 PDF 页面坐标，再除以页面宽高归一化。每行选区一个矩形，存入锚点。

**原生浮层。** 划词菜单和 AI 回答面板用 MyGo 原生组件画在 WebView 上方。网页没处理的按键会冒泡到原生 UI，所以 `j/k` 翻章、`⌘K` 命令面板在书页里也能用。

### 6.2 原生渲染路线（墨水屏、低内存模式）

墨水屏和低内存场景不走 WebView，由 Go 自己渲染。

**PDF。** 用 go-pdfium 的 webassembly 后端把页面渲染成位图：

```go
// internal/formats/pdf/render.go
package pdf

import (
	"image"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
)

var instance pdfium.Pdfium

func Init() error {
	pool, err := webassembly.Init(webassembly.Config{
		MinIdle:  1,
		MaxIdle:  1,
		MaxTotal: 2, // 一个实例服务当前页，一个预渲染下一页
	})
	if err != nil {
		return err
	}
	instance, err = pool.GetInstance(30 * time.Second)
	return err
}

// RenderPage 渲染第 index 页（0-based），返回位图与清理函数。
func RenderPage(doc pdfium.Document, index, dpi int) (image.Image, func(), error) {
	res, err := instance.RenderPageInDPI(&requests.RenderPageInDPI{
		DPI: dpi,
		Page: requests.Page{ByIndex: &requests.PageByIndex{
			Document: doc,
			Index:    index,
		}},
	})
	if err != nil {
		return nil, nil, err
	}
	// WebAssembly 后端必须调用 Cleanup 释放 WASM 堆内存，用完后执行
	return res.Result.Image, res.Cleanup, nil
}
```

注意事项：

- WASM 后端比 cgo 慢约 2 倍，但单页渲染在几百毫秒内，配合前后页预渲染足够流畅。
- WASM 堆内存不会归还系统，长期运行的实例建议定期重建。
- `experimental/wago`（AOT 编译）更快，但仍为 beta，arm64 上曾有一个编译器 bug，2026 年 9 月才修复。第一版用 `webassembly`，wago 作为后续优化。

**PDF 选区。** 通过 go-pdfium 封装的 `FPDFText_*` 系列接口（加载文本页、取字符数、取每个字符的矩形）建立“字符索引 → 页面坐标”映射。选区就是字符区间，存成锚点时同时保存归一化矩形，显示时不需要再查文字。

**EPUB。** 用 `go-text/typesetting` 做文字整形（shaping），`uniseg` 做断行和字素切分，按章节排版并分页。第一版只支持 CSS 子集：字体、字号、粗细、斜体、对齐、首行缩进、段落间距、标题层级、行内粗斜体、图片、链接。复杂排版（浮动、表格）降级为线性排列。

**MyGo 原生文本组件。** 对于滚动模式，也可以直接用 MyGo 的 `ui.RichText` 和容器级 `ui.Column().Selectable()`：系统文字引擎负责中文排版，跨段落选区由 MyGo 原生提供，`SelectedTexts()` 返回每段的元素、文本和起止 rune 偏移，可以直接换算成锚点。分页模式则在原生排版上做测量和切页。

## 7. 书架与书籍导入

**导入流程：**

1. 用户拖入文件或选择目录。Go 侧按扩展名识别格式。
2. 计算 SHA-256。已存在相同哈希的书直接跳过（去重）。
3. 解析元数据：EPUB 用 readium 读 OPF；PDF 用 go-pdfium 读文档信息字典；MOBI/AZW3 读 EXTH 头（自写解析，或先经 foliate-js 读出元数据）。
4. 提取封面，生成三种尺寸的缩略图（书架网格、列表、最近阅读）。
5. 文件复制到书库目录，命名 `books/<sha256前两位>/<sha256>.<ext>`，写 SQLite，入 outbox。
6. 后台异步生成全文索引（文本抽取 + FTS5）。

**书架视图：**

- 桌面：MyGo 虚拟化 `Grid view`，支持封面/列表切换、排序（最近阅读、添加时间、作者、进度）、按标签或书架筛选、搜索。
- 手机：列表加封面缩略图，底部标签栏（书架、笔记、AI、统计）。
- 拖拽排序、标签、自定义书架都作为普通实体参与同步。

**格式转换：** MOBI/AZW3/FB2 不转换，直接用 foliate-js 渲染。TXT/Markdown/HTML 在导入时包装成最小 EPUB（一个 XHTML 章节），统一走 foliate-js。

## 8. 标注与备注

### 8.1 锚点模型

锚点必须能抵抗排版变化：改字号、换设备、换方向都不能丢。因此每个锚点同时保存“精确定位”和“文本引用兜底”两层信息。

```go
// internal/core/anchor.go
package core

// Anchor 指向书中一段文字。
type Anchor struct {
	Kind string      `json:"kind"` // "epub" | "pdf"
	EPUB *EPUBAnchor `json:"epub,omitempty"`
	PDF  *PDFAnchor  `json:"pdf,omitempty"`
}

type EPUBAnchor struct {
	CFI        string   `json:"cfi"`                  // range CFI
	SpineIndex int      `json:"spine"`                // 章节序号
	Quote      QuoteSel `json:"quote"`                // 文本引用兜底
}

type PDFAnchor struct {
	Page      int        `json:"page"`                // 0-based
	Rects     []NormRect `json:"rects"`               // 每行一个矩形，相对页面框归一化
	CharStart int        `json:"charStart"`           // PDFium 字符区间，用于重新定位
	CharEnd   int        `json:"charEnd"`
	Quote     QuoteSel   `json:"quote"`
}

type NormRect struct{ X, Y, W, H float64 }

// QuoteSel 是 W3C Web Annotation 标准的 TextQuoteSelector。
type QuoteSel struct {
	Exact  string `json:"exact"`
	Prefix string `json:"prefix"` // 前 32 个字符
	Suffix string `json:"suffix"` // 后 32 个字符
}
```

### 8.2 锚点解析算法

EPUB 锚点定位分三步，前一步失败才走下一步：

1. 用 CFI 直接解析出 DOM Range，校验 `range.toString()` 与 `Quote.Exact` 一致（空白归一化后比较）。
2. 在该章节文本里搜索 `Prefix + Exact + Suffix`。先精确匹配，再做空白归一化和全半角归一化后的匹配。
3. 仍未命中时，在全章节范围内做子串搜索，取相似度最高且唯一的位置（Levenshtein 比值 ≥ 0.85，且第二名明显落后）。命中多个相同文本时取离 CFI 推算位置最近的一个。

PDF 锚点：先用 `Page + CharStart/CharEnd` 在 PDFium 文本页里重新取字符框；文本与 `Quote.Exact` 不一致时退回到在页面文本里搜索引用，命中后重新计算矩形。

锚点解析结果（失败时）不能丢数据：标注保留在“未定位”列表里，用户可以手动重新锚定。

### 8.3 标注类型

| 类型 | 说明 | 同步规则 |
|---|---|---|
| 高亮 | 一段文字 + 颜色（黄/绿/蓝/粉） | 位置创建后不可变 |
| 备注 | 依附于高亮的注释文字 | 文字 LWW |
| 独立笔记 | 不依附位置的读书笔记（可带页码引用） | 文字 LWW，保留历史版本 |
| 书签 | 单个位置点 | upsert/delete LWW |
| AI 标注 | AI 生成的要点、术语、摘要 | 与高亮相同；带 `source: "ai"` 标记，可一键隐藏 |

### 8.4 导出

- Markdown（默认）：按章节分组，每条标注输出引用原文、备注、位置链接、创建时间。链接用自定义 URI（`reader://open?book=<id>&cfi=<cfi>`），装上应用后点击可跳转。
- CSV、JSON：给 Obsidian Dataview、Notion 导入用。
- 复制到剪贴板：高亮文字加备注，纯文本或 HTML。

## 9. AI 阅读

### 9.1 服务配置

- 支持任意 OpenAI 兼容端点：OpenAI、DeepSeek、Kimi、Moonshot、Ollama 本地。每个用户可配置多个“模型配置”，区分用途：对话模型、摘要模型、嵌入模型。
- API Key 存在系统密钥存储（MyGo secrets 接口，桌面走钥匙串，移动端走 Keychain/Keystore）。
- 所有请求直连用户配置的端点，不经我们的服务器。

### 9.2 流式问答

原生 UI 直接调用 `ai.Service.Ask`，通过回调把 token 追加到 signal；书页 WebView 侧通过 `mygo.Channel` 流式接收。AI 面板用 MyGo 的 Markdown 组件渲染，支持流式输出。

```go
// internal/ai/chat.go
type Token struct {
	Text string `json:"text"`
	Done bool   `json:"done,omitempty"`
}

// Ask 向模型提问，tokens 每收到一段输出调用一次。
func (s *Service) Ask(ctx context.Context, req AskRequest, tokens func(Token) error) error {
	msgs := s.buildMessages(ctx, req) // 系统提示 + 检索到的上下文 + 对话历史
	stream := s.client.Chat.Completions.NewStreaming(ctx, msgs)
	defer stream.Close()
	for stream.Next() {
		chunk := stream.Current()
		if len(chunk.Choices) == 0 {
			continue
		}
		if d := chunk.Choices[0].Delta.Content; d != "" {
			if err := tokens(Token{Text: d}); err != nil {
				return err
			}
		}
	}
	return stream.Err()
}
```

### 9.3 RAG 管线

| 阶段 | 做法 |
|---|---|
| 分块 | EPUB 按章节切，章节过长按段落再切，每块 600–900 个中文字，保留标题路径；PDF 按文本层段落切，附带页码 |
| 关键词召回 | 中文用 gse 分词后写入 FTS5，BM25 排序，取前 20 块 |
| 语义召回 | 调用嵌入模型（默认 `text-embedding-3-small` 或用户配置的模型），向量存 SQLite BLOB，暴力余弦检索取前 20 块 |
| 融合 | RRF（Reciprocal Rank Fusion）合并，取前 8 块 |
| 生成 | 上下文加问题交给对话模型，要求输出 JSON：`{answer, citations: [{chunk_id, quote}]}` |
| 回链 | `chunk_id` 映射回锚点，回答里的引用做成可点击跳转 |

嵌入向量可以不入同步，每台设备在后台自行生成（首次打开书时）。开启端到端加密时，所有索引和检索都在本地完成。

### 9.4 提示词要点

- 系统提示写明书的标题、作者、当前所在章节，回答优先基于给定上下文，引用时给出原文片段。
- 划词问答附带“所在段落 + 前后各一段”作为上下文，问题默认是“这段话什么意思 / 帮我解释 / 翻译”。
- 章节摘要用 JSON Schema 结构化输出：`{summary, key_points[], terms[{term, def}], questions[]}`，`key_points` 回链成 AI 标注。
- 流式回答期间允许用户继续翻页；上下文在提问那一刻固定。

## 10. 本地数据库

```sql
-- internal/store/migrations/0001_init.sql（客户端）

CREATE TABLE books (
  id         TEXT PRIMARY KEY,          -- ULID
  hash       TEXT NOT NULL UNIQUE,      -- 文件 SHA-256
  format     TEXT NOT NULL,             -- epub | pdf | mobi | azw3 | fb2 | txt | ...
  path       TEXT NOT NULL,             -- 相对书库根目录
  size       INTEGER NOT NULL,
  title      TEXT, author TEXT,
  lang       TEXT,
  meta_json  TEXT,                      -- 完整元数据
  cover_path TEXT,
  added_at   INTEGER NOT NULL,
  hlc        TEXT NOT NULL,
  deleted    INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE reading_state (
  book_id    TEXT PRIMARY KEY REFERENCES books(id),
  locator    TEXT NOT NULL,             -- Locator JSON
  percent    REAL NOT NULL,
  hlc        TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE annotations (
  id         TEXT PRIMARY KEY,          -- ULID
  book_id    TEXT NOT NULL REFERENCES books(id),
  kind       TEXT NOT NULL,             -- highlight | bookmark
  anchor     TEXT NOT NULL,             -- Anchor JSON
  quote      TEXT NOT NULL,             -- 冗余存原文，方便导出与未定位展示
  color      TEXT,
  note       TEXT,                      -- 备注
  tags       TEXT,                      -- JSON 数组
  source     TEXT NOT NULL DEFAULT 'user',
  hlc        TEXT NOT NULL,
  deleted    INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_ann_book ON annotations(book_id, deleted);

CREATE TABLE notes (                    -- 独立读书笔记
  id TEXT PRIMARY KEY, book_id TEXT, title TEXT, body TEXT,
  hlc TEXT NOT NULL, deleted INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL
);

CREATE TABLE note_revisions (           -- 笔记历史版本
  note_id TEXT NOT NULL, hlc TEXT NOT NULL, body TEXT NOT NULL,
  PRIMARY KEY (note_id, hlc)
);

CREATE TABLE conversations (
  id TEXT PRIMARY KEY, book_id TEXT, title TEXT,
  created_at INTEGER NOT NULL, deleted INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE messages (                 -- 对话消息，追加即合并
  id TEXT PRIMARY KEY, conv_id TEXT NOT NULL,
  role TEXT NOT NULL, content TEXT NOT NULL,
  citations TEXT, created_at INTEGER NOT NULL
);

CREATE TABLE outbox (                   -- 待推送的操作日志
  seq        INTEGER PRIMARY KEY AUTOINCREMENT,
  op_id      TEXT NOT NULL UNIQUE,
  entity     TEXT NOT NULL,
  entity_id  TEXT NOT NULL,
  hlc        TEXT NOT NULL,
  kind       TEXT NOT NULL,             -- upsert | delete
  payload    TEXT NOT NULL,             -- 明文 JSON；推送前密封
  created_at INTEGER NOT NULL
);

CREATE TABLE sync_state (k TEXT PRIMARY KEY, v TEXT NOT NULL);
-- device_id、last_seq、last_sync_at、account_id

CREATE VIRTUAL TABLE book_fts USING fts5(
  book_id UNINDEXED, chunk_id UNINDEXED, text, title_path,
  tokenize = 'unicode61'
);
```

所有业务写操作都必须在一个事务里完成：写业务表、写 `outbox`、更新 `hlc`。不经过 `outbox` 的写入会在下次全量校验时被发现。

## 11. 同步设计

### 11.1 设计原则

- **本地优先。** 所有操作先写本地 SQLite 并立即可见，同步是后台行为。
- **幂等。** 每条操作有全局唯一 `op_id`，服务端按 `op_id` 去重，网络重试不会产生重复数据。
- **因果有序。** 用混合逻辑时钟（HLC）给操作排序，离线期间的多端修改也能判断先后。
- **无删除丢失。** 删除是墓碑，保留足够长时间，避免离线的老设备“复活”已删除数据。
- **服务端不解析内容。** 同步载荷在客户端密封，服务端只比较 HLC。

为什么不用 CRDT：阅读器的数据是“每个用户自己的记录”，没有多人同时编辑同一段文字的需求。按实体取 HLC 最大者（LWW）已足够，实现和调试成本远低于 CRDT。以后需要协作笔记时，可以对 `notes.body` 单独引入 Yjs/Automerge 作为文本层 CRDT。

### 11.2 操作日志与 HLC

```go
// internal/sync/hlc.go
package sync

import (
	"fmt"
	"time"
)

// HLC 是混合逻辑时钟：物理毫秒 + 逻辑计数。
// 序列化为零填充十六进制字符串，字符串字典序即时间序，服务端可直接比较。
type HLC struct {
	Physical int64  `json:"p"`
	Logical  uint32 `json:"c"`
}

func (h HLC) String() string { return fmt.Sprintf("%016x-%08x", h.Physical, h.Logical) }

type Clock struct {
	last HLC
	dev  string // 设备 ID，用于同一 HLC 的决胜
}

// Now 生成本地事件的时间戳。
func (c *Clock) Now() HLC {
	phys := time.Now().UnixMilli()
	if phys > c.last.Physical {
		c.last = HLC{Physical: phys}
	} else {
		c.last.Logical++
	}
	return c.last
}

// Observe 吸收远端时间戳，保证本地新时间戳晚于已见的所有事件。
func (c *Clock) Observe(remote HLC) {
	phys := time.Now().UnixMilli()
	switch {
	case phys > c.last.Physical && phys > remote.Physical:
		c.last = HLC{Physical: phys}
	case remote.Physical > c.last.Physical:
		c.last = HLC{Physical: remote.Physical, Logical: remote.Logical + 1}
	case remote.Physical == c.last.Physical && remote.Logical >= c.last.Logical:
		c.last.Logical = remote.Logical + 1
	default:
		c.last.Logical++
	}
}
```

HLC 字符串附带设备 ID 作为决胜键：`hlc + "@" + deviceID`。服务端比较时按字符串比较即可。

### 11.3 HTTP 协议

```yaml
# schema/openapi.yaml（节选）
openapi: 3.1.0
info: { title: Reader Sync API, version: 1.0.0 }
servers:
  - url: https://sync.example.com/v1
security:
  - bearer: []
paths:
  /sync/push:
    post:
      summary: 推送本地操作
      requestBody:
        content:
          application/json:
            schema:
              type: object
              required: [device_id, ops]
              properties:
                device_id: { type: string }
                ops:
                  type: array
                  maxItems: 500
                  items: { $ref: '#/components/schemas/WireOp' }
      responses:
        '200':
          description: 已处理
          content:
            application/json:
              schema:
                type: object
                properties:
                  cursor:    { type: integer, description: 本批之前的服务端游标 }
                  next_seq:  { type: integer }
                  accepted:  { type: integer }
                  conflicts: { type: array, items: { $ref: '#/components/schemas/WireOp' } }
  /sync/pull:
    get:
      summary: 拉取增量
      parameters:
        - { name: since, in: query, schema: { type: integer } }
        - { name: limit, in: query, schema: { type: integer, maximum: 1000 } }
      responses:
        '200':
          content:
            application/json:
              schema:
                type: object
                properties:
                  ops:      { type: array, items: { $ref: '#/components/schemas/SeqWireOp' } }
                  next_seq: { type: integer }
                  has_more: { type: boolean }
  /books/{hash}:
    put:
      summary: 上传书籍文件（流式写入 R2）
      requestBody:
        content: { application/octet-stream: {} }
      responses: { '201': { description: 已存储 } }
    get:
      summary: 下载书籍文件（支持 Range）
      responses: { '200': { description: 文件内容 } }
components:
  securitySchemes:
    bearer: { type: http, scheme: bearer }
  schemas:
    Envelope:
      type: object
      required: [v, n, c]
      properties:
        v: { type: integer }                     # 加密版本
        n: { type: string }                      # base64 nonce
        c: { type: string }                      # base64 密文
    WireOp:
      type: object
      required: [op_id, device_id, entity, entity_id, hlc, kind, payload]
      properties:
        op_id:     { type: string }
        device_id: { type: string }
        entity:    { type: string, enum: [book, progress, annotation, note, conversation, message, shelf, tag, setting] }
        entity_id: { type: string }
        hlc:       { type: string, pattern: '^[0-9a-f]{24}@[0-9A-Z]{26}$' }
        kind:      { type: string, enum: [upsert, delete] }
        payload:   { $ref: '#/components/schemas/Envelope' }
    SeqWireOp:
      allOf:
        - $ref: '#/components/schemas/WireOp'
        - { type: object, properties: { seq: { type: integer } } }
```

游标的语义：服务端为每个用户的每条操作分配全局递增 `seq`。客户端 `push` 后把本地游标设为返回的 `cursor`（批次开始前的值），而不是 `next_seq`。这样下一次 `pull` 会把自己刚推送的操作也拉一遍，重复应用是幂等的；同时不会漏掉其他设备在批次期间产生的操作。

### 11.4 合并规则

| 实体 | 合并规则 | 说明 |
|---|---|---|
| book（元数据） | LWW | 标题、作者、标签；文件本身按哈希去重 |
| progress | LWW | 取最大 HLC；同 HLC 时取 `percent` 更大者 |
| annotation | 位置字段创建后忽略后续修改；`note`、`color`、`tags`、`deleted` 按 LWW | 位置不可变，避免两端修改选区后锚点互相覆盖 |
| note | `body` LWW，旧版本写入 `note_revisions` | 冲突的输家版本保留，可在“历史”里查看恢复 |
| bookmark | upsert/delete LWW | 墓碑保留 180 天 |
| conversation / message | 消息为独立实体，按 ID 追加合并 | 天然无冲突；对话标题 LWW |
| shelf / tag | 集合成员操作 LWW + 墓碑 | 添加和移除都是独立实体 |
| setting | 按 key LWW | 界面主题、阅读字体等 |

服务端在 `push` 时把输家的当前赢家回传给客户端（`conflicts`），客户端直接覆盖本地。输家版本不丢失：它已经写进了服务端 `ops` 日志，可以用于“历史版本”功能。

### 11.5 客户端同步引擎

```go
// internal/sync/engine.go
package sync

import (
	"context"
	"errors"
	"net/http"
	"time"
)

type Engine struct {
	store  *store.Store
	api    *api.Client // oapi-codegen 生成
	key    *Key        // 端到端加密密钥（可为 nil，表示明文）
	device string
	kick   chan struct{}
}

// Run 在后台运行同步循环。
func (e *Engine) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.kick:
		case <-ticker.C:
		}
		if err := e.Sync(ctx); err != nil {
			time.Sleep(backoff(err)) // 429/5xx 指数退避，4xx 不重试并上报告警
		}
	}
}

// Kick 在本地写入后调用（防抖 2 秒）。
func (e *Engine) Kick() { select { case e.kick <- struct{}{}: default: } }

// Sync 执行一轮 push + pull。
func (e *Engine) Sync(ctx context.Context) error {
	// 1. push：按 seq 顺序取 outbox，密封后分批发送
	for {
		ops, err := e.store.Outbox(ctx, 500)
		if err != nil {
			return err
		}
		if len(ops) == 0 {
			break
		}
		wire, err := e.seal(ops)
		if err != nil {
			return err
		}
		resp, err := e.api.Push(ctx, api.PushRequest{DeviceID: e.device, Ops: wire})
		if err != nil {
			return err
		}
		if err := e.store.FinishPush(ctx, len(ops), resp.Cursor, resp.Conflicts, e.key); err != nil {
			return err
		}
	}

	// 2. pull：从游标开始拉增量，直到 has_more 为 false
	for {
		since, _ := e.store.Cursor(ctx)
		resp, err := e.api.Pull(ctx, since, 500)
		if err != nil {
			return err
		}
		plain, err := e.open(resp.Ops)
		if err != nil {
			return err
		}
		if err := e.store.ApplyRemote(ctx, resp.Ops, plain, resp.NextSeq); err != nil {
			return err
		}
		if !resp.HasMore {
			break
		}
	}
	return e.store.MarkSynced(ctx, time.Now())
}

func backoff(err error) time.Duration {
	var herr *api.HTTPError
	if errors.As(err, &herr) && herr.Status < 500 && herr.Status != http.StatusTooManyRequests {
		return time.Hour // 不重试，等下一轮手动或定时同步
	}
	return time.Minute
}
```

**ApplyRemote 的事务边界：** 解密 → 对每条 op 计算合并结果 → 更新业务表、`entities` 镜像（客户端也保留一份当前 HLC 表，用于本地修改时判断是否需要覆盖）→ 更新 `last_seq`，全部在同一个 SQLite 事务内完成。中途失败则整体回滚，下次从头再拉。

**触发时机：**

| 时机 | 说明 |
|---|---|
| 应用启动 | 加载完 UI 后异步执行 |
| 本地写入后 | `Kick()`，防抖 2 秒 |
| 回到前台 | 移动端尤其重要 |
| 网络恢复 | 监听网络状态变化 |
| 定时 | 每 5 分钟 |
| 手动 | 设置页“立即同步”按钮，显示状态与错误 |

### 11.6 书籍文件同步

书籍文件不走操作日志，按内容寻址：

1. 导入时计算 SHA-256 作为书籍的全局 ID。
2. 开启“同步书籍文件”后，`PUT /v1/books/<hash>` 流式上传到 R2，Worker 端用 R2 的 `sha256` 校验选项核对内容。
3. 其他设备同步到 `book` 实体后，发现本地没有该哈希，在书架上显示为“云端书籍”，点开时下载并校验哈希。
4. 上传有配额：每个用户默认 5 GB，超出时只同步元数据、标注和进度，文件不同步。

文件不参与端到端加密（体积大、流式加密复杂）。R2 桶为私有桶，只能通过带鉴权的 Worker 访问。需要更高隐私的用户可以选择关闭文件同步，只同步标注。

### 11.7 端到端加密

开启端到端加密后，服务端只看到 HLC、实体类型和密文。

**密钥层级：**

```mermaid
flowchart LR
    P["用户口令"] --> KDF["Argon2id<br/>t=3, m=64MiB, p=2, 随机盐"]
    KDF --> KEK["KEK（密钥加密密钥）"]
    MK["主密钥 K<br/>32 字节随机生成"] --> WRAP["XChaCha20-Poly1305"]
    KEK --> WRAP
    WRAP --> WK["wrapped_K<br/>存到服务器"]
    MK --> OP["每条操作的载荷<br/>XChaCha20-Poly1305<br/>AAD = op_id"]
```

**流程：**

1. 首次开启时生成随机主密钥 K，用口令派生的 KEK 包裹后上传 `wrapped_K`。服务器只存包裹结果和 KDF 参数（盐、迭代参数）。
2. 新设备登录后输入口令，下载 `wrapped_K` 并解开，得到 K。K 本身只存在设备本地密钥存储里。
3. 每条 op 的 `payload` 加密：nonce 24 字节随机，AAD 为 `op_id`，密文和 nonce 放进 Envelope。
4. 服务器保存 `sync_key_check = HMAC(K, "check")` 的前 8 字节，用于新设备校验口令是否正确，不需要尝试解密。
5. 口令丢失即数据无法恢复，UI 必须明确提示用户备份恢复码。

```go
// internal/sync/crypto.go
package sync

import (
	"crypto/cipher"
	"crypto/rand"

	"golang.org/x/crypto/chacha20poly1305"
)

type Key struct{ aead cipher.AEAD }

func NewKey(master []byte) (*Key, error) {
	aead, err := chacha20poly1305.NewX(master)
	return &Key{aead: aead}, err
}

func (k *Key) Seal(aad, plain []byte) (Envelope, error) {
	nonce := make([]byte, chacha20poly1305.NonceSizeX)
	if _, err := rand.Read(nonce); err != nil {
		return Envelope{}, err
	}
	return Envelope{V: 1, N: nonce, C: k.aead.Seal(nil, nonce, plain, aad)}, nil
}

func (k *Key) Open(env Envelope, aad []byte) ([]byte, error) {
	return k.aead.Open(nil, env.N, env.C, aad)
}
```

### 11.8 实时推送（可选）

需要“一台设备改了，另一台几秒内看到”时，加一个按用户划分的 Durable Object `LiveHub`。客户端同步完成后通过 WebSocket 连上自己的 hub；服务端处理 `push` 后调用 `hub.broadcast(userID, seq)`。其他设备收到 `{"seq": N}` 后调用 `Kick()` 拉取增量。第一版不做，定时同步加前台同步已满足个人使用。

## 12. Cloudflare 后端

### 12.1 资源规划

| 资源 | 用途 | 说明 |
|---|---|---|
| Workers（Hono） | 全部 HTTP API | 单区域逻辑，D1 读写与 R2 存取 |
| D1 | 用户、设备、会话、验证码、操作日志、当前状态、书籍元数据 | 单个数据库；单用户量小，个人或小团队够用 |
| R2 | 书籍文件、封面 | 私有桶，只经 Worker 访问 |
| Durable Objects | `LiveHub` 实时推送 | 可选项，按用户分片 |
| Rate Limiting 绑定 | 登录、push、上传限流 | 原生限流绑定，无需额外表 |
| Cron Triggers | 每日清理过期会话、验证码、旧墓碑 | 保留期见 11.4 |

### 12.2 D1 迁移

```sql
-- server/migrations/0001_init.sql
CREATE TABLE users (
  id              TEXT PRIMARY KEY,          -- ULID
  email           TEXT NOT NULL UNIQUE,
  created_at      INTEGER NOT NULL,
  quota_bytes     INTEGER NOT NULL DEFAULT 5368709120,
  e2ee            INTEGER NOT NULL DEFAULT 0,
  kdf_salt        TEXT,                      -- Argon2id 盐（base64）
  wrapped_key     TEXT,                      -- 包裹后的主密钥
  key_check       TEXT                       -- HMAC 校验值
);

CREATE TABLE devices (
  id           TEXT PRIMARY KEY,             -- 客户端生成 ULID
  user_id      TEXT NOT NULL REFERENCES users(id),
  name         TEXT NOT NULL,
  platform     TEXT NOT NULL,                -- macos | windows | linux | ios | android | web | eink
  last_seq     INTEGER NOT NULL DEFAULT 0,
  last_seen_at INTEGER NOT NULL,
  revoked      INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_devices_user ON devices(user_id);

CREATE TABLE auth_codes (
  email      TEXT NOT NULL,
  code_hash  TEXT NOT NULL,                  -- SHA-256(code + email)
  expires_at INTEGER NOT NULL,
  attempts   INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (email, code_hash)
);

CREATE TABLE sessions (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL,
  device_id    TEXT NOT NULL,
  refresh_hash TEXT NOT NULL,                -- SHA-256(refresh token)
  expires_at   INTEGER NOT NULL,
  revoked      INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_sessions_refresh ON sessions(refresh_hash);

CREATE TABLE sync_seqs (
  user_id TEXT PRIMARY KEY,
  seq     INTEGER NOT NULL
);

CREATE TABLE ops (
  user_id     TEXT NOT NULL,
  seq         INTEGER NOT NULL,
  op_id       TEXT NOT NULL,
  device_id   TEXT NOT NULL,
  entity_type TEXT NOT NULL,
  entity_id   TEXT NOT NULL,
  hlc         TEXT NOT NULL,                 -- "hex24@deviceULID"
  kind        TEXT NOT NULL,                 -- upsert | delete
  payload     TEXT NOT NULL,                 -- Envelope JSON
  created_at  INTEGER NOT NULL,
  PRIMARY KEY (user_id, seq),
  UNIQUE (user_id, op_id)
);

CREATE TABLE entities (
  user_id     TEXT NOT NULL,
  entity_type TEXT NOT NULL,
  entity_id   TEXT NOT NULL,
  hlc         TEXT NOT NULL,
  deleted     INTEGER NOT NULL,
  payload     TEXT NOT NULL,
  updated_at  INTEGER NOT NULL,
  PRIMARY KEY (user_id, entity_type, entity_id)
);

CREATE TABLE books (
  user_id    TEXT NOT NULL,
  hash       TEXT NOT NULL,
  size       INTEGER NOT NULL,
  format     TEXT NOT NULL,
  r2_key     TEXT NOT NULL,
  payload    TEXT,                           -- 加密的元数据（E2EE 时必填）
  deleted    INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (user_id, hash)
);
```

### 12.3 鉴权

**登录流程：**

1. `POST /v1/auth/code {email}`：生成 6 位验证码，存哈希，有效期 10 分钟，最多尝试 5 次。通过邮件服务（Resend、MailChannels 等）发送。
2. `POST /v1/auth/verify {email, code, device: {id, name, platform}}`：校验后创建设备与会话，返回 `access_token`（30 分钟）和 `refresh_token`（30 天）。
3. 之后每个请求带 `Authorization: Bearer <access_token>`。Worker 中间件把 token 哈希后在 `sessions` 表查用户和设备。
4. 访问令牌过期时用 `POST /v1/auth/refresh` 换新令牌，旧的刷新令牌立即失效（轮换）。检测到已失效的刷新令牌被重复使用时，吊销整个设备。

**为什么不用 JWT：** 不透明令牌加 D1 查询实现简单，吊销即时生效，不需要管理签名密钥。每次请求多一次 D1 点查，在个人规模下可以忽略。

### 12.4 Worker 代码

```ts
// server/src/index.ts
import { Hono } from "hono";
import { z } from "zod";
import { zValidator } from "@hono/zod-validator";
import { authRoutes } from "./auth";
import { syncRoutes } from "./sync";
import { bookRoutes } from "./books";

export type Env = {
  DB: D1Database;
  BUCKET: R2Bucket;
  RATE: RateLimit;
  RESEND_API_KEY: string;
  LIVE?: DurableObjectNamespace;
};

export interface Vars {
  user: { id: string; deviceId: string };
}

const app = new Hono<{ Bindings: Env; Variables: Vars }>();

app.route("/v1/auth", authRoutes);

const authed = new Hono<{ Bindings: Env; Variables: Vars }>();
authed.use("*", requireAuth);
authed.route("/sync", syncRoutes);
authed.route("/books", bookRoutes);
app.route("/v1", authed);

app.get("/healthz", (c) => c.json({ ok: true }));

export default app;
```

```ts
// server/src/sync.ts
import { Hono } from "hono";
import { z } from "zod";
import { zValidator } from "@hono/zod-validator";
import type { Env, Vars } from "./index";

const Envelope = z.object({
  v: z.literal(1),
  n: z.string().max(64),
  c: z.string().max(64 * 1024),
});

const WireOp = z.object({
  op_id: z.string().min(20).max(40),
  device_id: z.string().min(20).max(40),
  entity: z.enum([
    "book", "progress", "annotation", "note",
    "conversation", "message", "shelf", "tag", "setting",
  ]),
  entity_id: z.string().min(20).max(40),
  hlc: z.string().regex(/^[0-9a-f]{24}@[0-9A-Z]{26}$/),
  kind: z.enum(["upsert", "delete"]),
  payload: Envelope,
});

const PushBody = z.object({
  device_id: z.string().min(20).max(40),
  ops: z.array(WireOp).min(1).max(500),
});

export const syncRoutes = new Hono<{ Bindings: Env; Variables: Vars }>();

syncRoutes.post("/push", zValidator("json", PushBody), async (c) => {
  const { user } = c.get("user");
  const body = c.req.valid("json");
  const db = c.env.DB;

  if ((await c.env.RATE.limit({ key: `push:${user.id}` })).success === false) {
    return c.json({ error: "rate_limited" }, 429);
  }

  const dev = await db
    .prepare("SELECT revoked FROM devices WHERE id = ? AND user_id = ?")
    .bind(body.device_id, user.id)
    .first<{ revoked: number }>();
  if (!dev || dev.revoked) return c.json({ error: "device_revoked" }, 403);

  const row = await db
    .prepare("SELECT seq FROM sync_seqs WHERE user_id = ?")
    .bind(user.id)
    .first<{ seq: number }>();
  let seq = row?.seq ?? 0;
  const cursor = seq; // 本批之前的游标
  const conflicts: unknown[] = [];
  let accepted = 0;
  const now = Date.now();

  // D1 对单库的写操作是串行的；中途失败时客户端重试，按 op_id 去重后收敛
  for (const op of body.ops) {
    const dup = await db
      .prepare("SELECT 1 FROM ops WHERE user_id = ? AND op_id = ?")
      .bind(user.id, op.op_id)
      .first();
    if (dup) continue;

    seq += 1;
    await db
      .prepare(
        `INSERT INTO ops (user_id, seq, op_id, device_id, entity_type, entity_id, hlc, kind, payload, created_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
      )
      .bind(user.id, seq, op.op_id, op.device_id, op.entity, op.entity_id,
            op.hlc, op.kind, JSON.stringify(op.payload), now)
      .run();

    const cur = await db
      .prepare(
        "SELECT hlc, payload FROM entities WHERE user_id = ? AND entity_type = ? AND entity_id = ?",
      )
      .bind(user.id, op.entity, op.entity_id)
      .first<{ hlc: string; payload: string }>();

    if (!cur || op.hlc > cur.hlc) {
      await db
        .prepare(
          `INSERT INTO entities (user_id, entity_type, entity_id, hlc, deleted, payload, updated_at)
           VALUES (?, ?, ?, ?, ?, ?, ?)
           ON CONFLICT(user_id, entity_type, entity_id)
           DO UPDATE SET hlc = excluded.hlc, deleted = excluded.deleted,
                         payload = excluded.payload, updated_at = excluded.updated_at`,
        )
        .bind(user.id, op.entity, op.entity_id, op.hlc,
              op.kind === "delete" ? 1 : 0, JSON.stringify(op.payload), now)
        .run();
    } else {
      conflicts.push({ ...op, hlc: cur.hlc, payload: JSON.parse(cur.payload) });
    }
    accepted += 1;
  }

  await db
    .prepare(
      "INSERT INTO sync_seqs (user_id, seq) VALUES (?, ?) ON CONFLICT(user_id) DO UPDATE SET seq = excluded.seq",
    )
    .bind(user.id, seq)
    .run();

  await db
    .prepare("UPDATE devices SET last_seq = MAX(last_seq, ?), last_seen_at = ? WHERE id = ?")
    .bind(seq, now, body.device_id)
    .run();

  if (c.env.LIVE) {
    const hub = c.env.LIVE.get(c.env.LIVE.idFromName(user.id));
    c.executionCtx.waitUntil(hub.fetch("https://hub/notify", {
      method: "POST",
      body: JSON.stringify({ seq }),
    }));
  }

  return c.json({ cursor, next_seq: seq, accepted, conflicts });
});

syncRoutes.get("/pull", async (c) => {
  const { user } = c.get("user");
  const since = Math.max(0, Number(c.req.query("since") ?? 0) || 0);
  const limit = Math.min(1000, Number(c.req.query("limit") ?? 500) || 500);

  const { results } = await c.env.DB
    .prepare(
      `SELECT seq, op_id, device_id, entity_type, entity_id, hlc, kind, payload
         FROM ops WHERE user_id = ? AND seq > ? ORDER BY seq LIMIT ?`,
    )
    .bind(user.id, since, limit)
    .all<{ seq: number; payload: string; entity_type: string; [k: string]: unknown }>();

  const ops = results.map((r) => ({ ...r, entity: r.entity_type, payload: JSON.parse(r.payload) }));
  const next = results.length ? results[results.length - 1].seq : since;
  return c.json({ ops, next_seq: next, has_more: results.length === limit });
});
```

```ts
// server/src/books.ts
import { Hono } from "hono";
import type { Env, Vars } from "./index";

const MAX_BOOK_BYTES = 200 * 1024 * 1024;

export const bookRoutes = new Hono<{ Bindings: Env; Variables: Vars }>();

bookRoutes.put("/:hash", async (c) => {
  const { user } = c.get("user");
  const hash = c.req.param("hash");
  if (!/^[0-9a-f]{64}$/.test(hash)) return c.json({ error: "bad_hash" }, 400);

  const size = Number(c.req.header("content-length") ?? "0");
  if (size <= 0 || size > MAX_BOOK_BYTES) return c.json({ error: "bad_size" }, 413);

  const key = `books/${user.id}/${hash}`;
  const existing = await c.env.BUCKET.head(key);
  if (existing) return c.json({ ok: true, dedup: true }, 200);

  await c.env.BUCKET.put(key, c.req.raw.body, {
    httpMetadata: { contentType: "application/octet-stream" },
    sha256: hash, // R2 校验内容，哈希不匹配则写入失败
  });
  return c.json({ ok: true }, 201);
});

bookRoutes.get("/:hash", async (c) => {
  const { user } = c.get("user");
  const key = `books/${user.id}/${c.req.param("hash")}`;
  const obj = await c.env.BUCKET.get(key, { range: c.req.raw.headers });
  if (!obj) return c.notFound();

  const headers = new Headers();
  headers.set("etag", obj.httpEtag);
  headers.set("accept-ranges", "bytes");
  headers.set("content-type", "application/octet-stream");
  if (obj.size) headers.set("content-length", String(obj.size));
  return new Response(obj.body, { status: 200, headers });
});
```

```ts
// server/src/live.ts —— 可选的实时推送 hub
export class LiveHub {
  private sockets = new Set<WebSocket>();

  constructor(_state: DurableObjectState, _env: Env) {}

  async fetch(req: Request): Promise<Response> {
    const url = new URL(req.url);

    if (url.pathname === "/ws") {
      const { 0: client, 1: server } = new WebSocketPair();
      this.sockets.add(server);
      server.accept();
      server.addEventListener("close", () => this.sockets.delete(server));
      return new Response(null, { status: 101, webSocket: client });
    }

    if (url.pathname === "/notify") {
      const { seq } = (await req.json()) as { seq: number };
      for (const ws of this.sockets) ws.send(JSON.stringify({ seq }));
      return new Response(null, { status: 204 });
    }
    return new Response("not found", { status: 404 });
  }
}
```

### 12.5 wrangler 配置

```jsonc
// server/wrangler.jsonc
{
  "$schema": "node_modules/wrangler/config-schema.json",
  "name": "reader-sync",
  "main": "src/index.ts",
  "compatibility_date": "2026-12-01",
  "observability": { "enabled": true },
  "d1_databases": [
    { "binding": "DB", "database_name": "reader", "database_id": "<id>", "migrations_dir": "migrations" }
  ],
  "r2_buckets": [
    { "binding": "BUCKET", "bucket_name": "reader-books" }
  ],
  "durable_objects": {
    "bindings": [{ "name": "LIVE", "class_name": "LiveHub" }]
  },
  "migrations": [
    { "tag": "v1", "new_sqlite_classes": ["LiveHub"] }
  ],
  "unsafe": {
    "bindings": [
      {
        "type": "ratelimit",
        "name": "RATE",
        "namespace_id": "1001",
        "simple": { "limit": 120, "period": 60 }
      }
    ]
  },
  "triggers": { "crons": ["17 3 * * *"] },
  "vars": {}
}
```

### 12.6 配额与运维

| 项目 | 第一版上限 | 说明 |
|---|---|---|
| 用户书籍存储 | 5 GB | `users.quota_bytes`，上传前汇总 R2 已用空间 |
| 单次 push 操作数 | 500 | 客户端分批 |
| 同步载荷单条 | 64 KB | Envelope 密文上限 |
| 登录验证码 | 10 分钟有效，5 次尝试 | 超过即作废 |
| 操作日志保留 | 180 天 | Cron 清理，墓碑清理同期限 |
| 限流 | 每用户每分钟 120 次 | Rate Limiting 绑定 |

Cron 任务（每日）：删除过期 `auth_codes`、过期且已轮换的 `sessions`；删除 `created_at` 超过 180 天的 `ops`（但只删除所有设备游标都已超过的 `seq`，即 `min(devices.last_seq)` 之前的）。

D1 单库有 10 GB 上限和写入吞吐限制。个人或小团队规模够用。用户量大时，按 `user_id` 哈希把用户分到多个 D1 数据库；再大就换成按用户划分的 Durable Object SQLite 存储。

### 12.7 协议共享与代码生成

```yaml
# schema/oapi-codegen.yaml
package: api
generate:
  - client
  - types
output: ../internal/api/client.gen.go
```

流程：修改 `schema/openapi.yaml` → `go generate ./...` 重新生成 `internal/api` → 服务端在 zod 校验里同步修改。CI 里加一步：根据 openapi.yaml 生成 TS 类型（`openapi-typescript`），与服务端的 zod 定义做一致性检查。

## 13. 移动端

### 13.1 平台能力

MyGo 支持 iOS 和 Android：原生 UI 在 GPU 上绘制，WebView 用系统 WebView，桌面和移动共享同一套 Go 代码。差异只在 `ui` 层。

| 方面 | 桌面 | iOS / Android |
|---|---|---|
| 布局 | 三栏（书架 / 阅读 / 笔记面板） | 单屏导航栈，底部标签栏（书架、笔记、AI、统计） |
| 书页 | WebView 或原生 | WebView（翻页手势由 foliate-js 处理） |
| 数据库 | modernc SQLite，文件存应用数据目录 | 同左，文件存沙盒 |
| 密钥存储 | 系统钥匙串 | Keychain / Keystore（MyGo secrets 接口） |
| 后台同步 | 随应用运行 | 主要在前台同步；Android 可选前台服务 |
| 分享 | 导出文件到任意位置 | 系统分享面板、`Files`/`SAF` 导入 |

### 13.2 移动端实现要点

- **SQLite：** `modernc.org/sqlite` 是纯 Go 实现，iOS 和 Android 都能编译。首次启动时检查数据库完整性，损坏时从同步服务器全量恢复（游标归零重新拉取）。
- **书页 WebView：** iOS 用 WKWebView，Android 用系统 WebView。两个平台的 WebView 内核不同，桥接脚本要在真机上各测一遍：选区事件、CFI 换算、按键、缩放。foliate-js 官方支持移动端手势。
- **内存：** 移动端内存预算更紧。打开大 PDF 时限制预渲染页数为 1；WebView 切到后台时回收，回到前台用进度恢复位置。
- **同步：** 应用回到前台、本地写入后、手动触发时同步。iOS 上不依赖后台任务。Android 需要后台同步时，用 MyGo 的前台服务能力（可选）。
- **导入：** 通过系统“打开方式”和分享菜单导入文件（MyGo 的 deep link / 文件关联能力），导入流程与桌面完全一致。
- **Web 端：** 同一个应用可以编译为 WASM，在浏览器里跑原生 UI。Web 端限制：没有本地文件系统，书库从同步服务器拉取；SQLite 改用 OPFS 存储。

## 14. 墨水屏

墨水屏有两种场景，分别设计。

### 14.1 墨水屏显示器（Dasung、Boox Mira 等接电脑使用）

应用内提供“墨水屏模式”，MyGo 原生 UI 和 WebView 都要适配：

| 设置 | 做法 |
|---|---|
| 渲染 | `MYGO_GPU=0` 强制 CPU 渲染，只重绘脏区域 |
| 动画 | 关闭所有过渡动画、平滑滚动、打字机效果 |
| 主题 | 纯黑白高对比主题；可用 16 级灰度 |
| 图片与 PDF | 转换为灰度后做 Atkinson 抖动（或 Floyd–Steinberg），文字保持纯黑 |
| 翻页 | 点击或按键整页切换；每次翻页后请求屏幕全刷（通过显示器厂商工具或依赖显示器的自动全刷） |
| 滚动 | 只支持翻页，不提供连续滚动 |

```go
// internal/eink/dither.go
package eink

import (
	"image"
	"image/color"
)

// Atkinson 把灰度图二值化；误差扩散到周围 6 个像素，保留文字边缘锐利。
func Atkinson(src *image.Gray) *image.Gray {
	b := src.Bounds()
	out := image.NewGray(b)
	tmp := make([][]float32, b.Dy())
	for y := range tmp {
		tmp[y] = make([]float32, b.Dx())
		for x := range tmp[y] {
			tmp[y][x] = float32(src.GrayAt(b.Min.X+x, b.Min.Y+y).Y)
		}
	}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			old := tmp[y][x]
			var nv float32
			if old < 128 {
				nv = 0
			} else {
				nv = 255
			}
			err := (old - nv) / 8
			tmp[y][x] = nv
			for _, d := range [][2]int{{1, 0}, {2, 0}, {-1, 1}, {0, 1}, {1, 1}, {0, 2}} {
				nx, ny := x+d[0], y+d[1]
				if nx >= 0 && nx < b.Dx() && ny < b.Dy() {
					tmp[ny][nx] += err
				}
			}
		}
	}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			v := uint8(0)
			if tmp[y][x] >= 128 {
				v = 255
			}
			out.SetGray(b.Min.X+x, b.Min.Y+y, color.Gray{Y: v})
		}
	}
	return out
}
```

### 14.2 墨水屏阅读器设备（Kindle、Kobo、文石）

这些设备是 ARM Linux，没有 GTK、X11 或 Wayland，应用只能直接写 framebuffer（`/dev/fb0`）。方案是给 MyGo 增加一个 framebuffer 窗口后端：

1. fork MyGo，新增 `internal/backends/framebuffer`：把 MyGo 现有的 CPU 渲染器（`internal/raster`）产出的脏矩形，按设备像素格式写入 framebuffer。
2. 实现输入：按键、触摸屏事件（evdev），映射为 MyGo 的输入事件。
3. 文字：墨水屏设备没有 CoreText/DirectWrite/Pango，Go 侧用 `go-text/typesetting` 做整形、`uniseg` 做断行，自己绘制字形。为此，阅读器的排版层抽象一个 `TextShaper` 接口，桌面用系统文字引擎，墨水屏用纯 Go 实现。
4. 交叉编译：`GOOS=linux GOARCH=arm64 CGO_ENABLED=0`，单二进制直接拷到设备上运行。PDF 用 go-pdfium 的 WASM 后端（内嵌在二进制里），不依赖 cgo。
5. 刷新策略：黑白墨水屏用全刷，彩色墨水屏用局刷；翻页前先发送清屏波形，翻页后再全刷。

这部分工作量集中在 framebuffer 后端和纯 Go 文字排版。建议实现后作为 PR 合入 MyGo 上游，避免长期维护 fork。

## 15. 安全

| 威胁 | 对策 |
|---|---|
| 恶意 EPUB/PDF 携带脚本或攻击解析器 | WebView 用 Untrusted 页面 + 严格 CSP；PDFium 跑在 WASM 沙箱中，崩溃不影响主进程 |
| 书页内容调用本地能力 | 书页只能调用白名单桥接方法（`Reader.*`），绑定层用 `mygo.Intercept` 限制 |
| API Key 泄露 | 只存系统密钥存储；日志和崩溃报告里过滤 |
| 同步数据在服务器上被读取 | 可选端到端加密，服务端只见密文和 HLC |
| 令牌被盗 | 短访问令牌 + 刷新令牌轮换 + 刷新令牌复用检测 → 吊销设备 |
| 暴力登录 | 验证码次数限制、每邮箱每小时最多 5 次、全局限流 |
| 书籍文件被越权访问 | R2 私有桶，对象路径带用户 ID，只有通过鉴权的 Worker 能读写 |
| 恶意同步数据污染客户端 | 服务端 zod 严格校验字段与长度；客户端解密失败或解析失败的 op 跳过并记录，不阻塞其他 op |

## 16. 测试

| 层级 | 内容 | 工具 |
|---|---|---|
| 单元 | HLC、合并规则、锚点解析、加密密封/解封、分块 | `go test` |
| 模糊测试 | EPUB/XHTML 解析、文本引用匹配、Envelope 解析 | `go test -fuzz` |
| Golden 测试 | `testdata/epub`、`testdata/pdf` 下每个样本的锚点解析结果 | `go test`，`-update` 更新 |
| 同步模拟 | N 台虚拟设备随机离线修改，同步后断言收敛（最终状态一致、无丢失） | `go test` + `rapid` 属性测试 |
| 视图测试 | 书架、笔记面板、AI 面板的点击与状态 | MyGo `ui.NewTester` |
| 后端测试 | 鉴权、push 幂等、游标语义、限流、R2 上传下载 | `vitest` + `@cloudflare/vitest-pool-workers`（本地 D1/R2） |
| 契约测试 | Go 客户端对本地 Worker 跑完整同步流程 | CI 里启动 `wrangler dev`，跑 Go 集成测试 |
| 端到端 | 桌面三平台：导入、阅读、标注、AI、同步 | GitHub Actions 的 macOS/Windows/Linux runner + `mygo-automation` |
| 移动端冒烟 | iOS 模拟器、Android 模拟器：打开书、翻页、选区 | CI（macOS runner 跑 iOS 模拟器） |

同步模拟测试最关键。它用一台内存中的假服务器（实现与 Worker 相同的规则）驱动多台客户端，随机生成操作序列，验证收敛性质：

```go
func TestConvergence(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		srv := fakeserver.New()
		devices := []*Engine{fakeDevice(t, srv), fakeDevice(t, srv), fakeDevice(t, srv)}
		// 随机：每台设备做若干次离线修改，然后任意顺序同步
		for _, d := range devices {
			applyRandomOps(t, rapid, d)
		}
		for _, d := range devices {
			mustSync(t, d)
		}
		for _, d := range devices {
			mustSync(t, d) // 第二轮补齐
		}
		assertSameState(t, devices...)
	})
}
```

## 17. AI 辅助开发约定

项目大量使用 AI 编码助手，需要把约定写进 `AGENTS.md`：

```markdown
# 项目约定

## 架构
- 依赖方向：ui/render/native → core → store → sync → api。禁止反向依赖。
- internal/core 不得导入 mygo、database/sql、net/http。
- 所有业务写入必须在 store 事务内同时写 outbox。

## 锚点
- 锚点格式见 internal/core/anchor.go，修改必须同步修改 testdata/golden。
- EPUB 锚点必须同时包含 CFI 和 Quote；PDF 锚点必须同时包含 Rect 和 CharRange。

## 安全
- 书页 WebView 必须使用 Untrusted 页面和 web/index.html 中的 CSP，不得放宽。
- 桥接方法只允许 Reader.* 和高亮查询，新增方法必须在此文件登记。

## 第三方代码
- web/src/foliate 是 git submodule，禁止修改；适配逻辑写在 web/src/bridge.ts。
- 固定 MyGo 版本于 go.mod，升级需要单独 PR 并跑完整测试。

## 验证
- 改动后必须运行：go test ./... && go vet ./... && cd server && npm test
- UI 改动必须用 mygo-automation 截图验证。
```

配合工具：

- `mygo init` 生成的项目里自带给编码助手的 skill，助手按 MyGo 的写法写 UI。
- `mygo-automation` 让助手读取窗口元素、模拟点击、截图，形成“改代码 → 运行 → 观察 → 修复”的闭环。
- 每个格式模块先写测试语料和 golden 文件，再让 AI 实现。AI 修复 bug 时以测试通过为准。

## 18. 性能预算

| 指标 | 桌面 | 移动端 |
|---|---|---|
| 冷启动到书架可见 | < 800 ms | < 1.5 s |
| 打开 5 MB EPUB 到首屏 | < 500 ms | < 800 ms |
| 打开 20 MB PDF 到首屏 | < 400 ms | < 800 ms |
| 翻页（已缓存） | < 16 ms | < 33 ms |
| PDF 翻页首次渲染（原生路线） | < 300 ms | < 500 ms |
| 空闲内存（原生 UI） | < 60 MB | < 80 MB |
| 空闲内存（含书页 WebView） | < 150 MB | < 180 MB |
| 同步 1000 条标注的首次全量 | < 3 s | < 5 s |
| 增量同步往返 | < 200 ms + RTT | 同左 |

测量方法：桌面用 `MYGO_FRAME_STATS` 记录帧耗时，加上进程 RSS；Go 侧加 pprof 采样点。移动端用 Xcode Instruments 和 Android Studio Profiler。这些指标进入 CI 的基准测试，超预算时告警。

## 19. 风险与对策

| 风险 | 影响 | 对策 |
|---|---|---|
| MyGo 处于 pre-1.0，API 变动 | UI 层频繁改动 | 固定版本；ui 层保持薄；核心层不依赖 MyGo；升级时集中处理 |
| foliate-js 无正式发布，API 不稳定 | 书页渲染适配层失效 | submodule 固定 commit；适配逻辑集中在一个文件 |
| go-pdfium WASM 比 cgo 慢 2 倍 | 大页面渲染慢 | 预渲染相邻页；后台异步渲染；必要时桌面版提供 cgo 构建选项 |
| D1 写入吞吐与 10 GB 上限 | 用户量大时同步变慢 | 按用户分库；或迁移到 Durable Object SQLite |
| 墨水屏 framebuffer 后端维护成本 | 跟随 MyGo 升级困难 | 后端代码尽量少；向上游提 PR |
| 端到端加密丢失口令 | 数据永久无法解密 | 生成恢复码，强制用户保存；UI 多次确认 |
| iOS 后台同步受限 | 多设备实时性差 | 以“前台同步 + 启动同步”为基本保证，文档说明 |

## 20. 里程碑

| 阶段 | 交付内容 | 验收标准 |
|---|---|---|
| M0 原型 | MyGo 应用骨架；原生书架（Grid view）；WebView 打开 PDF 与 EPUB；进度存 SQLite | macOS、Windows 上能导入并阅读 10 本书，重启后进度保留 |
| M1 阅读 | 目录、全文搜索、书签、阅读设置（字体、字号、行距、主题） | 与 foliate-js 官方 demo 的功能对齐 |
| M2 标注 | 划词菜单、高亮、备注、标签、锚点解析与兜底、Markdown 导出 | golden 测试全部通过；改字号、换设备后标注位置正确 |
| M3 AI | 划词问答、章节摘要、全书 RAG、引用回跳；多模型配置 | 回答流式显示；引用点击跳转到原文 |
| M4 同步后端 | `schema/openapi.yaml`；Worker（鉴权、push/pull、书籍上传下载）；D1 迁移；限流与 Cron | 后端测试与契约测试通过；两台设备离线修改后同步收敛 |
| M5 同步客户端 | `internal/sync`：outbox、HLC、合并、重试；端到端加密；设置页同步状态 | 收敛模拟测试通过；三台设备双向同步正确 |
| M6 移动端 | MyGo iOS/Android 目标；移动布局；导入导出；移动端同步 | 真机或模拟器上完成阅读、标注、同步 |
| M7 墨水屏 | 墨水屏模式（CPU 渲染、抖动、整页刷新）；原生分页阅读；framebuffer 后端 | 在 Dasung 显示器与一台 Kobo/文石设备上流畅翻页 |
| M8 Web 端 | WASM 构建；OPFS 存储；从云端拉取书库 | 浏览器里完成阅读与同步 |

每个里程碑结束都要跑完整回归：`go test ./...`、后端 vitest、桌面三平台端到端测试，并记录性能预算表里的指标。
