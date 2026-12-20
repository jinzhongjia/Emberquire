# Emberquire 项目约定

## 范围与架构
- 设计依据：`docs/design.md`。当前支持本地导入、封面缩略图、全文搜索（CJK 子串）、书内搜索、EPUB/TXT/MOBI(AZW3) 目录与章节阅读、PDF 逐页阅读、进度恢复与书架进度/在读过滤、书签、彩色笔记（节级锚定，划词受制于无 IPC 边界未做）、书架分组（shelves）、笔记/书签 Markdown（含节标题与 `reader://open` 定位链接）及 JSON 导出、删除书籍、云同步（push/pull/HLC LWW 合并/双设备收敛测试）与可选端到端加密（口令→Argon2id→包裹 master key，存于 `/account/key`，口令不落盘需每次解锁）。AI 阅读助手为每书一条可同步的多轮会话（`internal/ai` OpenAI 兼容接口，配置存本机 `ai.*` 设置（`ai.model` 对话、`ai.summary_model` 摘要、`ai.embed_model` 向量，后两者留空回退对话模型）且不参与同步；首轮以当前节文本为上下文）。配置 `ai.embed_model` 后启用 RAG：全书节文本批量 `/embeddings` 存本地 `embeddings` 表，提问时余弦 Top-4 节选作上下文（带节标题），回答下方附可点击引用跳回原节；AI 面板可一键总结当前节或把结构化摘要保存为 `source=ai` 的笔记。
- 桌面阅读正文采用原生 MyGo UI 渲染（`render.Session.NativePage` 返回语义文本块或解码后的位图，经 `ui/native_reader.go` 绘制，阅读页不再嵌入 WebView）；`render.Session.ServeHTTP`/HTML 产物保留给 Web/兼容测试。未接入 foliate-js 与 PDF.js；PDF 采用 PDFium WASM 位图路线。TXT 按 `第N章/Chapter N` 类标题分节，无标题则为单节"正文"；TXT 只恢复节索引。FB2 按 `<section>` 分节走 text 渲染管线（binary 元素不嵌入）；MOBI/AZW3 按 `<mbp:pagebreak>` 分节、取首个 h1-h3 为节名，仅支持 PalmDOC 无压缩/LZ77 文本记录（HUFF/CDIC 与 DRM 直接拒绝）；图片经 `mobi-image:` 占位符在渲染期改写为会话 URL。EPUB 只恢复章节，PDF 只恢复页码，不声称支持 CFI 或页内位置。
- `internal/render.Session` 管理文件、格式解析器、位置和只读资源服务；原生 UI 驱动导航。
- Go 模块名为 `emberquire`；桌面入口为 `cmd/reader`。
- `internal/core` 仅定义领域模型和接口，不导入 MyGo、SQLite、`database/sql` 或 `net/http`。
- `internal/store` 是唯一操作 SQLite 的包；业务写入、HLC 和 outbox 必须在同一事务内提交。书名/作者经 `UpdateBookMeta` 更新并随 book 实体同步；书架支持排序（最近阅读/标题/作者/进度/导入时间，`shelf.sort` 同步设置）与按格式过滤（`shelf.format` 同步设置），同步合并后即时重载。
- UI 通过 library/store 访问业务能力，不直接执行 SQL；存储层不得反向依赖 UI。
- 数据库迁移按序应用：0001 为 books、reading_state、outbox、sync_state 与 FTS5，0002 为 bookmarks，0003 为 `entities`（本地实体→HLC 镜像表，同步合并裁决用），0004 为 `annotations`（locator+color+note，updated_at 做 LWW 辅助），0005 为 `shelves`+`shelf_items`（成员实体 ID 为 `shelfID:bookID`），0006 为 `conversations`+`messages`（AI 会话，每书一条线程 `EnsureConversation`），0007 为 `tags`（实体 ID `bookID:name`，标签名禁含冒号），0008 为 `embeddings`（本地向量缓存，可重算故不进 outbox），0009 为 `reading_time`（本地阅读时长统计 book_id+day 聚合，不参与同步，`render.Session` 翻页/关闭时写入），0010 为 `messages.citations`（RAG 节选引用，随消息 JSON 同步），0011 为 `annotations.source`（`ai` 标记 AI 摘要笔记，笔记面板可一键隐藏），0012 为 `sync_skips`（无法解密/解析的远端 op 跳过日志）；新增表按编号追加迁移文件并注册进 `migrations`。书的实体 ID 即其 SHA-256 内容哈希，同一文件在所有设备得到同一 ID（progress/marks/membership 随之收敛）；远端下发的 book 行 `path=''` 表示“云端书籍”：书架显示“云端”标记，打开时经 `Library.Download` 按 SHA-256 校验下载到书库后标记 `MarkBookLocal`；同步账号凭据存 `sync_state` 的 `sync.base_url`/`sync.access_token`/`sync.refresh_token`/`sync.account`，由书架"账号"屏登录；access token 401 时客户端用 refresh token 透明续期并经 `OnTokens` 落库。登录后 `Engine.Run` 常驻后台，业务写入经 `kickSync` 触发 push/pull；"立即同步"还会把未上传的本地书籍 PUT 到 `/books/:hash`（`sync.uploaded.<server|account>.<hash>` 记录去重，下载云端书籍后同样标记；账号页"上传书籍文件"开关存本机 `sync.upload_books`，默认开，关闭则只同步元数据/进度/笔记，配额超限 413 给出提示）；Worker 提供 `GET /v1/devices` 与 `POST /v1/devices/:id/revoke`，账号页可查看登录设备并吊销其他设备（吊销立即失效其 sessions，禁止吊销当前设备；devices 按 `(user_id, id)` 隔离，同一设备切换账号互不影响），access token 401 时设备接口/上传/下载统一经 refresh token 续期一次；Go/Web 客户端都要求服务器地址为 HTTPS（localhost/127.0.0.1 例外）。push 的 seq 用原子 upsert+RETURNING 分配，ops 插入与 entities upsert 用 D1 batch 提交；损坏的远端 op 记入 `sync_skips` 并跳过，不阻塞批次。账号 E2EE 开启后服务端拒绝 `n=""` 的明文 push（409 `e2ee_required`），客户端在未解锁口令前不启动同步引擎，并按 `server|account` 本地 pin 拒绝服务端降级；首次 `PUT /account/key` 清空历史 ops/entities（再次 PUT 返回 409 `key_exists`），客户端 `EnqueueSnapshot` 以新 HLC 重新生成本机全部实体的加密 outbox 快照。E2EE 只加密元数据与笔记，不加密书籍文件。
- `book_fts` 在导入时按章/页写入 `core.TextChunk`；CJK 连续表意文字用零宽空格逐字切分以支持子串查询，snippet 返回前去掉该字符。删除书籍时同事务清掉其索引行。
- 阅读样式由 `render.ReaderCSS(scale, theme)` 生成并随章节下发；字号 0.6–2.0，主题 light/dark/sepia/空(跟随系统)，持久化在 `sync_state` 的 `reader.font_scale`、`reader.theme`。`safetyCSS` 禁用动画的样式块始终最后注入，不可被主题覆盖。
- 桌面构建必须支持 `CGO_ENABLED=0`。MyGo 的移动端宿主需要 Xcode/NDK 和 cgo，不能将桌面交叉编译保证套用到移动端。

## 运行与验证
- Go 版本要求见 `go.mod`；Node.js >= 22.12；npm workspaces 管理 web/server，锁文件在仓库根目录。
- 安装前端依赖：`npm ci`。
- 启动桌面：`go run ./cmd/reader`，可传 `-data-dir <目录>` 隔离书库。
- 默认数据目录是 `os.UserConfigDir()/Emberquire`，数据库为 `library.sqlite`。
- Web 云书架：`npm run dev:web`（验证码登录、拉取 ops 展示书目/进度/书签/笔记、下载书籍文件、EPUB/TXT/CBZ 在线阅读并恢复与回写同步进度、EPUB nav/NCX 目录、阅读器内收藏本页/记笔记为同步实体；E2EE 条目显示为加密，暂不做浏览器解密）；Worker：`npm run dev:server`。
- 综合验证：`npm run check`。
- 无 cgo 验证：`CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go vet ./...`。
- 桌面编译：`npm run build`；Worker 本地打包：`npm run build --workspace server`（仅 dry-run，不部署）。
- 修改 UI 后运行 `ui.NewTester` 测试，并使用 MyGo automation 检查真实窗口和截图；原生阅读正文会直接出现在窗口截图与 snapshot 中。
- 桌面端到端测试（需 macOS 图形会话）：`EMBERQUIRE_E2E=1 go test ./ui -run TestDesktopReader -count=1 -v`。可通过 `EMBERQUIRE_E2E_ARTIFACTS` 指定截图目录。
- E2E 自动构建带 `e2e` tag 的应用，用原生窗口验证正文文本、翻页、PDF/漫画位图加载和进程重启恢复。
- 阅读正文已是原生控件，automation 截图可直接验证书页视觉。
- 模糊测试：`go test ./internal/formats/epub -run '^$' -fuzz FuzzOpen -fuzztime 5s`（`internal/formats/mobi` 同法）；HTML 清理对应 `go test ./internal/render -run '^$' -fuzz FuzzSanitize -fuzztime 5s`。
- Web 端（`web/`）支持 EPUB/TXT/CBZ 在线阅读：`web/src/epub.ts` 是零依赖 ZIP+OPF 解析器，章节经 DOMParser 清理后注入 `sandbox` iframe 的 `srcdoc`；禁止引入 npm ZIP/EPUB 库除非在此登记。Web 当前独立构建，尚未嵌入桌面；桌面端正文已改为原生渲染，不再注册 `book://` 协议。Worker 已实现 `/v1/auth`(code/verify/refresh/logout)、`/v1/sync`(push/pull)、`/v1/books`(PUT/GET) 和 `/v1/account/key`，D1 迁移在 `server/migrations/`；`/v1/*` 仅在显式配置 `WEB_ORIGIN` 时启用 CORS（部署时填具体 Web 域名，留空禁用；本地 dev 脚本传 `WEB_ORIGIN:*`）。wrangler.jsonc 中的 `database_id`/`RESEND_API_KEY`/LIVE/RATE 绑定是占位符，未部署、未开实时推送。无邮件 key 时只有显式 `DEV_CODES=1`（本地 `npm run dev:server` 传入，测试环境默认）才在响应里返回 `dev_code`，否则 `/auth/code` 返回 503 `email_not_configured`；部署前必须配置 `RESEND_API_KEY` 且不要设置 `DEV_CODES`。登录验证码请求另有每邮箱每小时 5 次的数据库限流兜底（`auth_requests`，不依赖 RATE 绑定）。
- 服务端测试用 `node:sqlite` 内存库适配 D1 接口 + 内存 R2（`server/test/env.ts`），不依赖 workerd/miniflare。

## 安全与第三方代码
- 导入限 EPUB/PDF/TXT/MD/HTML/MOBI/AZW3/CBZ/CBR/FB2，200 MiB 上限（`Library.ImportURL` 支持 http/https 链接导入，同样经完整校验管线）（TXT 另限 64 MiB；接受 UTF-8/UTF-16(BOM)/GB18030，解码后按控制字符占比拒二进制）。EPUB 校验容器、manifest 与 spine 并抽取标题/作者；PDF 校验签名和尾标记，再由 PDFium 解析元数据；MOBI 解析 PalmDB 记录表、EXTH 元数据与图片记录，AZW3 按 MOBI 解析并存为 format=mobi。
- CBZ/CBR 为图片页漫画：CBZ 用标准库 zip，CBR 用 `github.com/nwaples/rardecode/v2`（纯 Go，无 cgo）。页面按文件名排序，单页上限 64 MiB；RAR 是流式格式，禁止按偏移随机访问；`cbr.Document.Page` 每次从头顺序解压，`cbr.Pager`（render 会话内使用）复用流式游标，连续翻页不重扫，回退时整卷重开。
- 封面在导入时提取：EPUB 取 `cover-image` manifest 项或 `<meta name="cover">`（仅位图，SVG 封面不取）；PDF 用 PDFium 渲染首页为 PNG；MOBI 取首张图片记录（JPEG/PNG/GIF）。封面存于 `covers/<hash>.<ext>`，`Book.Cover` 记录相对路径，经 `Library.Cover` 以 OpenRoot 受限读取，上限 16 MiB。
- EPUB 单资源上限 16 MiB、总展开上限 512 MiB、最多 10000 项，不解压落盘。字体混淆/加密资源暂不支持，检测到 encryption.xml 时明确拒绝。
- 书籍访问使用 `os.OpenRoot` 防止目录穿越和越界符号链接；资源只允许 manifest 中的可读类型，每次阅读使用独立会话 URL。
- 桌面阅读页不再使用 WebView；保留给 Web/兼容用途的 `render.Session.ServeHTTP` 仍带 `render.ContentSecurityPolicy` 并清理活动内容，`web/index.html` 保留严格 CSP。
- MyGo v0.11.1 的 Untrusted 页面完全禁止 Go IPC，Intercept 不能绕过；当前桌面阅读、导航、进度全部为原生控件，无 JS→Go 桥接，不允许为接桥而降低信任边界。
- PDFium 只采用 webassembly 后端，显式传空 FSConfig 禁止宿主文件系统挂载，限制 256 MiB WASM 内存和单次调用 30 秒；图像复制后必须执行 Cleanup，关闭书籍必须释放实例和 pool。
- 尚未注册任何 JS→Go 桥接方法；新增必须在这里登记白名单。
- foliate-js 尚未接入；接入时固定 submodule commit，不修改上游代码。
- 固定依赖版本并提交 go.sum/package-lock.json；MyGo 升级单独验证。
- 不记录或提交 API Key、令牌和用户书库文件，不替用户部署云资源。
- HLC 字符串统一采用 `16位十六进制-8位十六进制@设备ULID`；后续协议不能照搬设计稿里漏掉连字符的正则。
