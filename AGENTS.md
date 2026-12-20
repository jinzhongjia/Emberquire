# Emberquire 项目约定

## 范围与架构
- 设计依据：`docs/design.md`。当前仅完成 M0 基础初始化，不代表阅读、AI 或同步功能完成。
- Go 模块名为 `emberquire`；桌面入口为 `cmd/reader`。
- `internal/core` 仅定义领域模型和接口，不导入 MyGo、SQLite、`database/sql` 或 `net/http`。
- `internal/store` 是唯一操作 SQLite 的包；业务写入、HLC 和 outbox 必须在同一事务内提交。
- UI 通过 library/store 访问业务能力，不直接执行 SQL；存储层不得反向依赖 UI。
- 当前数据库迁移只包含 books、reading_state、outbox、sync_state 和 FTS5；其他表随功能引入。
- 桌面构建必须支持 `CGO_ENABLED=0`。MyGo 的移动端宿主需要 Xcode/NDK 和 cgo，不能将桌面交叉编译保证套用到移动端。

## 运行与验证
- Go 版本要求见 `go.mod`；Node.js >= 22.12；npm workspaces 管理 web/server，锁文件在仓库根目录。
- 安装前端依赖：`npm ci`。
- 启动桌面：`go run ./cmd/reader`，可传 `-data-dir <目录>` 隔离书库。
- 默认数据目录是 `os.UserConfigDir()/Emberquire`，数据库为 `library.sqlite`。
- Web 占位页：`npm run dev:web`；Worker：`npm run dev:server`。
- 综合验证：`npm run check`。
- 无 cgo 验证：`CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go vet ./...`。
- 桌面编译：`npm run build`；Worker 本地打包：`npm run build --workspace server`（仅 dry-run，不部署）。
- 修改 UI 后运行 `ui.NewTester` 测试，并使用 MyGo automation 检查真实窗口和截图。
- Web 当前独立构建，尚未嵌入桌面；Worker 只有 `/healthz`，没有鉴权、同步或 R2/D1 绑定。

## 安全与第三方代码
- 导入目前只按扩展名接收 EPUB/PDF，200 MiB 上限；书名暂取文件名，未实现格式验证、元数据解析和封面抽取。
- 书页内容视为不可信；接入 WebView 时必须设置 Untrusted，并保留 `web/index.html` 的严格 CSP。
- 尚未注册任何 JS→Go 桥接方法；新增必须在这里登记白名单。
- foliate-js 尚未接入；接入时固定 submodule commit，不修改上游代码。
- 固定依赖版本并提交 go.sum/package-lock.json；MyGo 升级单独验证。
- 不记录或提交 API Key、令牌和用户书库文件，不替用户部署云资源。
- HLC 字符串统一采用 `16位十六进制-8位十六进制@设备ULID`；后续协议不能照搬设计稿里漏掉连字符的正则。
