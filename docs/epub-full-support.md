# EPUB 完整支持实施计划

目标：在**原生渲染**路线（`internal/formats/epub` 解析 + `internal/render/native.go`/`css.go` 生成 `NativeBlock` + `ui/native_reader.go` 绘制）上，尽可能覆盖 EPUB 3.3（含 EPUB 2.0.1 兼容）规范。每一项能力都必须有自动化测试。

## 全局约束（每个阶段都必须遵守）

- 遵守仓库根目录 `AGENTS.md` 的全部约定。尤其是：`CGO_ENABLED=0` 可构建；`internal/core` 不得引入 UI 或存储依赖；不引入 WebView；不新增 JS→Go 桥接；资源一律经 manifest 与 `os.OpenRoot` 受限访问；EPUB 安全上限不得放宽。
- **脚本（EPUB scripting）明确不做**：这是安全边界，`<script>` 继续剥离。在 `AGENTS.md` 中写明，测试断言脚本被剥离。
- 新增第三方依赖必须是纯 Go，固定版本并提交 `go.sum`，同时在 `AGENTS.md` 登记用途。
- 测试夹具优先在测试里用 `archive/zip` 程序化生成（参照 `internal/formats/epub/epub_test.go` 的 `archive`/`fixture`）。不要提交来路不明的真实书籍。字体、音频类二进制夹具也要在测试中生成，或者使用极小的自制文件。
- 每个阶段结束必须通过：`CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go vet ./...`、`gofmt -l .` 输出为空，以及 `go test ./internal/formats/epub -run '^$' -fuzz FuzzOpen -fuzztime 5s`。改动 UI 的阶段还要用 `ui.NewTester` 写测试。
- 每个阶段结束时更新 `AGENTS.md` 中关于 EPUB 能力的描述，并在本文件对应阶段末尾勾选完成项、注明未完成项及原因。

## 阶段 1：解析层完整化（`internal/formats/epub`）

- [x] **字体混淆去混淆**：实现 IDPF 算法（`http://www.idpf.org/2008/embedding`，key = SHA-1(去空白的 unique-identifier)，前 1040 字节 XOR）和 Adobe 算法（`http://ns.adobe.com/pdf/enc#RC`，key 取自 urn:uuid 的 16 字节，前 1024 字节 XOR）。`encryption.xml` 中**只包含**这两种算法时允许打开，`Resource()` 返回去混淆后的字节。出现任何其它 `EncryptionMethod`（DRM，如 Adobe ADEPT、Readium LCP、Apple FairPlay，以及有 `rights.xml`/`license.lcpl` 的情况）时，仍然明确拒绝，并给出可区分的错误。
- [x] **OPF 元数据**：支持多个 title/creator 及 EPUB3 `refines`（title-type、role、file-as、display-seq），取 main title；读取 `dc:identifier` 与 `unique-identifier`、`dc:publisher`、`dc:description`、`dc:subject`、`dc:date`、`dcterms:modified`、series（`belongs-to-collection`/calibre:series）。在 `Publication` 上暴露 `Metadata` 结构。
- [x] **Rendition 属性**：`rendition:layout`（reflowable/pre-paginated）、`rendition:orientation`、`rendition:spread`、`rendition:flow`、`rendition:viewport`，同时支持全局 meta 和 itemref 级 `properties` 覆盖；读取 spine 的 `page-progression-direction`，以及 itemref 的 `page-spread-left/right/center`。
- [x] **Spine**：`linear="no"` 的项保留在 spine 中但打上标记（阅读器默认线性翻页时跳过，链接可达）。spine 项为非 XHTML 时，沿 manifest `fallback` 链寻找 XHTML（检测环、限制深度）。SVG 内容文档（`image/svg+xml`）作为合法 spine 项。
- [x] **导航**：nav 的 `toc`（保留 fragment，即 `TOCEntry` 增加 `Fragment string`）、`landmarks`、`page-list`；NCX 的 `pageList`、`navTarget`；EPUB2 `<guide>`。暴露 `Landmarks`、`PageList`。
- [x] **多 rootfile**：选第一个 `application/oebps-package+xml`，其余忽略（测试覆盖）。
- [x] **media-overlay** 属性与 SMIL 项在 manifest 中解析并记录（播放在阶段 7）。
- [x] `library.Import` 的 EPUB 分支用上新的元数据（标题优先 main title，作者按 display-seq 排序）。
- [x] 测试：每一项至少一个正向用例和一个异常用例；去混淆需对已知明文做往返测试；扩充 `FuzzOpen` 的种子语料。

阶段 1 全部完成，无未完成项。

## 阶段 2：链接、锚点与脚注

- [x] `NativeSpan` 增加 `Href`（已解析：spine 索引 + fragment，或外部 URL）。`NativeBlock` 增加 `Anchors []string`（块内元素的 id）。
- [x] UI：点击内部链接后跳转到目标节，并滚动或翻页到锚点所在块；外部 http(s) 链接需确认后再用系统浏览器打开（或只提供复制，二选一并登记到 `AGENTS.md`）。其它 scheme 一律忽略。
- [x] 目录项带 fragment 时跳到节内锚点。
- [x] 脚注：识别 `epub:type="noteref"` → 目标为 `footnote`/`endnote`/`rearnote` 的 `aside`/元素，以弹层展示内容。`aside[epub:type~=footnote]` 默认不在正文流中显示。同时兼容无 epub:type 的常见写法（`<a href="#fn1"><sup>1</sup></a>`）。
- [x] 返回栈：跳转后可"返回"到原位置。
- 测试：render 层断言 Href 和 Anchors；`ui.NewTester` 断言点击后的节索引和弹层内容。

阶段 2 全部完成，无未完成项。

实现说明（MyGo v0.11.1 调研结论）：
- `ui.RichText` 的 `Children` 允许嵌套 `ui.Link`/`ui.Text`/`ui.RichText` 等行内文本元素，点击区域、换行、焦点与无障碍角色都会按单个 span 保留。因此原生阅读正文直接用行内 `ui.Link` 实现逐 span 链接点击，无需退化为“块级点击 + 链接列表”或段落链接 chip。
- 脚注内容以 `ui.DialogBase` 弹层展示（可跨章读取并写入返回栈之外的临时状态），外部链接确认复用自定义确认对话框，确认后调用 MyGo `ui.Context.OpenURL` 交给系统浏览器。`epub:type="noteref"`、目标 `footnote`/`endnote`/`rearnote`（含 EPUB2 常见 `<a href="#fn1"><sup>1</sup></a>` 且目标较短）都会被识别为脚注引用；`aside[epub:type~=footnote]` 等脚注 aside 默认从正文流剔除。
- 内部链接跳转调用 `Session.Move` 照常写入 `reading_state`，`core.Locator` 仍只记录节索引，不改变阶段 8 才扩展的定位格式。

## 阶段 3：CSS 引擎扩展（`internal/render/css*.go`）

- [x] 选择器：任意层级的后代、子代（`>`）、相邻兄弟（`+`）、通用兄弟（`~`），属性选择器（`[a]`、`[a=v]`、`~=`、`|=`、`^=`、`$=`、`*=`，含 `epub|type`），多 class，通配，`:first-child`、`:last-child`、`:only-child`、`:nth-child(an+b)`、`:not()`、`:root`、`:empty`、`:lang()`、`:nth-of-type`（含 `:nth-last-child`/`:nth-last-of-type`）、`::first-letter`/`::first-line`（解析不报错并支持 `computePseudo`；首字下沉 UI 未绘制，见下）。按规范计算特异性，支持 `!important`，层叠顺序正确；支持 `inherit`/`initial`/`unset` 并区分可继承/不可继承属性。
- [x] `@media`（只评估 `screen`/`all` 与约 680px 阅读区的 `min/max-width`，`print`、`amzn-kf8`/`amzn-mobi` 等不匹配）、`@import`（仅 manifest 内 `text/css`，深度上限 8、环检测）、`@supports` 保守处理（只对已支持的属性/值判真）、`@font-face` 解析存档（字体加载留给阶段 4）、`@page`/`@namespace` 不报错。规则数上限 20000、单样式表 2 MiB、选择器复杂度上限与导入深度上限。
- [x] 属性：`color`、`background-color`（尊重用户主题；`reader.publisher_styles` 本机设置默认关，不参与同步；开启时书内前景先在主题背景下做 WCAG 对比度 >= 4.5 校验；背景按实际文字色（已采用书内前景否则主题前景）并先与主题背景合成半透明色后校验，采用背景后再次校验前景与背景，不合格回退主题色，最终保持组合对比度 >= 4.5 或完全回退主题配色）、`line-height`、`letter-spacing`、`word-spacing`、`text-transform`、`text-decoration`、`font-variant: small-caps`、`white-space`、`vertical-align`、`border`/`padding`（块级）、`list-style-type`（含 `ol start`/`reversed`/`li value`、CJK 序号，最终序号写入 `NativeBlock.ListMarker`）、`page-break-*`/`break-*`、`hyphens`、`float`（图片左右浮动的近似实现）、`text-align-last`、`direction`。支持 px/em/rem/%/pt/ex/ch/vw/vh 与 0 值；完整 CSS 命名颜色及 #rgb/#rgba/#rrggbb/#rrggbbaa/rgb()/rgba()/hsl()/hsla()/currentColor/transparent。
- [x] `style` 属性内联样式与表格的 `colspan`/`rowspan`（写入 `NativeBlock.Cells [][]NativeTableCell`，原生 UI 以占位近似绘制）。
- [x] 测试：选择器匹配与特异性表驱动测试（覆盖每种组合器、属性操作符、伪类）；层叠顺序/`!important`/内联/继承与非继承/`inherit`/`initial`/`unset`；`@media`/`@import`（含环与深度）/`@supports`/`@font-face`；属性映射断言；颜色解析与对比度回退；列表编号；colspan/rowspan；5 万节点 5s 上限计算测试与基准；`FuzzParseCSS` 模糊测试；`ui.NewTester` 验证 publisher_styles 开关改变颜色。

阶段 3 完成。实现说明（MyGo v0.11.1 样式能力调研与“已解析但 UI 未绘制”清单）：
- MyGo `ui.Span`/`ui.RichText` 能表达：字重、斜体、颜色、背景色、下划线/删除线、字形大小与基线偏移（上/下标）、字间距（`LetterSpacing`/`NoLetterSpacing`）、OpenType 特性（`Features`，用来请求 `smcp` 小型大写）、圆角/内边距；`ui.Element`/容器能表达：块级前景/背景色、四边内边距（`Padding(top,right,bottom,left)`）、左右/上下外边距、统一宽度与颜色的边框（`Border`）、行高、`Direction(ui.RightToLeft)`、文本对齐与宽度约束。UI 用 `TextTransform` 在生成 span 文本时直接转换大小写/全角；`FontFeatures("smcp")` 在字体支持时呈现 small-caps（不合成假小型大写）；块级 margin-left/right、padding 与统一边框、RTL、列表 `ListMarker`、表格 `Cells` 的 colspan/rowspan 占位已尽力绘制。
- 已解析并保留在 `cssStyle`/`NativeBlock`/`NativeSpan`，但 UI 未绘制或仅近似的原因：
  - `font-family`：已解析到 `FontFamily`，嵌入字体与 CSS 字体族回退属于阶段 4，MyGo 仅能使用系统字体族。
  - `word-spacing`：已解析到 `NativeBlock.WordSpacing`/`NativeSpan.WordSpacing`，MyGo Span/Text 没有词间距属性。
  - `text-align-last`：已解析到 `TextAlignLast`，MyGo 只有整段对齐，没有末行对齐。
  - `hyphens`：已解析到 `Hyphens`，MyGo 文本排版不提供 CSS 自动断词控制。
  - `white-space`：已解析到 `WhiteSpace`，抽取文本时对 `pre`/`pre-wrap`/`pre-line`/`break-spaces` 保留空白与换行，但 `nowrap` 禁断行排版未实现。
  - `vertical-align`：`super`/`sub` 映射到上/下标并绘制；`middle`/`top`/`bottom`/`text-top`/`text-bottom` 与长度值仅解析存档。
  - `text-decoration`：`underline`/`line-through` 绘制；`overline` 仅解析存档（MyGo Span 无上划线）；装饰颜色/线型不单独绘制。
  - `font-variant: small-caps`：尽力通过 `smcp` 特性绘制，缺少该特性的字体不会合成小型大写。
  - `page-break-before/after/inside`、`break-before/after/inside`：已解析到块字段，分页器未强制断页/避断。
  - `float`：图片按 `left`/`right` 近似对齐绘制；非图片块的浮动布局未实现。
  - `border`/`padding`：块级 padding 与统一边框（取各边最大宽度/首个颜色）近似绘制；逐边不同样式（dashed/dotted/double 等）未分别绘制。
  - `list-style-position`：已解析，列表标记固定绘制在正文外侧位置；`list-style` 仅解析 type/position，未处理图片标记。
  - `::first-letter`/`::first-line`：选择器解析与 `cssSheet.computePseudo` 可用（测试覆盖），首字下沉/首行独立样式 UI 未绘制。
  - `background` 简写：仅提取颜色，背景图片/渐变忽略。
  - `margin-left`/`margin-right` 已尽量应用；行内 `font-size` 仍只作用于块级 `FontScale`，未做逐 span 字号。
- 性能与安全：右端复合选择器分桶索引（id/class/tag/universal），5 万节点章节样式计算测试（50k 节点约 0.17s，上限 5s）与基准通过；规则数上限 20000、单样式表 2 MiB、单次章节解析总量 8 MiB、选择器 1024 字节/32 个复合选择器、单规则声明 512 条、@import 深度 8 且检测环。

## 阶段 4：嵌入字体

- [x] 解析 `@font-face`（`font-family`、`src: url()` 指向 manifest 中的 TTF/OTF/WOFF/WOFF2，以及 `font-weight`/`font-style`）。阶段 1 的去混淆字节在这里可用。
- [x] 先调研 MyGo v0.11.1 的字体注册 API（如支持运行时注册字体数据）。若不支持，在本文件里记录结论并提出替代方案，**不要修改 vendor 或上游代码**。WOFF/WOFF2 需要纯 Go 解码（评估依赖并登记）。
- [x] `font-family` 回退链：书内字体 → 通用族映射（serif/sans-serif/monospace）→ 用户字体。设置项"使用书内字体"开关。
- [x] 测试：字体解析、去混淆后加载、回退链选择。

阶段 4 完成。实现说明（MyGo v0.11.1 字体能力调研结论与格式决策）：

- **MyGo 字体 API 结论**：`ui.RegisterFont(data, family)` 经 `internal/text.RegisterAppFont` 注册到进程全局的 `Shared()` 文本系统（内部互斥锁串行化，相同数据+相同 family 重复调用为 no-op，数据须保持不可变），并通过 `appFonts` 同步给之后创建的窗口/Tester 文本系统；`ui.FontFamilies()` 返回应用注册族（`Registered=true`）加系统族，两者均无主线程限制说明且实现线程安全。MyGo **没有注销 API**（已向上游提交 issue https://github.com/egoist/mygo/issues/4224 申请 `UnregisterFont` 或可释放的注册句柄；上游支持并单独验证 MyGo 升级后应改为关闭书籍时释放字体），因此阶段 4 在 render 层设置进程级 128 MiB 已注册书内字体字节预算（按注册名+数据 SHA-256 去重，超限后跳过并回退），且单个字体限制 16 MiB。MyGo 接受 TTF/OTF/TTC（Core Text `CTFontManagerCreateFontDescriptorsFromData`、DirectWrite 内存字体加载器、Pango/fontconfig），不接受 WOFF/WOFF2，需要先解包为 sfnt。
- **同 family 多字重**：MyGo 支持把同一 family 的多个字体文件注册到同一 family 名；macOS Core Text 从字体的 OS/2/head/fvar 读取 weight/italic 并按样式评分选择，DirectWrite/Pango 由系统字体栈选择，浏览器端由 `faceDescriptorsOf` 从 sfnt 表推导 CSS descriptors。`ui.RegisterFont` 不接收 CSS `@font-face` 的 `font-weight`/`font-style` 描述符，所以字形选择依赖字体文件自身元数据；因此本阶段将同 family 的所有可用 `@font-face` 字面都注册到同一个隔离名（`eq-<书 SHA-256 前 12 位>-<规范化 family 名>`），未采用每 weight/style 单独注册名方案。
- **WOFF/WOFF2 决策**：WOFF 1.0 用标准库 `compress/zlib` 自行解包为 sfnt，校验头部/目录/表偏移与重叠/解压长度上限/每表校验和（head 按规范清零 checkSumAdjustment）/`totalSfntSize`，重算输出 head 调整和并排序表目录。评估了纯 Go 依赖 `github.com/andybalholm/brotli` + 自实现 WOFF2 `glyf`/`loca` 变换重建（还需处理变长整数、表目录变换、复合字形与 `hmtx` 变换），工作量与风险过大；本阶段**不支持 WOFF2**，未新增任何依赖，检测到 `wOF2` 魔数或 `format("woff2")` 提示时优雅跳过并继续下一个 src/通用族/用户字体。
- **安全与解析**：`src` 只允许 manifest 内相对 `url()` 与 `local()`（`local()` 通过 `ui.FontFamilies()` 映射已安装系统字体名，找不到跳过）；拒绝远程 URL、协议相对 URL、`data:` URL、越界路径、非 manifest 资源与非字体媒体类型。字体（含 WOFF 解码输出）先经 `golang.org/x/image/font/sfnt` 的 `Parse`/`ParseCollection` 校验并带 panic 恢复，失败跳过；阶段 1 去混淆后的字体字节经 `Publication.Resource` 直接可用于注册（测试覆盖 IDPF 去混淆→`sfnt.Parse`→注册）。
- **命名与回退**：`NativeBlock`/`NativeSpan.FontFamily` 输出隔离注册名或通用族；`font-family` 栈按序取第一个可用的书内字体，再映射通用族（`serif`/`sans-serif`/`monospace`/`system-ui`，`cursive`/`fantasy` 映射 `serif`），再否则输出空字符串由 UI 使用用户阅读字体。设置项 `reader.publisher_fonts` 为本机 `SetSetting` 设置（默认开、不参与同步），阅读设置面板开关切换后即时重建当前页；关闭时一律输出空字符串。注册在首次 `NativePage` 解析样式时懒触发并按 session/全局缓存。`unicode-range` 已解析存档，但 MyGo 不支持按 unicode-range 分面选择，未用于过滤字形。
- **测试**：`@font-face` src 顺序/format 提示/weight/style 解析；WOFF 1.0 往返、损坏输入（长度/校验和/zlib/解压超限/重叠/重复 tag）与 `FuzzWOFF`；TTF/OTF/TTC 直接校验与 WOFF2 优雅跳过；混淆字体去混淆后可被 `sfnt.Parse` 并在 render 中注册；两本书同名 family 命名隔离、多字面同注册名、字体栈回退链、`local()` 映射与缺失、恶意/非 manifest/非字体/远程/`data:` src 拒绝、128 MiB 总字节预算触发回退、关闭开关不注册；`ui.NewTester` 验证开关改变正文 `FontFamily` 与渲染 span 字体、MyGo `FontFamilies` 列出注册族；E2E 用嵌入字体书截图确认字体生效。

## 阶段 5：CJK 与双向排版

- [x] `writing-mode: vertical-rl`/`-epub-writing-mode`，以及 `page-progression-direction=rtl` 下翻页方向反转（左右键、点击区、多栏 spread 顺序）。
- [x] 竖排时的原生布局（MyGo 若无竖排能力，则按列切分逐字旋转排版的方案实现并测试；标点按竖排变体处理）。`text-combine-upright` 纵中横。
- [x] `<ruby>`/`<rt>`/`<rp>` 注音：NativeSpan 携带 ruby 文本，UI 在上方或右侧绘制。
- [x] `dir="rtl"`、`xml:lang` 和 `lang` 下的阿拉伯文、希伯来文对齐及双向文本。
- 测试：render 层断言；`ui.NewTester` 检查 rtl 翻页方向。

阶段 5 完成。实现说明（MyGo v0.11.1 能力确认、竖排 / 注音 / 双向方案与限制）：

- **MyGo 能力确认**：上游 issue https://github.com/egoist/mygo/issues/1304 确认 MyGo 没有竖排布局、vertical advance 或 text-combine 原语；同时在 go mod 缓存 mygo@v0.11.1 中确认可用能力：`ui.Shape(s, ui.Font)` 返回带 `X/Advance/Cluster/Runes` 的 `ui.Glyph`，`Painter.Glyphs` 可在任意基线/位置绘制；`Painter.Transform(t, ox, oy, fn)` 与 `ui.Rotation(90)` 可旋转绘制；`Element.Draw`/`DrawOver` 可自定义绘制；`ui.RichText` 支持行内 object（`Span.Text="\uFFFC"` + `ObjectWidth/ObjectHeight/ObjectDescent`）并经 `Element.DrawObjects(func(p, at, r))` 绘制；有 `Element.Direction(ui.RightToLeft)`、`Element.Lang`/`Span.Lang`、`Element.FontFeatures`（可请求 `vert`/`vrt2`）；`Span` 没有逐 span 的方向字段。未修改 MyGo 源码。
- **翻页方向与线性跳过**：`NativePage` 输出每页 `WritingMode` 与有效 `PageDirection`（spine `page-progression-direction=rtl`/`ltr` 优先；否则 `vertical-rl` 默认 rtl、`vertical-lr` 默认 ltr，其次 `direction: rtl` 兜底，默认 ltr）。`render.Session.NextLinear/FirstLinear/LastLinear/Linear` 基于阶段 1 的 `SpineItems.Linear` 在线性翻页中跳过 `linear="no"`，内部链接与目录仍可直接 `Move` 到这些 spine 项。UI 在 rtl 书中交换左右键（左键下一页）、交换左右点击区动作与底部栏翻转按钮，多栏 spread 视觉槽按从右到左映射到章节列（PDF/漫画 spread 位图同样反转），进度滑块显示值反向但标签与写回位置正确；Home/End 与滑块跳转同样跳过非线性项。页面左右点击区宽度限制为至多 32px，留在页边距内，避免遮挡正文链接。
- **竖排实现方案**：`ui/vlayout.go` 是纯 Go 竖排列布局器，`ui/native_vertical.go` 用 MyGo 自定义绘制分页显示。按字素簇切分（组合附加符/变体选择符/ZWJ/CRLF 聚类）；CJK 字符与假名直立逐字在列内从上往下排；列按页宽切分，`vertical-rl` 从右往左、`vertical-lr` 从左往右；拉丁/数字序列按 UAX #50 简化的 R 方向以 `ui.Rotation(90)` 顺时针旋转 90° 逐 run 绘制（标点/空格随 run 旋转）；CJK 标点优先映射到竖排呈现形式（，、。：；！？…—（）〔〕【】《》〈〉「」『』→ U+FE10..U+FE44），并在直立字符字体上请求 OpenType `vert` 特性；`text-combine-upright: all` 将短 span 合并为一格居中横排，`digits N` 将连续数字按 N 位分块合并为纵中横（超宽时缩小字号适配 1em 格）；段落首行缩进与基本禁则（行首闭标点可悬挂、行尾开标点随下一字换列）；竖排 ruby 注音绘制在基字右侧（多 rt 分层向右堆叠，长基字词组注音沿整组居中）；行距参数作列间距，布局后按最宽列（含 ruby 与标题）扩展列距；50k 字竖排布局实测约 12ms（测试上限 2s，另有 benchmark）。竖排页分页后支持单页/双页/三页 spread，槽位按翻页方向从右到左排列；可点击内部链接以透明绝对定位盒覆盖（`RoleLink`/Label，点击走 `handleLinkClick`，支持返回栈与目标页 `PageOfBlock` 定位）；图片块作为独立竖排页用 `Painter.Image` 居中绘制；表格在竖排下退化为流式文本行。
- **竖排限制**：仅支持 CSS `writing-mode`/`-epub-writing-mode`/`-webkit-writing-mode`/`-ms-writing-mode` 的 `horizontal-tb`/`vertical-rl`/`vertical-lr` 及其 legacy 值；竖排表格不做单元格网格；竖排禁则与标点处理为常见标点表而非完整 JIS X 4051；`ruby-position` 未解析，竖排 ruby 固定右侧、横排固定上方；UAX #50 为简化分类（CJK 直立、拉丁/数字 run 旋转、其余直立）；竖排页内文字目前不进入系统可选文本/无障碍文本树（仅链接盒有 Label/Role）。若用户关闭竖排或强制横排，竖排书按横排阅读但仍保持其 rtl 翻页方向。
- **已知限制（本次未修）**：全角字符的 `text-combine-upright`（如「二〇」）缩放过小，看起来像注音；横排 ruby 宽于基文字时不允许悬挂到相邻假名上，会在基字两侧产生空隙（如「東 京」「 桜 。」）。
- **Ruby 注音**：`NativeSpan` 增加 `Ruby []string`（每个元素一层 `rt` 文本，基字在 `NativeSpan.Text`）。`internal/render/ruby.go` 递归解析 `<ruby>`/`<rb>`/`<rt>`/`<rp>`/`<rtc>` 与嵌套（含嵌套内联加粗/斜体等样式、嵌套 `<ruby>`），`<rp>` 内容完全丢弃，`<rtc>` 按顺序与前面的多个 `<rb>` 配对，同一基字多个 `<rt>` 保留为多层，内联标签样式（strong/em/code 等）保留在基字 span 上。横排 UI 将 ruby span 转为 `ui.Span` 行内 object（`ObjectWidth` 取基字与最宽注音宽度、`ObjectHeight` 含注音层高度、`ObjectDescent` 保留基字下伸），`DrawObjects` 用 `ui.Shape`/`Painter.Glyphs` 绘制基字与居中小字号注音；因 object 撑高行盒，横排行高自动为注音预留空间（测试断言单层/多层 rt 行高增加）。竖排布局把注音放在基字右侧。
- **双向文本**：CSS 解析 `writing-mode`/`text-combine-upright`，HTML `dir="ltr|rtl|auto"`（`auto` 用首个强方向字符启发式）、`lang` 与 `xml:lang` 作为呈现提示按层叠应用（作者 CSS `direction` 覆盖 `dir`），`direction`/写作模式/语言/line 继承并传播到 `NativeBlock`/`NativeSpan` 的 `Direction`/`Lang`/`WritingMode`/`TextCombine`。UI 对 `Direction=="rtl"` 的块设置 `Element.Direction(ui.RightToLeft)`、设置 `Element.Lang`/span.Lang，文本对齐按物理 left/right 与元素方向换算（`textAlignForDir` 补偿逻辑 Start/End）；阿拉伯文/希伯来文段落右对齐，混排 LTR run 由 MyGo 的双向算法保持正确；界面自身方向不受影响。
- **设置**：Aa 阅读设置面板新增「书写方向 / Writing Mode」三态分段控件：跟随书籍（默认）/ 强制横排 / 强制竖排，补中英文 i18n。状态以 `auto`/`horizontal`/`vertical` 保存在同步设置 `reader.writing_mode`（`SetSyncedSetting` 写入 outbox，随 `reader.theme`/`reader.font_scale` 等阅读样式一并同步）；读取时若 `reader.writing_mode` 缺失或为空且旧的同步键 `reader.vertical=="1"`，视为 `vertical`（旧键保留不删除），首次用户改动才写入新键。`applySyncedStyle` 同时读取 `reader.writing_mode`，同步合并后正在阅读的书会立即切换横/竖排并重建当前页。强制模式只改变排版方向，不改变书籍的翻页推进方向。
- **测试**：`internal/render/cjk_test.go` 覆盖 ruby 解析（rp 丢弃、多个 rt、rtc、嵌套加粗与嵌套 ruby）、dir/lang/xml:lang/`dir=auto`/CSS `direction` 覆盖、writing-mode 与 page-progression 判定表及真实竖排 EPUB、spine linear 跳过与直接 Move 到非线章节。`ui/vlayout_test.go` 覆盖标点映射、列切分与按页宽分页、拉丁旋转与 tcy（all/digits 2）、竖排 ruby 宽度、50k 字性能（约 12ms）与 benchmark、竖排翻页导航。`ui/ruby_test.go` 覆盖横排注音预留行高、多层 rt、DrawObjects 与 rune 偏移。`ui/rtl_test.go` 覆盖 rtl 书左键/左点击区前进、右键/右点击区后退、spread 从右到左、滑块反向、linear=no 跳过但链接/目录可到达、竖排内链点击与三态本地设置。`ui/direction_test.go` 用像素左右墨迹验证 RTL 右对齐与 LTR 左对齐。`ui/cjk_e2e_test.go` 在真实桌面窗口用自动化打开竖排日文书、ruby 书与阿拉伯语书截图验证（截图仅放临时目录）。

## 阶段 6：固定版式（FXL）

- [x] `pre-paginated` 文档读取 `<meta name="viewport" content="width=..,height=..">`（SVG 用 viewBox），按原始坐标系渲染：块的 `position: absolute` 和 `left/top/width/height` 映射到页面坐标。UI 等比缩放整页，不重排，支持 `page-spread-*` 与 `rendition:spread` 双页。
- [x] SVG 内容文档整页渲染。
- [x] 测试：坐标映射和缩放计算的单元测试；spread 配对测试（含 rtl）；快速路径单图识别、背景图解析、z-index 排序、viewport 各分隔符/缺失/非法值/SVG viewBox；UI spread 配对表驱动与缩放、固定/流式混排切换、`ui.NewTester` 按 spread 翻页、内部链接/TOC 定位；真实窗口截图验证漫画双页（rtl）、绘本单页与 SVG 页。

阶段 6 完成。实现说明与限制：

- **有效版式与视口**：`SpineItem.EffectiveLayout()` 按 itemref 覆盖 ?? 全局 `rendition:layout` ?? `reflowable` 判定；`NativePage.Fixed`（`render.FixedLayout`）携带视口、`Guessed`、有效 `rendition:spread` 与 `page-spread-*`。XHTML 视口回退链：`<meta name="viewport">`（大小写不敏感，兼容空格/逗号/分号与 px，解析 width/height，非法或缺项继续回退）→ 逐项/全局 `rendition:viewport` → 首张图片固有尺寸（`image.DecodeConfig`/SVG viewBox）→ `1200×1600` 并标记 `Guessed=true`。SVG 内容文档优先 viewBox，再 width/height，缺失时同链回退。
- **渲染路径**：页面主体只有一张图（`img` 或 `svg>image`，允许包在 div 等容器中）时走快速路径，解码为 `NativePage.Image` 并由 UI 复用 PDF/CBZ 位图与 spread 绘制。一般路径在渲染层解析 CSS `position`、`left/top/right/bottom`、`width/height`、`z-index`、`background-image`/`background` 的 `url()`，输出 `NativeBlock.Fixed`（`FixedBox`，px/%/em 等相对视口，支持 right/bottom 与 left+right/top+bottom 拉伸）；背景图经 manifest `loadNativeImage` 读取作为底层位图；块按 z-index 稳定排序（负 z 在流式内容下，正 z 在上）；普通流块以视口宽度为列宽排版。UI 用 MyGo `Absolute/Left/Top/ZIndex` 在缩放后的页面盒子内定位，整页等比缩放（保持宽高比不重排），文字按 CSS px × 缩放比例绘制。SVG 内容文档用现有 `sanitizeSVGBytes` 清理后作为整页 SVG 图片块渲染，脚本仍被剥离。
- **Spreads 与导航**：`rendition:spread` 的 `none/landscape/portrait/both/auto`（`auto`/缺省按横屏规则）与阅读视口横竖方向决定单双页；按 `page-spread-left/right` 配对，`center` 或冲突项单独成页；LTR 首项 `page-spread-right`（显式第二物理槽）左槽留空，RTL 镜像；RTL 双页第一阅读页在右槽。固定页与流式章节在章节边界切换模式、不跨模式配对。键盘/点击区/底部按钮按 spread 前进；进度滑块、TOC 与内部链接仍按每个 spine 项一页定位。新增同步设置 `reader.fixed_fit`（`page` 适应页面默认 / `width` 适应宽度并纵向滚动；用 `SetSyncedSetting` 写入 outbox 并 `kickSync`，与 `reader.columns`、`reader.writing_mode` 一致，`applySyncedStyle` 会读取远端变化并刷新已打开的固定版式书），Aa 面板在固定页显示「适应页面/适应宽度」切换。
- **限制**：固定布局仅实现相对视口的 absolute/fixed 简化坐标与同层 z-index 近似，不支持 CSS transform/rotate/filter、完整 stacking context、clip-path、固定布局 float、relative/sticky 偏移；绝对容器内多个子块用估算行高纵向叠放；background 仅支持 manifest 图片并整页铺满，不解析 `background-size/position/repeat`，渐变仍忽略；固定字号解析 px/pt/em/rem/%/关键字但 em 未按父级精确级联；固定页画布默认白底，publisher 配色仍受 `reader.publisher_styles` 对比度策略约束；SVG 内容文档内的 `<image>`/外部资源按既有安全策略剥离，仅渲染清理后的矢量图形与文本。
- **安全**：固定页图片/背景/SVG 仍只经 manifest 与 `resolveEPUBPath`/`os.OpenRoot` 读取，单资源 16 MiB 上限与可读媒体白名单不变；SVG 继续剥离 script/foreignObject/iframe/object/embed/style、事件属性与外部 href。未新增依赖。测试夹具由 `internal/testutil/fxl.go` 程序化生成（漫画型 RTL FXL、绝对定位绘本型 FXL、SVG 页、固定/流式混排）。

## 阶段 7：多媒体与无障碍

- [x] MathML：优先使用 `alttext` 属性或 `<annotation encoding="application/x-tex">`/`text/plain`，否则线性化（`mfrac`→`(a)/(b)`、`msup`→`a^b`、`msub`→`a_b`、`msubsup`、`msqrt`→`√(x)`、`mroot`、`mover`/`munder`/`munderover`、`mfenced`、`mtable` 按行、`mi/mn/mo/mtext/ms/mspace`，含嵌套）。基础二维排版已实现：分数、上下标、根号、定界符、上下限的行内 `DrawObjects` object 与 `display="block"` 独占一行居中；其余结构回退线性文本。全文搜索与 AI 上下文（`epub.Text`）使用线性化文本。
- [x] `<audio>`/`<video>`：调研 MyGo v0.11.1 媒体能力（见下）；解析 `<source>` 多候选、poster、controls，只取 manifest 内资源，按 MyGo 支持格式选择第一个可播放 source；原生播放/暂停、进度、时长、视频 poster，忽略 autoplay；关闭书籍时停止并释放播放器、清理临时文件。MyGo 不支持的格式/缺失资源/打开失败显示占位卡片（标题、原因、时长若可知、"在系统播放器中打开"导出临时文件后交系统打开）。媒体单文件上限放宽为 512 MiB（非媒体仍 16 MiB）。
- [x] Media Overlays（SMIL）：完整解析 `seq`/`par`/`text(src#frag)`/`audio(src, clipBegin, clipEnd)`、`epub:textref`、嵌套 `seq`，时钟值支持 `hh:mm:ss.fff`、`mm:ss`、`Ns`、`Nms`、`Nmin`、`Nh`、纯数字；手动深度受限遍历防超深/损坏输入；每个 `par` 的 fragment 经 `AnchorBlock` 映射到 `NativeBlock` 索引；读取 `media:active-class` 作为高亮提示。MyGo `audio.Player` 支持 seek/Position/Duration，因此实现完整朗读模式：播放/暂停、按 par 前进/后退、clipEnd 切段、自动高亮当前块、自动滚动/翻页、跨章连续（假音频后端状态机测试 + UI 测试 + 真实窗口截图）。限制见下。
- [x] 无障碍元数据：解析并暴露 `schema:accessMode`、`accessModeSufficient`、`accessibilityFeature`、`accessibilityHazard`、`accessibilitySummary`、`dcterms:conformsTo`、`a11y:certifiedBy`、`a11y:certifierCredential`、`a11y:certifierReport`、`schema:accessibilityAPI`、`schema:accessibilityControl`；书籍信息弹窗（书架/阅读器更多菜单）按 W3C Accessibility Metadata Display Guide 分组（阅读方式、视觉、朗读与听觉、导航、危险提示、认证与规范、其他、摘要）本地化展示（中英文）。
- [x] 原生控件无障碍：图片块（含固定版式页）`RoleImage`+`Label(alt)`；公式块/含行内公式的文本 `Label(线性化公式)`；音视频卡片、播放/暂停按钮、进度滑块与 fallback 按钮均有 `Role` 与本地化 `Label`。
- [x] 测试：MathML 线性化表驱动（每类元素、嵌套、alttext/annotation 优先级、超深降级）；二维布局几何与绘制墨迹；音视频 source 选择、manifest 限制、降级路径、UI 控件状态（假音频/视频后端）、no-autoplay、poster、真实 WAV 解码时长；SMIL 时钟值表驱动、嵌套、损坏/深嵌套/越界引用、par→块映射、`FuzzSMIL`；朗读状态机（假音频后端：clipEnd 切段、跨章、跳过无音频 par、Prev/Next/Pause/Close）与 UI 集成；无障碍元数据解析与书籍信息弹窗分组显示（`ui.NewTester` 中英文）；`ui.NewTester` 无障碍标签断言；真实桌面窗口截图（公式页、音视频控件页、朗读高亮页、书籍信息无障碍部分）。

阶段 7 完成。实现说明（MyGo v0.11.1 媒体能力调研结论与限制）：

- **MyGo 媒体能力结论**：`github.com/egoist/mygo/audio` 是纯 Go 混音与输出层（WAV 内置；`audio/mp3`、`audio/aac`、`audio/mp4`、`audio/vorbis`、`audio/flac` 通过 blank import 注册纯 Go 解码器；Opus 不支持），接收 `io.ReadSeeker`，`OpenStream(r)` 返回 `*audio.Player`，支持 `Play/Pause/Stop/Seek(time.Duration)/Position()/Duration()/Playing()/OnEnd/Close`，`Close` 关闭底层的 `io.Closer`；macOS AudioQueue/Windows/ALSA 输出经 clean `purego` 动态调用，不需要 cgo，无输出设备时仍按时推进并可由 `Err()` 查询原因。`github.com/egoist/mygo/ui/video` 通过系统媒体框架（macOS AVFoundation/Windows Media Foundation/Linux GStreamer/浏览器）播放，`OpenData([]byte)`/`OpenURL(url)`/`Open(path)` 返回 `*ui.VideoPlayer`，支持 `Play/Pause/Seek/Position/Duration/Playing/Ended/Ready/Err/Close/SetVolume/SetLoop`，`ui.Video(c, player)` 渲染画面；依赖 `purego`（无 cgo），系统编解码器决定格式支持（MP4/MOV H.264/AAC 各平台通用；WebM/Opus 不保证），`OpenData` 会占用用户内存流。MyGo 没有内置 Audio/Video 控件 UI（仅 `ui.Video` 画面元素），播放控件由本应用自绘原生 Button/Slider 并用 `Session.OnClose` 生命周期清理。由于 `audio.Player` 支持 seek/位置查询，朗读模式完整实现而非仅解析。
- **音视频实现**：`publication.MediaResource/CopyMedia` 允许 manifest 中 `audio/*`/`video/*` 单文件至 512 MiB（非媒体仍 16 MiB、非媒体总展开 512 MiB、媒体总展开 512 MiB、zip 扫描绝对上限 1 GiB）；`render.Session.MediaFile` 流式解压到会话临时目录（0700/0600），关闭会话时先执行 close hooks（释放播放器/朗读控制器）再删除临时目录。`render` 解析 `<audio>`/`<video>` 时忽略外部 URL、未登记资源、与元素不匹配的媒体类型，仅保留 manifest 支持格式候选并按顺序尝试；`<audio>` 首次渲染即打开（不播放）取得时长，`<video>` 在点击播放前只显示 poster/占位，不调用 `ui/video` 直到用户点击，打开后先 `Pause` 再 `Play` 保证无 autoplay；失败/不支持（如 `audio/opus`、`video/webm`）显示 fallback 卡片并经 `Session.MediaFile`+`Context.OpenURL(file://…)` 交系统播放器。限制：不支持 Opus/WebM 内置解码；视频候选仅 MP4/QuickTime/M4V/MOV；视频时长在首次打开前未知（显示 0:00）；poster 仅支持位图 manifest 资源（SVG poster 忽略）；未提供音量/静音/循环控件；播放器错误在 UI 帧检测后转 fallback。
- **SMIL/朗读**：`ParseSMIL` 支持 `seq/par/text/audio`、`epub:textref` 继承、嵌套 seq、完整时钟值语法，深度 64、token 上限，拒绝坏时钟、clipEnd<clipBegin、外部/越界/未登记/非 HTML textref、非 manifest/非 audio 的 audio src；`MediaOverlayForSpine` 解析并缓存，`Session.ReadAloudTimeline` 将 fragment 映射到 `NativeBlock` 索引（复用 `AnchorBlock` 的锚点收集逻辑）并跨章展开；`media:active-class` 保存在 `Metadata.MediaActiveClass`/timeline 仅作提示，高亮用主题强调色绘制（覆盖背景）。朗读控制器以约 60ms 帧轮询 `Position()` 与 `clipEnd`（不是采样级精确切音），跨章按 spine 顺序连续；无音频的 par 播放时跳过；打开书籍后从当前章第一个叠层 par 开始；退出/关闭书籍/会话关闭时停止并释放音频；界面无朗读语速/音量设置。测试用假音频后端验证状态机，另以真实生成 WAV 验证 `realAudioBackend` 打开/时长/Seek。
- **MathML 限制**：线性化覆盖阶段要求的全部元素与嵌套，`ms` 加引号、`mspace` 输出空格、`mtable` 单元格以 ` | ` 连接且行换行；`alttext` 优先于 `annotation`，annotation 仅使用 `application/x-tex` 和 `text/plain`，其它 encoding 忽略并回退 presentation 线性化。二维布局仅覆盖常见结构（分数、上下标/次幂、根号、定界、上下限、行；`mtable` 等回退线性文本），不解析 MathML 字体/色彩/`mathvariant`/`displaystyle` 细节；公式不参与正文断行，作为单个行内 object 参与 MyGo `RichText` 布局；公式页 `display="block"` 居中独占一行；`math` 无 `display` 属性按块级处理。
- **无障碍元数据/书籍信息限制**：`library.BookInfo` 对 EPUB 重新打开文件读取元数据（非 EPUB 或云端未下载书籍仅显示基础书目字段，无障碍为空显示“未提供无障碍元数据”）；分组为视觉/朗读与听觉/导航/危险/认证/其他/摘要的启发式归类，未识别的 code 原样显示；书籍信息弹窗内容超出高度时滚动显示（截图为首屏知识卡片，其余分组可滚动查看）。依赖新增仅为 MyGo 既有纯 Go 解码器（见 `AGENTS.md` 安全与第三方代码），未引入 JS→Go 桥接或外部媒体测试文件。

## 阶段 8：精确定位（EPUB CFI）

- [x] 实现 EPUB CFI 的生成与解析（`epubcfi(/6/4!/4/2/1:10)`，含范围 CFI），映射到 `NativeBlock` 索引和字符偏移。
  - 完成：新增 `internal/epubcfi`（CFI 1.1 解析/序列化/比较、OPF spine 路径、`x/net/html` DOM 生成与解析、UTF-16 偏移、ID/文本断言纠偏、转义、范围 CFI、时间/空间偏移解析、合法性与往返测试及 `FuzzParseCFI`）。`NativeBlock.CFI/CFIEnd` 记录完整 CFI 起止；`render.Session.LocatorAt(block, runeOffset)` 与 `Resolve(cfi)` 实现双向映射，覆盖 ruby（仅基字）、MathML 线性化（无 DOM 源的生成符号回退公式元素）、表格单元格、列表（不包含生成的编号前缀）、脚注 aside 跳过、竖排与固定版式（固定页 CFI 指向 spine 项）；内容插入段落时通过 `id` 断言纠偏，缺失 ID/文本不一致解析失败由调用方回退 `spineIndex`。测试：`internal/epubcfi/{cfi_test,dom_test,fuzz_test}.go`、`internal/render/cfi_test.go`。
- [x] `core.Locator` 增加节内位置（向后兼容旧值，同步协议字段只增不改）。阅读进度、书签、笔记都使用节内位置，重开时恢复到块级位置。
  - 完成：`Locator` 复用现有 `cfi`/`href`/`spineIndex` JSON 字段（旧 JSON 无 `cfi` 正常读取并按 `spineIndex` 回退；字段只增不改），未新增迁移/列（locator 均存现有 JSON 列）。`LocatorAt` 生成 CFI 与按全书字符数计算的 `percent`（旧节索引比例保留为无字符统计时的回退）；`render.Open` 用 CFI 恢复 `(spine, block, runeOffset)` 并暴露 `Session.RestoreTarget`，CFI 失败回退 `spineIndex`。UI 在翻页/滚动停止/关闭时节流保存当前首个可见块/偏移，窗口尺寸与字号变化按锚点重新定位；书签、笔记、AI 引用（可选 `Citation.cfi`）、搜索命中均携带/定位精确 CFI；导出 Markdown `reader://open` 增加 `cfi` 查询参数、JSON 增加 `cfi` 字段（不删除旧字段）。同步：progress/bookmark/annotation 实体载荷携带 CFI（E2EE 同样加密），双设备收敛与加密测试覆盖；store 旧 locator 兼容测试覆盖。Web：`locator.ts` 同章节保留原 `cfi`/percent、换章清除，`cfi.ts` 子集解析并在 EPUB iframe 滚动，`locator.test.ts` 覆盖。
- [x] 更新 `AGENTS.md` 中"EPUB 只恢复章节"的表述。
  - 完成：更新为 CFI 精确定位、回退规则、同步/Web 行为与已知限制。
- [x] 测试：CFI 往返（含 spec 中的示例）、旧 locator 兼容、store 层迁移测试。
  - 完成：spec 示例/转义/范围/比较/非法输入/转义往返表驱动测试与 DOM 往返；`internal/store/cfi_test.go` 覆盖旧 JSON locator、CFI 往返与旧远端 op；`internal/sync/engine_test.go` 覆盖双设备 CFI 进度/书签收敛与 E2EE 密文检查；`internal/export/export_test.go` 覆盖 CFI 导出；`ui/cfi_reader_test.go` 覆盖分页/单栏/竖排重开恢复、尺寸/字号变化保位、书签/笔记/搜索精确跳转与进度节流。说明：未新增迁移或列（locator 均存现有 JSON 列），因此迁移列表无需变更，旧 locator 兼容性由新增 store 测试直接验证。

阶段 8 说明（实现细节与限制）：
- CFI 路径生成使用 `Package` 解析出的 `<spine>`/`<itemref>` 偶步位置（含 itemref `id` 断言）与内容文档根元素 `html` 下的步进；文本字符偏移按 EPUB 规范以 UTF-16 码元计，块内偏移按 Go rune 计并在边界转换。
- 块文本来源映射保留 DOM 原文中实际参与显示文本的节点；列表编号前缀、段落首行缩进、MathML 线性化生成的括号/运算符等非 DOM 原文内容不计入原文偏移（生成内容的 CFI 回退到所属元素/块起点）；whitespace 规范化保留逐 rune 来源映射；注释节点按 XML 规范忽略并与相邻文本合并为同一文本 chunk。
- 限制：MathML 二维布局的生成符号/表格分隔符无法逐字符对应 DOM 原文（CFI 回退元素/块起点）；固定版式页只恢复页面（spine 项），不声称固定页内逐字符定位；Web 仅实现元素步进、字符偏移与 ID 断言子集，不处理时间/空间偏移与范围结束点；单栏模式的段内滚动定位使用块级 `ScrollIntoView`，锚点偏移仍保存与恢复但不渲染段内精确滚动像素。

## 明确不做

- EPUB scripting（JS），原因是安全边界，见 `AGENTS.md`。
- DRM（Adobe ADEPT、LCP、FairPlay）解密。
