# 云同步安全审计与形式化分析

本文档给出云同步相关代码的威胁模型、安全性质、形式化证明思路、本次审计发现并修复的问题，以及仍存在的限制。**这不是机器验证证明**（未使用 TLA+/ProVerif/F*）：它是对照实现逐条建立的数学化不变量与归约论证，并配有回归测试。任何“确保没问题”的结论都只在第 2 节的假设成立且第 7 节的残余风险可接受时成立。

## 1. 范围与资产

纳入范围：
- 桌面客户端：`internal/sync/`（HLC、信封加密、push/pull 引擎、HTTP 客户端）、`internal/store/`（outbox、实体合并、迁移）、`ui/account.go`（登录、E2EE 启停/解锁、同步循环控制、设备管理、书籍上传开关）。
- Worker：`server/src/auth.ts`（验证码、会话、refresh 轮换、设备、密钥封装存储）、`sync.ts`（push/pull、HLC/LWW）、`books.ts`（R2 书库）、`cleanup.ts`、`index.ts`（鉴权挂载、CORS）。
- Web 端同步调用：`web/src/app.ts`（登录、拉取、进度/书签/笔记/删除/上传的 push）。

资产：
1. 同步操作载荷中的用户内容：书名/作者、进度、书签/笔记、标签、书架、会话消息、设置。
2. 书籍文件本体（R2）。
3. 登录凭据、会话 token、E2EE 主密钥与口令。
4. 同步数据的完整性、顺序与最终收敛性，以及账号/设备隔离和存储配额。

## 2. 威胁模型与假设

攻击者能力：
- 网络攻击者：可窃听、篡改、重放、丢弃请求，但不能破坏 TLS。
- 诚实但好奇的云服务端/存储管理员：按协议执行代码，但会读取 D1、R2、请求日志中的全部内容。
- 被吊销或被窃取 token 的设备：拥有有效凭据直到被吊销，只能访问自己所属账号。
- 未认证的外部用户：可通过公开接口尝试登录与猜测验证码。
- 本地攻击者/恶意软件：**不在**本模型保护范围内（本机 SQLite 中保存同步 token 与 AI Key）。

明确假设：
- A1 TLS：客户端到 Worker 的传输使用 HTTPS（本地开发可用 HTTP）。Worker 到 D1/R2 使用 Cloudflare 内部安全通道。
- A2 密码学原语：Argon2id、XChaCha20-Poly1305、SHA-256、系统 CSPRNG 满足标准安全假设；nonce 192 bit 随机且不重复。
- A3 设备诚实：已登录设备不会主动绕过客户端协议（例如故意把明文伪装成密文）。
- A4 口令强度与保管：用户选择足够高熵的 E2EE 口令，且攻击者不掌握本机内存中的明文密钥。
- A5 服务端密钥登记诚实：Worker 正确保存 `users.e2ee` 标志与 wrapped key，且不会在 E2EE 首次启用成功后再次覆盖密钥；完全恶意且能篡改服务端代码/数据库的服务器可以拒绝服务、回滚、扣留操作，见第 7 节。
- A6 E2EE 激活流程：首次启用 E2EE 时 Worker 删除历史明文 ops/entities，桌面端随后生成并上传本机全部已同步实体的加密快照；E2EE 保护这份快照及之后的载荷。
- A7 书籍文件不在 E2EE 范围内：R2 中上传的书籍文件是原始字节，服务端可见。
- A8 设备 ULID 唯一：每台设备本地生成随机 ULID，HLC 的 `@device` 后缀在设备间不碰撞的概率可忽略。

## 3. 证明目标

- **P1 认证与账号/设备隔离**：任何 `/v1` 受保护请求只可能读写 token 所属用户、且所属设备未被吊销的数据；不同用户即使使用相同 `device_id` 也互不影响。
- **P2 登录验证码安全**：没有邮件通道或显式开发开关时不能获取验证码；验证码一次性、限时、限尝试次数、请求有每邮箱频率上限。
- **P3 E2EE 机密性与完整性**：启用 E2EE 后，服务端从 push 请求/ops 日志中只能得到 `(v,n,c)`、HLC、实体类型/ID 等元数据，无法得知载荷内容；对密文/nonce/op_id/版本的任意篡改会被客户端检测并拒绝。
- **P4 Refresh token 与会话生命周期**：token 至少 256 bit 随机；服务端只存哈希；refresh 轮换且检测复用并吊销设备；设备吊销立即让该用户的该设备所有会话失效但不影响其他用户/设备。
- **P5 同步完整性与收敛性**：在诚实客户端且操作格式合法的前提下，push 幂等、pull 游标不丢失、实体按 HLC 全序 LWW 最终收敛到同一状态。
- **P6 书籍存储隔离与配额**：R2 对象键按 `user_id` 隔离，用户不能通过 hash 访问他人书籍；大小和格式受限，落盘前校验 SHA-256。

## 4. 形式化定义与证明

记 `Seal_K(aad,m)` 为 XChaCha20-Poly1305 加密，nonce 随机 192 bit，AAD 为 ASCII `op_id`；信封为 `(v=1,n,c)`。客户端本地状态为有限映射 `S: (entity, entity_id) -> (hlc, payload)`，HLC 字符串按字典序构成全序 `≺`（物理毫秒-逻辑计数-`@device` 保证同一设备单调，设备后缀打破跨设备并列）。

### 定理 1（E2EE 机密性与不可伪造性）

设账号 E2EE 激活且 `n != ""`；服务端不知道 master key `K` 与口令 `P`。给攻击者 `(P 的包裹记录, key_check, ops 日志)`，则：
1. 在 XChaCha20-Poly1305 为 IND-CCA/INT-CTXT 安全、nonce 无碰撞（概率界 `≤ q² / 2¹⁹³`）下，攻击者无法区分任意两个等长载荷的密文，也无法构造新的合法密文（除重放已存在的 `(op_id, env)`，而 AAD 绑定使同一密文不能移用于另一 `op_id`）。
2. 恢复 K 需要猜中口令或恢复 256 bit 随机 master key；对包裹密钥的离线猜测需要计算 `Argon2id(P, salt, t=3, m=64MiB, p=2)` 后解开 AEAD，其代价受口令熵与 Argon2id 成本约束。`key_check = SHA-256("emberquire/key-check" || K)[:16]` 在随机预言机假设下不泄露 K，仅用于本地拒绝错误口令。

证明要点：
- 客户端 `Key.Seal` 每次生成新 192-bit nonce（`crypto/rand`），密文与 nonce 都 base64 编码进入信封；`Key.Open` 先校验 `v==1` 与 nonce 长度 24，再调用 AEAD Open，AAD 固定为 `op_id`。因此修改 `v`、截断/翻转 `n` 或 `c`、把信封移到另一个 `op_id` 都会以压倒性概率使 Open 失败，除非伪造 AEAD tag。回归测试 `TestEnvelopeAuthenticity` 覆盖了错 AAD、错 key、篡改密文/nonce/version。
- `WrapKey` 用随机 16 字节盐（`ui.e2ee` 生成并上传 base64）和 Argon2id 派生 KEK，再以 XChaCha20-Poly1305 加密 32 字节随机 master key，AAD 固定为 `emberquire/master-key`；`UnwrapKey` 错误口令无法通过 AEAD。
- 服务端 `WireOp.payload` 为 `Envelope`，`sync.ts` 只解析 `v/n/c` 字段并原样存储/转发，不解析业务 JSON；E2EE 账号下服务端拒绝 `n==""` 的明文 push（409 `e2ee_required`）。客户端 `ui.prepareSync` 在启动同步引擎前先读取 `/account/key`：若 `e2ee=1` 而本地无解锁密钥则停止引擎并提示解锁；`startSync` 另设 `e2eeEnabled && syncKey==nil` 的防御性拒绝。登录成功与启动恢复都走 `prepareSync`，不再先启动明文引擎（修复了审计发现的严重问题，见第 5 节）。
- 范围限制：A7 规定书籍文件不在定理 1 的密文集合内；A6 规定快照只覆盖启用设备当时本机已有的数据，启用前尚未同步到该设备的其他设备离线改动不会自动进入快照。

### 定理 2（认证、会话与设备隔离不变量）

定义不变量 I：
- 对任意通过 `requireAuth` 的请求 r，存在 sessions 行 `s` 与 devices 行 `d` 满足：`s.id = SHA256(token)`、`s.revoked = 0`、`s.access_expires_at > now`、`d.id = s.device_id`、`d.user_id = s.user_id`、`d.revoked = 0`；且 `c.get("user") = (s.user_id, s.device_id)`。
- 对 `/sync/push`，请求体 `device_id == user.deviceId`、每个 op 的 `device_id == user.deviceId` 且 `hlc` 以 `@user.deviceId` 结尾；devices 查询带 `user_id` 条件。
- 对 `/devices/:id/revoke`：仅当目标设备属于当前用户且不是当前设备时成功；成功后该 `(user_id, device_id)` 的 devices 与 sessions 均置 `revoked=1`。
- 对 `/books/:hash` 的读写：仅使用当前认证用户的 `books/${user.id}/${hash}` 作为 R2 键，hash 必须匹配 `^[0-9a-f]{64}$`。

证明（对请求序列归纳）：
- 基础：新会话只在 `/auth/verify` 中创建；此时设备行以 `(user_id, id)` 为复合主键 upsert，若该用户该设备已被吊销则在创建前返回 403 `device_revoked`；token 是 32/48 字节 CSPRNG 随机值的十六进制串，数据库仅保存其 SHA-256，故由数据库内容反推 token 不可行。
- 归纳步：
  - `requireAuth` 每次请求重新从 D1 读取 session 与 device，并以 `d.user_id = s.user_id` 关联；吊销任一设备会把该用户该设备所有 sessions 标为 revoked，因此吊销后的下一次请求不满足 I。跨用户使用相同 `device_id` 在复合主键下是不同行，删/吊销/查询均按 `user_id` 限定，不能互相影响（修复前全局主键会造成跨账号覆盖与吊销串扰，见第 5 节）。
  - refresh 只按 refresh token 的 SHA-256 查找未过期未吊销 session；成功后同时轮换 access/refresh hash 并推进 `access_expires_at/expires_at`；若命中 `prev_refresh_hash`，则把该 session 所属 `(user_id, device_id)` 的 devices 与 sessions 全部吊销。由于 `id` 也轮换为新的 access hash，旧 access token 立刻失效。
  - push 的设备与 HLC 后缀检查保证一个用户不能以另一设备身份写日志；这一检查发生在写入 ops 之前，失败请求不产生任何写入。
  - R2 路径由认证用户 ID 拼接，其他用户的 hash 即使已知也映射到不同键；每个请求的配额计算与写入都以 `user_id` 为条件。
- 由此 P1、P4、P6 得证。

### 定理 3（登录验证码安全性）

在部署配置未设置 `DEV_CODES=1` 时：
1. 若未配置 `RESEND_API_KEY`，`/auth/code` 在生成/保存验证码之前返回 503 `email_not_configured`，不产生可用于登录的秘密。
2. 若已配置邮件 key，验证码为 6 位随机数，数据库只保存 `SHA256(code || email)` 与 10 分钟过期时间；单个验证码最多 5 次尝试，成功后立即删除；同一邮箱每小时最多 5 次请求（`auth_requests` 计数，独立于可选 RATE 绑定）。
3. 配置 `DEV_CODES=1` 时才会在缺少邮件 key 或发送失败时返回 `dev_code`，该配置仅供本地开发和测试（测试 env 默认开启，`npm run dev:server` 显式传入）；生产部署若误设为 1 则等同于关闭邮箱验证，必须在发布检查中禁止。

证明：未配置邮件且未开启开发开关时，路由在写 `auth_codes` 前返回，攻击者无法得到 `code`；开启邮件时，猜中 6 位码而不超过 5 次尝试的概率至多 `5 / 10^6`（再加上每小时最多 5 次请求的在线界），且有效期 10 分钟。验证码哈希带 email 盐定域，防止跨账号搬用。实现上若邮件发送失败且非 dev 模式会删除刚写入的验证码记录。

### 定理 4（同步完整性与最终收敛）

设所有操作通过 AEAD 校验与 JSON 解析（合法操作）。记每个实体的服务端胜者为 `W(e) = argmax_{op∈e} hlc(op)`，客户端 `applyOp` 仅在 `op.hlc > current.hlc` 时应用（相等时不应用），并在应用后记录 `markEntity` 与 `entities.hlc`。
1. **幂等性**：同一 op 重复应用不改变状态；服务端按 `(user_id, op_id)` 去重，push 重试不会产生重复日志。
2. **完整性**：E2EE 下客户端在 `openSeq` 阶段用 AEAD 校验每个 op；篡改或伪造的密文在进入 `ApplyRemote` 前失败；错误 `device_id`/HLC 后缀在服务端写入前被拒绝。
3. **收敛性**：push 响应返回服务端当前胜者作为 conflicts，客户端在 `FinishPush` 同一事务删除 outbox、推进游标到 `cursor` 并应用 conflicts；pull 按 `seq` 单调读取，`ApplyRemote` 在同一事务应用整批并设置 `next_seq`。若所有设备最终都同步到全部 op，则每台设备对实体 e 的状态等于 `W(e)` 的载荷（或删除墓碑），因为 HLC 全序且 LWW 规则在服务端与客户端一致，故状态相同。
4. **游标不丢失**：push 响应 `cursor` 是批次开始前的 seq，下一次 pull 会重新拉取自己刚推的 op；重放由幂等性吸收。pull 响应 `has_more` 驱动客户端循环直到耗尽。

注意：P5 以操作可正确解密且可解析为前提；如果服务端/网络注入无法解密的垃圾密文，引擎目前会返回错误而不推进游标（缺少设计文档中的“跳过坏 op”逻辑），这是可用性风险而非机密性/完整性破坏（见第 7 节）。

### 定理 5（清理与删除墓碑）

`runDailyCleanup` 只删除满足两个条件的 op：`created_at < now - 180d` 且 `seq <= floor(user)`，其中 `floor(user)` 是该用户所有 `revoked=0` 设备 `last_seq` 的最小值；当该用户没有活跃设备时视为可清理全部超过保留期的 op。因为每台活跃设备的游标不超过 `last_seq`，删除的 op 都已被该用户所有活跃设备拉取过；已吊销设备无法再拉取，不再阻塞清理。这样保留期内墓碑防止老设备复活已删数据，同时避免因全局最小值或吊销设备导致日志无限增长。

## 5. 本次审计发现并修复的问题

| 编号 | 级别 | 问题 | 修复 | 测试 |
|---|---|---|---|---|
| F1 | 严重 | 账号启用 E2EE 后，新登录/重启/未解锁时客户端可能以明文模式启动同步引擎；Web 端也始终推送 `n=""` 明文；Worker 不拒绝 E2EE 账号的明文 push。 | Worker `/sync/push` 检查 `users.e2ee`，发现 `payload.n==""` 返回 409 `e2ee_required`；桌面端 `prepareSync` 先读 `/account/key`，未解锁不启动引擎，`startSync` 再拒绝 `e2eeEnabled && syncKey==nil`，登录/启动均走 `prepareSync`；`syncNow` 给出解锁提示；`verifyCode` 重置 E2EE 状态。 | `server/test/sync.test.ts` e2ee；`ui/app_test.go` `TestE2EELockedAccountDoesNotStartPlaintextSync` |
| F2 | 严重 | 未配置 `RESEND_API_KEY` 时 `/auth/code` 无条件返回 `dev_code`，默认部署即可任意邮箱登录。 | 引入显式 `DEV_CODES=1` 开关；未配置邮件且非 dev 模式返回 503 `email_not_configured`；发送失败时删除验证码并返回 502；本地开发脚本显式传 `DEV_CODES=1`。 | `server/test/index.test.ts` dev 模式关闭测试 |
| F3 | 高 | `RATE` 绑定是占位符，默认部署下登录验证码请求无任何频率限制。 | 新增 `auth_requests` 表按邮箱 5 次/小时计数（与可选 RATE 叠加）；cleanup 清理过期计数。 | `server/test/index.test.ts` 限流测试 |
| F4 | 高 | `devices.id` 全局主键导致同一设备切换账号时 device 行串属、吊销串扰、旧 user 会话失效；吊销查询未按 user_id 限定。 | 迁移 `server/migrations/0002_auth_hardening.sql` 改为 `(user_id, id)` 复合主键；`requireAuth` 连接条件加 `d.user_id=s.user_id`；登录 upsert 使用 `ON CONFLICT(user_id,id)`；reuse/revoke 的 sessions/devices 更新按 `(user_id,device_id)` 限定。 | `server/test/sync.test.ts` device isolation |
| F5 | 中 | `/sync/push` 未校验每个 op 的 `device_id` 与 HLC `@device` 后缀是否等于认证会话设备，可伪造其他设备日志身份。 | 逐个 op 校验 `op.device_id == user.deviceId` 且 `op.hlc` 后缀 `@deviceId`，否则 403 `device_mismatch`。 | 已有 `rejects ops from another device_id` 覆盖 body 层；op 层同规则 |
| F6 | 中 | cleanup 取所有用户/含吊销设备的全局 `MIN(last_seq)`，一个僵尸设备可让所有用户墓碑日志永不清理。 | 改为按用户、仅统计 `revoked=0` 设备的子查询；无活跃设备时清理该用户过期 op；补 `auth_requests` 清理。 | `server/test/cleanup.test.ts` |
| F7 | 中 | refresh 请求自身遇到 401 可能递归刷新；`UploadBook`/`DownloadBook` 401 不会自动续期。 | `Refresh` 改为单次 `doOnce`；上传（可 seek）与下载遇 401 用 refresh 续期后重试一次。 | `internal/sync/client_test.go` |
| F8 | 加固 | 需要验证密文认证、AAD 绑定、nonce 新鲜度与包裹格式。 | 新增 `internal/sync/crypto_test.go` 覆盖错 AAD/错 key/篡改密文/nonce/version、nonce 不复用、错误口令与 envelope 编解码。 | `go test ./internal/sync` |
| F9 | 高 | 启用 E2EE 后服务端仍保留历史明文 ops/entities；且任意已认证设备可覆盖 wrapped key。 | 首次 `PUT /account/key` 仅在 `e2ee=0` 时原子条件更新成功，随后删除该用户历史 ops/entities；已启用后再次 PUT 返回 409 `key_exists`。桌面端 `EnqueueSnapshot` 在一个事务内清空旧 outbox、为全部本机已同步实体生成新 HLC 的加密快照并重标 `entities`，由带密钥的引擎推送。 | `TestEnqueueSnapshotRoundTrip`；`server/test/sync.test.ts` key purge/overwrite |
| F10 | 中 | 单个损坏/不可解密 op 或坏 JSON 会让整批 pull 失败且游标永久卡住。 | `openSeq`/`openWire` 跳过不可解密信封并记录；`ApplyRemote`/`FinishPush` 用 SQLite SAVEPOINT 隔离每个 op，失败回滚该 op、写入本地 `sync_skips` 后继续推进游标。新增迁移 `0012_sync_skips.sql`。 | `TestApplyRemoteSkipsMalformedOp`、`TestOpenSeqSkipsUndecryptableOps` |
| F11 | 高 | push 批次用读取 `sync_seqs` 再自增，多个设备并发 push 会 seq 冲突/500；D1 失败后可能回退 `sync_seqs`；op 插入与实体更新非原子。 | 使用 `INSERT ... ON CONFLICT DO UPDATE SET seq = seq + 1 RETURNING seq` 原子分配 seq；以 `MAX(sync_seqs.seq, MAX(ops.seq))` 修复历史落后；`ops` 插入与 `entities` upsert 用 `db.batch` 原子提交；`INSERT OR IGNORE` 处理并发重复 op_id。 | `server/test/sync.test.ts` 并发 push |
| F12 | 中 | 验证码校验非原子单次消费、验证接口无 RATE 限制、验证码取模偏差、邮箱大小写不统一；E2EE `KeyCheck` 非常量时间比较。 | 验证码消费改为带条件 `DELETE` 并检查 `meta.changes`；verify 加可选 RATE 限流；拒绝采样生成 6 位码；请求体验证统一 trim+lowercase；`KeyCheck` 改 `subtle.ConstantTimeCompare`。 | 服务器测试与 `npm run check` |
| F13 | 中 | 客户端允许用户输入任意 `http://` 服务器；CORS 默认 `*`；Web 退出未吊销服务端会话；本机数据库文件权限依赖 umask；`KeyCheck` 比较非常量时间（见 F12）。 | Go `sync.Client` 与 Web 登录都要求 HTTPS（仅 localhost/127.0.0.1 例外）；CORS 仅在显式配置 `WEB_ORIGIN` 时启用、本地 dev 脚本传入 `*`；Web 退出调用 `/auth/logout`；`store.Open` chmod 数据库 0600。 | `TestClientRequiresHTTPSForRemoteServers`、CORS 测试 |
| F14 | 中 | 服务端可谎报 `e2ee=0` 对已知设备降级；启用 E2EE 的客户端本地无固定标记。 | 本地按 `server|account` 持久化 `sync.e2ee.<scope>` pin：首次解锁/启用写入；`prepareSync` 发现服务端 `e2ee=0` 但本地 pin 为 1 时拒绝明文同步并停止引擎；`e2ee()` 同样拒绝重新生成密钥。 | `TestE2EEPinningScopedByAccount` |

## 6. 回归验证命令

- `npm run check`（Go 单测/vet、TypeScript、Worker vitest、web 构建）
- `CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go vet ./...`
- `npx vitest run --root server`（含 dev code、限流、E2EE push、设备隔离、cleanup 测试）
- `EMBERQUIRE_E2E=1 go test ./ui -run TestDesktopReader -count=1`

## 7. 残余风险与上线前建议

二次审计后仍存在以下**设计边界/无法仅靠当前代码彻底消除**的事项，需要明确接受或后续立项：

1. **E2EE 快照的覆盖范围**：首次启用 E2EE 时服务端删除旧明文日志，并由启用设备上传当前本机所有已同步实体的加密快照；如果另一台设备有尚未同步到启用设备的离线修改，这些修改不会出现在快照中，只保留在该设备本地（其后续新操作仍会加密同步）。建议在 UI 提示用户启用前先在所有设备同步一次，未来可增加多设备密钥审批/在线迁移协议。
2. **书籍文件不加密**：R2 中的原始书籍文件不受 E2EE 保护（设计如此）；如只需要保护笔记，可关闭“上传书籍文件”。封面目前未上传共享，风险仅限本地。
3. **服务端可见元数据**：实体类型与 ID（书籍哈希、进度 key 等）、HLC、op 数量、载荷长度、请求时间、设备平台/名称对服务端可见；标题/作者在 book payload 内受 E2EE 保护，但书籍文件哈希本身可被用来识别已知文件。
4. **完全恶意服务端与首次设备信任**：本地 pin 阻止同一 `server|account` 的后续降级；但全新设备首次登录时如果恶意服务端直接谎报 `e2ee=0`，客户端没有任何本地信息可验证账户原本启用了 E2EE，仍可能进入明文模式。要缓解需在登录界面要求用户显式选择“此账号应启用端到端加密/先解锁口令”或通过外部指纹/二维码验证密钥。恶意服务端还可以扣留/重排/回滚 op、拒绝服务，但无法在没有 K 的情况下解密已有密文或伪造可通过 AEAD 的 op（除非用户被钓鱼输入口令）。
5. **口令与本地密钥**：没有恢复码，也没有密钥轮换；遗忘口令即无法解密，且服务端拒绝覆盖已有 wrapped key（409 `key_exists`），重置需要清空账号数据。同步 access/refresh token 与 AI API Key 存在本机 SQLite（数据库文件已限制为 0600），而不是系统钥匙串/MyBook secrets，本机磁盘泄露/恶意软件仍可窃取。Web 端 refresh token 存在 `localStorage`，持久化登录场景下无法完全避免 XSS 窃取；生产建议缩短会话并结合 HttpOnly Cookie 方案。
6. **同步可用性边界**：坏 op 已隔离并记录到 `sync_skips`，但记录表目前没有 UI 查看/清理入口；push 已改为原子 seq 分配与 `ops`/`entities` 批处理，但 D1 级崩溃仍可能留下未使用的 seq 空洞（安全且被 `MAX(ops.seq)` 处理），跨请求的完整业务事务仍受 D1 无交互事务限制。
7. **部署配置**：必须保持 `DEV_CODES` 未设置（仅本地 `npm run dev:server` 传 1）、配置 `RESEND_API_KEY`、按实际 Web 域名配置 `WEB_ORIGIN`（留空即禁用 CORS）、配置 `RATE` 绑定；Worker 未部署前，`wrangler.jsonc` 中的 `database_id` 等仍为占位符。日志脱敏和请求超时仍需在部署层复核。
8. **形式化验证深度**：本文给出的是人工证明草图 + 单元/集成/并发测试，不是模型检查器产出的证明。若需要更强保证，建议下一步用 ProVerif/Tamarin 建模 token 轮换/E2EE 密钥分发协议，用 TLA+ 建模 push/pull/conflict 并发与清理不变量，并把关键不变量接入 CI。

## 8. 结论

在假设 A1–A8 下，修复 F1–F14 后，当前实现满足 P1–P6 的证明目标；二次审计发现的 2 个严重问题、4 个高危问题、若干中危问题及残余加固项（E2EE pin、历史明文清理与快照、坏 op 隔离、并发 push 序列化、验证码原子消费、TLS/CORS/本地权限等）均已修复并新增回归测试。**不能声称“绝对没有任何问题”**：上述证明仍受限于模型假设、实现细节与部署配置；第 7 节列出的是设计边界与仍需运维/后续立项解决的事项，上线前务必逐条确认。
