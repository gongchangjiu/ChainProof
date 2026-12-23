# ChainProof 已知问题清单（Known Issues）

- **核验基线**：`feature/handover-protocol-v1@1561a62`（merge-base `master@35e3e25`，核验日期：`2026-12-21`）
- **下一可用编号**：`KI-63`
- **维护规则**：
  - 本文件为现行未修复问题活台账（参照 `D:\Code_Project\AGENTS.md` §6.1 规范）；仅在修复合入 `master`（或对应集成分支）后删除对应条目，不保留已修记录（历史回溯见 Git 与评审快照）。
  - 每个问题只归入唯一主轴，按可独立提交并核销的单一根因或模块拆分；编号 `KI-XX` 全局单调递增，已删除编号永不复用（删除核销时不得回退 `下一可用编号`）。
  - 条目标题不写易变数字（行数、条数、端口、时长、倍率、百分比等实测量化证据统一写入 `- **问题**：` 正文）；标题末尾括号保留 `Axx` / `Bxx` 历史评审编号以便追溯。
  - 已证伪或缺乏依据的原评审表述不纳入本台账，包括：`src/deployment.json` 缺失致首次构建报错、`verifier/app.mjs` 未剥离 UTF-8 BOM 报错、`resetIndex` 后 SQLite 主键重用致旧申诉错绑（实测 `AUTOINCREMENT` 为悬空引用）、未测量的内存放大倍数/句柄泄漏/JVM 残留数量、以及无补丁依据的行数精简估算。
- **严重度与阻塞口径**：
  - 轴内严格按严重度降序 `Critical > Required > Optional > Nit > FYI` 排列；同严重度按阻塞范围降序 `[merge] > [release] > [neither]` 排列。
  - `[merge]` 表示阻塞当前分支合入（或涉及身份边界/核心流程缺陷）；`[release]` 表示对外发布、合约定版或生产部署前应完成；`[neither]` 表示非阻塞优化、体验或说明项。
  - 辅助维度标签（每条最多 1 个）：`[Test]`（测试与回归覆盖）、`[Scale]`（容量/负载与查询放大）、`[Lean]`（精简与去冗余）、`[Privacy]`（越权与隐私边界）。

---

## 优先处理索引（Critical 与当前红灯）

- **[KI-01]** `Critical` `[merge]` `[Privacy]` — 换绑钱包后旧 JWT 仍可接管新钱包身份且角色缓存清错地址（A01 / B02）
- **[KI-02]** `Critical` `[merge]` — 非交接模式允许公开占位或弱 `JWT_SECRET` 且令牌解析未强制校验 `exp` 与 `iss`（B01）

当前核验范围无自动化测试红灯；`feature/handover-protocol-v1` 合入前还应优先解决 `[KI-12]`、`[KI-13]`、`[KI-14]` 三个本分支必现流程缺陷（均标为 `Required` `[merge]`）。

---

## 一、Security（安全与合规）

### [KI-01] `Critical` `[merge]` `[Privacy]` 换绑钱包后旧 JWT 仍可接管新钱包身份且角色缓存清错地址（A01 / B02）
- **位置**：`backend/internal/handler/server.go:217-235`（`authRequired`）、`backend/internal/handler/users.go:183-227`（`updateUserWallet`）、`backend/internal/handler/handover.go:65-83`（`handoverWallet`、`handoverRoutes`）、`backend/internal/handler/handover.go:248-282`（`handoverReplace`）、`backend/internal/handler/handover.go:306-330`（`handoverFile`）
- **问题**：`authRequired` 仅按 `claims.UserID` 查询数据库用户，未校验 `claims.Wallet` 与当前 `user.WalletAddress` 一致，导致管理员换绑钱包后旧 JWT 仍有效并接管新钱包身份（可调用 `/auth/refresh` 续签，并在目标地址为交付方/接收方时访问交接列表、未签草稿替换与已交付 PDF 下载；交付与签收签名本身仍受私钥校验约束）。同时 `users.go:218` 的 GORM `Model(&user).Update("wallet_address", address)` 会原地改写内存字段 `user.WalletAddress`（已核对 `gorm.io/gorm@v1.31.2/callbacks/update.go:163` 的 `field.Set`），导致第 222 行清理的是新地址而非旧地址的角色缓存。受仅管理员可调用及目标地址已存在返回 409 限制（默认演示 `BOOTSTRAP_STUDENT_ADDRESSES` 已预创建 `#2/#3` 参与方），默认演示下不能直接接管已有参与方钱包，但新绑定/未预创建地址场景仍受影响。
- **建议修法**：在 `authRequired` 校验 `strings.EqualFold(claims.Wallet, user.WalletAddress)` 不匹配返回 401（刷新接口复用同一校验；若要求换回原地址也不能恢复旧会话，引入换绑递增的会话版本）；`updateUserWallet` 在更新前保存 `oldWallet := user.WalletAddress`，更新后分别清理 `oldWallet` 与 `address` 的缓存，并补允许/拒绝与缓存失效回归测试。

### [KI-02] `Critical` `[merge]` 非交接模式允许公开占位或弱 `JWT_SECRET` 且令牌解析未强制校验 `exp` 与 `iss`（B01）
- **位置**：`backend/cmd/server/main.go:29-34`、`backend/internal/config/config.go:51-95`（`Load`、`ValidateHandover`）、`backend/internal/auth/jwt.go:30-64`（`Issue`、`Parse`）
- **问题**：未设置 `HANDOVER_DEPLOYMENT_FILE` 时，即便 `APP_ENV` 设为非 `dev` 值，后端仍允许使用仓库公开默认密钥 `dev-secret-change-me` 或 `.env.example` 占位密钥 `replace-with-random-secret` 启动；且 `main.go:32` 仅比对 `DefaultJWTSecret`，对 `replace-with-random-secret` 连启动警告都不会打印。另 `Issue` 会写入 `exp` 与 `iss`，但 `Parse` 未通过解析选项强制要求这两个字段存在（`uid` 本身对应哪个角色取决于实际建库顺序）。
- **建议修法**：将密钥强度校验提升为通用 `cfg.Validate()`，在非 `dev` 环境或启用交接时拒绝默认、占位及短于 32 字节的密钥；在 `jwt.ParseWithClaims` 增加 `jwt.WithExpirationRequired()` 与 `jwt.WithIssuer("chainproof")`，同时兼容或更新现有本地测试配置。

### [KI-03] `Required` `[merge]` `[Privacy]` 成果任务改绑研究项目漏校验归属且新建任务未写入链上创建者（B05）
- **位置**：`backend/internal/handler/assignments.go:71-115`（`createAssignment`）、`backend/internal/handler/assignments.go:183-248`（`updateAssignment`、`canManageAssignment`）、`backend/internal/handler/courses.go:158-168`（`deleteCourse`）
- **问题**：`updateAssignment` 改绑 `courseId` 时只检查研究项目是否存在，漏调 `canManageCourse`，教师可将任务挂到他人研究项目下并阻碍对方删除该项目；`createAssignment` 查询到链上任务后未核对或写入 `Creator`，而 `canManageAssignment` 在 `Creator` 与 `CourseID` 同时为空时末尾默认 `return true`，在索引器补齐创建者之前允许其他教师修改任务链下信息（不直接改变链上截止时间）。
- **建议修法**：`updateAssignment` 改绑目标项目时补上 `s.canManageCourse(c, course)` 检查；`createAssignment` 核对链上 `item.Creator` 并写入数据库，明确无归属历史记录的管理策略并补跨负责人拒绝测试。

### [KI-04] `Required` `[merge]` `[Privacy]` 查重报告详情仅校验文件 A 归属，研究者可读取含他人文件关联的报告（B06）
- **位置**：`backend/internal/handler/similarity.go:34-37`（`compareSimilarity`）、`backend/internal/handler/similarity.go:116-125`（`getSimilarityReport`）、`backend/internal/model/models.go:92-104`（`SimilarityReport`）
- **问题**：`compareSimilarity` 要求非教师用户同时拥有文件 A 与文件 B，但 `getSimilarityReport` 只校验 `fileA.OwnerID == user.ID`。若教师比对过跨用户文件，文件 A 所属研究者可遍历递增报告 ID 读取包含对方文件 ID、提交 ID 与相似度分数的报告（不含对方正文）。
- **建议修法**：按现有双文件访问规则，在 `getSimilarityReport` 中同时校验 `fileA.OwnerID == user.ID && fileB.OwnerID == user.ID`；若后续要求仅报告创建者可见，则需新增并持久化报告创建者字段。

### [KI-05] `Required` `[merge]` 普通鉴权接口未调用链上教师角色对账，撤权存在会话滞后窗口（B07）
- **位置**：`backend/internal/handler/server.go:209-256`（`authRequired`、`requireRole`）、`backend/internal/handler/auth.go:119`、`backend/internal/handler/auth.go:169`、`backend/internal/handler/auth.go:190-227`（`reconcileChainTeacherRole`）
- **问题**：`reconcileChainTeacherRole` 仅在登录、`/auth/me` 与刷新令牌时执行，`authRequired` 与 `requireRole` 直接信任数据库中的 `user.Role`。教师在链上被撤销 `TEACHER_ROLE` 后，若未触发 `/auth/me` 或刷新，仍可在当前 JWT 有效期内（默认 `JWT_EXPIRY` 为 2 小时，非固定上界）继续调用后端教师接口（链上写操作仍受合约判权限制）。
- **建议修法**：在 `requireRole` 或敏感教师操作入口对非管理员调用 `reconcileChainTeacherRole(&user)`，改用请求上下文派生超时，并明确定义链节点暂不可用时的放行或拒绝策略。

### [KI-06] `Required` `[merge]` `[Privacy]` 多个接口采用黑名单角色隔离且教师可修改其他教师资料（B14）
- **位置**：`backend/internal/handler/submissions.go:135`、`backend/internal/handler/files.go:173`、`backend/internal/handler/appeals.go:142`、`backend/internal/handler/assignments.go:259`、`backend/internal/handler/similarity.go:34`、`backend/internal/handler/similarity.go:117`、`backend/internal/handler/stats.go:78`、`backend/internal/handler/auth.go:285`、`backend/internal/handler/users.go:97-100`（`upsertStudentProfile`）
- **问题**：共有 8 处权限判断采用 `user.Role == "student"` 黑名单（Fail-Open），而非白名单放行 `teacher`/`admin`；虽然当前模型默认 `student` 且改角色接口只接收三种枚举值，未见正常入口生成空角色，但异常存量数据或未来扩展角色时将默认获得全局视野。另 `upsertStudentProfile` 仅拦截目标为 `admin`，教师可覆写其他教师的姓名、学号与备注。
- **建议修法**：抽取统一 `isStaff(user)` 白名单辅助函数替换上述 8 处黑名单；`upsertStudentProfile` 明确非管理员仅允许修改 `user.Role == "student"` 的记录并补越权拒绝测试。

### [KI-07] `Required` `[merge]` `[Privacy]` 链 RPC 错误原文直接回传响应，可能泄露节点地址与认证参数（B16a）
- **位置**：`backend/internal/handler/verify.go:51`、`backend/internal/handler/batches.go:187`、`backend/internal/handler/batches.go:199`、`backend/internal/handler/batches.go:340`、`backend/internal/handler/batches.go:449`、`backend/internal/handler/assignments.go:87`、`backend/internal/handler/submissions.go:58`、`backend/internal/handler/submissions.go:259`、`backend/internal/handler/appeals.go:60`、`backend/internal/handler/stats.go:37`
- **问题**：共有 9 处链 RPC 调用失败路径（含未认证接口 `verify.go:51` 与 `batches.go:449`）将底层 `err.Error()` 直接返回客户端。若 `CHAIN_RPC_URL` 携带节点 API Key 或内部域名/端口，错误原文可能把敏感信息暴露给调用方（`batches.go:199` 透传第 340 行包装错误；是否实际泄露取决于节点错误文本）。
- **建议修法**：底层 RPC 错误仅写入经脱敏的服务端日志，对外统一返回固定错误码与安全提示文案。

### [KI-08] `Required` `[merge]` 交接业务操作缺少服务端审计日志（A11）
- **位置**：`backend/internal/handler/handover.go:84-93`（`handoverRoutes`）
- **问题**：`/api/v1/handover` 下的 9 个路由均未调用 `s.audit(...)`，登录日志不等同于交接业务操作留痕，与 `docs/12-需求与功能追溯矩阵.md` R18 要求不符（R18 未要求逐次记录只读列表请求）。
- **建议修法**：为上传、替换草稿、交付/签收签署、批次准备/确认、PDF 下载与凭证导出补齐 `s.audit(...)`，仅记录最小对象标识与结果状态，避免记录原文、令牌或敏感细节。

### [KI-09] `Required` `[release]` 仅含分隔符的 `CORS_ORIGINS` 会退化为空允许列表并反射任意 `Origin`（B16b）
- **位置**：`backend/internal/handler/server.go:182-195`（`corsMiddleware`）、`backend/internal/config/config.go:63`、`backend/internal/config/config.go:163-176`（`splitCSV`）
- **问题**：普通空字符串配置会回退为默认来源 `http://127.0.0.1:5173`，但若配置为 `CORS_ORIGINS=","` 等仅含分隔符的值，`splitCSV` 返回空切片，`corsMiddleware` 命中 `len(allowed) == 0` 条件时会反射任意请求 `Origin`。
- **建议修法**：移除 `len(allowed) == 0` 的全放行分支，默认 Fail-Closed；仅在显式配置白名单来源时回写 `Access-Control-Allow-Origin` 并补配置单测。

### [KI-10] `Required` `[release]` `[Privacy]` 成果任务页在全局 `localStorage` 留存研究者名单且渲染未按负责人隔离（B15a）
- **位置**：`src/pages/Assignments.jsx:22-52`（`ROSTER_KEY`）、`src/pages/Assignments.jsx:331-348`、`src/pages/Assignments.jsx:781-825`
- **问题**：负责人拉取的研究者姓名与备注以同源固定键存入 `localStorage`，渲染时未按当前负责人身份隔离；在同一浏览器切换为研究者账号或断开钱包后仍会展示此前缓存的他人姓名与备注。
- **建议修法**：减少本地持久化留存，切号或断开钱包时立即清空内存名单，并在渲染侧限制仅对当前已校验负责人展示（仅修改缓存键名不能消除同浏览器磁盘残留）。

### [KI-11] `Optional` `[neither]` `[Privacy]` 文本查重接口未接入频控且允许直接比对大文本文件（B04）
- **位置**：`backend/internal/handler/server.go:124`、`backend/internal/handler/similarity.go:38-54`（`compareSimilarity`）
- **问题**：`POST /api/v1/similarity/compare` 未配置 `rateLimit`，且允许任意已登录研究者直接读取上传上限内（默认 50 MB）的两份文本文件执行比对，容易被重复触发高内存与 CPU 消耗。
- **建议修法**：为 `/similarity/compare` 增加限流与并发控制，并在读取前限制单文件参与服务端查重的大小上限（如 2 MB）。

---

## 二、Correctness（正确性与测试验证）

### [KI-12] `Required` `[merge]` `HandoverBatch` 复用本地自增主键作链上 `batchId`，同合约换新库后交接域卡死（A02 / B09）
- **位置**：`backend/internal/model/handover.go:20-28`（`HandoverBatch`）、`backend/internal/handler/handover.go:127-129`（`handoverBatchView`）、`backend/internal/handler/handover.go:439-451`（`handoverPrepare`）、`backend/internal/handler/handover.go:473-485`（`handoverConfirm`）、`src/pages/Handover.jsx:387-404`（`anchorBatch`）、`src/lib/handover-recovery.mjs:7-28`（`findAnchoredTransaction`）
- **问题**：后端直接把 SQLite 自增主键 `ID` 作为不可变的链上 `batchId`（并非数据库锁死，而是持久化编号冲突）。在同一持久化合约上更换或重建本地 SQLite 库（或另一实例连同一合约）且新内容与原批次不同时，新库再次分配 `batchId = 1`，官方界面在 `findAnchoredTransaction` 校验同号异根后会在发交易前拒绝继续，直接调合约则会因 `BatchAlreadyExists(1)` 回滚，且 `Scope` 唯一索引导致重复准备仍返回 `1`。
- **建议修法**：在 `HandoverBatch` 持久化独立 `ChainBatchID uint64`（如随机 63-bit 正整数并校验链上未占用）；先尝试恢复同根已登记交易，确认编号被异根批次占用时才允许换号，迁移保留已确认历史编号并覆盖并发分配与重试测试。

### [KI-13] `Required` `[merge]` `prepare-handover-demo.js` 在部署旧合约前先构建前端，导致产物内联过时清单（A03 / B10）
- **位置**：`scripts/prepare-handover-demo.js:129-142`（`prepare`）、`src/lib/chain.js:2-17`
- **问题**：`src/deployment.json` 已受 Git 跟踪，HEAD 指向默认 `18545` 地址，因此默认启动可能掩盖该顺序缺陷。但 `prepare` 在第 129 行先执行 `run('build')`，第 140 行才执行 `run('deploy:legacy:handover')` 更新 `src/deployment.json`；切换 RPC 端口或此前跑过 `npm run demo`（基线为 `8545`）时，首次 `dist/` 会静默内联旧合约地址与旧 RPC。
- **建议修法**：将 `run('build')` 移至两套合约部署或复用完成、`src/deployment.json` 与交接清单落盘之后；回归测试应断言首次构建产物内真实的 RPC 与合约地址。

### [KI-14] `Required` `[merge]` `start-handover-demo.js` 未隔离受管环境变量且健康检查不校验交接启用状态（A05 / A09 / B10）
- **位置**：`scripts/start-handover-demo.js:222`（`checkBackendHealth`）、`scripts/start-handover-demo.js:576-595`（`runDemo`）、`backend/internal/config/dotenv.go:36-39`（`LoadDotEnv`）、`backend/internal/handler/handover.go:34-49`（`newHandoverAPI`）、`backend/internal/handler/health.go:10-43`（`health`）
- **问题**：`backendEnv` 直接展开外部 `...env`，除 `CONTRACT_ADDRESS` 与 `JWT_SECRET` 外，`HANDOVER_SENDER_ADDRESS`、`HANDOVER_RECEIVER_ADDRESS` 与 `DATABASE_URL` 也未隔离或覆写；因 `dotenv.go:36` 使用 `os.LookupEnv`，终端遗留空串或旧值会压过 `backend/.env`，导致后端崩溃、索引错合约或静默禁用交接模块。而 `/health` 仅检查数据库与旧链最新块，不汇报交接启用状态，总控仍会宣告就绪。
- **建议修法**：统一 Prepare 与演示后端的受管配置来源，在 `backendEnv` 中显式清理或覆写受管键；为 `/health` 增加交接模块状态字段，演示总控核对交接已启用且目标部署匹配后再报告就绪，同时保留单方模式独立启动能力。

### [KI-15] `Required` `[merge]` 单方批次清单导入与验证未重算叶子并漏核条目数量及唯一性（B03）
- **位置**：`src/pages/Batches.jsx:240-267`（`verifyManifest`）、`src/pages/Batches.jsx:367-398`（`handleManifestUpload`）、`src/lib/merkle.js:9-21`（`submissionLeaf`）
- **问题**：`handleManifestUpload` 与 `verifyManifest` 仅核对清单 `root` 并把条目自带 `entry.leaf` 传给合约校验，未核对 `entries.length === Number(chainBatch.count)`、未对 `submissionId` 去重，也未由条目字段重算叶子与 `entry.leaf` 比对；篡改清单内 `fileHash` 而保留旧 `leaf` 时前端仍会显示验证通过（后端 `confirmBatch` 已具备数量、去重、逐项查链与重建根校验，不在此列；注意 `submissionLeaf` 使用 `id` 字段而清单为 `submissionId`，且 `fileName` 不参与叶子计算）。
- **建议修法**：在导入与验证时核对 `entries.length === Number(chainBatch.count)` 与 `submissionId` 唯一性，将条目映射为 `submissionLeaf` 预期结构后重算叶子并校验与 `entry.leaf` 及链上根一致。

### [KI-16] `Required` `[merge]` 前端 `ensureApiLogin` 单飞锁竞态与后端仅认最新 nonce 干扰切号登录（B08）
- **位置**：`src/lib/api.js:25-38`（`clearApiToken`）、`src/lib/api.js:148-221`（`refreshApiToken`、`loginWithWallet`、`ensureApiLogin`）、`src/App.jsx:202-211`（`handleAccounts`）、`backend/internal/handler/server.go:75`、`backend/internal/handler/auth.go:83-108`（`authLogin`）
- **问题**：`App.jsx` 切号时未立即调用 `clearApiToken()`；并发请求进入 `ensureApiLoginInternal` 发现旧账号 token 后调用 `clearApiToken()` 会同步清空 `loginPromise` 与 `loginPromiseAddress`，导致同刻第二个请求击穿单飞锁并申请新 nonce。因后端 `authLogin` 只选 `Order("created_at DESC")` 的最新未消费 nonce，先完成的签名可能报 401（结果取决于并发时序，非每次切号必现），且在途旧账号登录或刷新缺少代际守卫可能回写污染新会话。另 `/auth/nonce` 限流为 30 次/分钟（平均每 2 秒 1 次），单 IP 持续以该频率请求目标钱包即可不断顶掉对方最新 nonce 干扰登录。
- **建议修法**：拆分“清 token”与“清并发锁”，按账号维护在途 Promise 并引入递增 `authGeneration` 拦截过期回写，`handleAccounts` 切号时立即清 token；后端 `loginRequest` 接收并精确匹配前端回传的 `nonce`。

### [KI-17] `Required` `[merge]` 链索引器分次读取落库、未检查 `Removed` 日志且旧链客户端不核对 `chainId`（B11）
- **位置**：`backend/internal/chain/indexer.go:84-256`（`sync`）、`backend/internal/chain/events.go:82-505`、`backend/internal/chain/client.go:44-64`（`NewClient`）
- **问题**：`sync` 先后发起 5 次 `FilterLogs` 并逐条直接落库，最后才读取 `latest` 块哈希记录 checkpoint；若同步中途发生区块重组，可能把旧视图事件与新视图检查点一并持久化，中途失败也会留下未推进检查点的半同步状态。`events.go` 全篇未检查 `log.Removed`。另旧 `chain.NewClient` 未像交接端 `handover/anchor.go:98-112` 那样调用 `ChainID` 校验目标网络。
- **建议修法**：`events.go` 跳过或拒绝 `log.Removed == true`；`indexer.go` 固定区间边界、拉齐事件并复核块哈希仍在主链后放入单个事务提交；`NewClient` 启动时校验 `eth.ChainID(ctx)` 与配置及部署清单一致。

### [KI-18] `Required` `[merge]` `prepareBatch` 按 `ContentLength` 判体，未知长度请求跳过过滤条件（B12）
- **位置**：`backend/internal/handler/batches.go:44-50`（`prepareBatch`）
- **问题**：`if c.Request.ContentLength > 0` 在分块传输等请求长度未知（`ContentLength == -1`）时会跳过 JSON 解析，按无过滤条件返回全部留证记录（当前前端在本地构树，不会自动将此响应上链锚定，但直接调用接口会得到错误清单范围）。
- **建议修法**：移除 `ContentLength > 0` 判断，始终调用 `ShouldBindJSON`，仅在 `errors.Is(err, io.EOF)` 时视为空请求体，无效 JSON 返回 400。

### [KI-19] `Required` `[merge]` 申诉裁决与索引器整行保存缺少条件更新或事务原子性（B13a）
- **位置**：`backend/internal/handler/appeals.go:211-246`（`resolveAppeal`）、`backend/internal/chain/indexer.go:258-291`（`saveAssignment`）、`backend/internal/chain/indexer.go:358-382`（`saveSubmission`）
- **问题**：`resolveAppeal` 先查 `status == "pending"` 再独立 `Save` 并另写通知，单连接池不自动保证多语句原子性，并发裁决存在覆盖写入与重复通知窗口；索引器 `saveAssignment` 与 `saveSubmission` 先读整行再 `Save`，并发期间可能覆盖 API 刚写入的 `FileID`、`Description`、`CourseID` 等链下字段。
- **建议修法**：`resolveAppeal` 改为单事务内 `WHERE id = ? AND status = 'pending'` 条件更新并在 `RowsAffected == 1` 时创建通知；索引器改用 `Updates` 仅写链上来源字段。

### [KI-20] `Required` `[merge]` `resetIndex` 清表导致旧业务引用悬空，且部分恢复后再次重置覆盖未恢复任务备份（B13b）
- **位置**：`backend/internal/chain/indexer.go:406-469`（`resetIndex`、`backupAssignmentMetadata`）
- **问题**：SQLite 主键由 GORM 声明为 `integer PRIMARY KEY AUTOINCREMENT`，清表重建后新提交记录主键递增（如 `1` 变 `2`），原有 `appeals` 与 `similarity_reports` 的本地外键变成悬空引用。另 `backupAssignmentMetadata` 只要当前存在任一有元数据的任务行，就会用当前集合直接覆盖 `assignmentMetadataBackupKey`，导致部分恢复任务后再次重置时丢失其余尚未恢复的任务描述。
- **建议修法**：保留历史申诉/查重来源或显式标记失效（避免直接清空历史业务数据）；`backupAssignmentMetadata` 改为与既有未恢复备份合并后再持久化。

### [KI-21] `Required` `[merge]` `confirmBatch` 先调链再本地验根且三表写入未合事务，`txHash` 仅在校验内去空格（B13c）
- **位置**：`backend/internal/handler/batches.go:173-309`（`confirmBatch`）、`backend/internal/handler/submissions.go:38`、`backend/internal/handler/submissions.go:102`、`backend/internal/handler/submissions.go:431-442`（`isTxHash`）
- **问题**：`confirmBatch` 先发链上交易核验与逐条 `SubmissionByID` RPC，最后才本地重建 Merkle 根并比对 `request.Root`；且 `batches`、`batch_manifests`、`batch_manifest_entries` 分三次独立写入（仅条目表内部有事务）。另 `isTxHash` 在函数内对副本执行 `TrimSpace`，带前导空格的哈希可通过校验但随后传给 `common.HexToHash` 会得到零值。
- **建议修法**：入口处规范化并回写 `request.TxHash = strings.TrimSpace(request.TxHash)`；`confirmBatch` 先执行本地字段与根核验，再查链并在单个事务内写入三张表。

### [KI-22] `Required` `[release]` `prepare-handover-demo.js` 未提前校验现有无效 `JWT_SECRET`（A04 / B10）
- **位置**：`scripts/prepare-handover-demo.js:86-90`（`demoEnvSettings`）、`scripts/prepare-handover-demo.js:144-149`、`backend/.env.example:9-10`、`backend/internal/config/config.go:86-95`
- **问题**：按 `cp backend/.env.example backend/.env` 初始化后运行 Prepare，脚本见 `JWT_SECRET` 非空即原样保留并报告准备成功，随后后端按设计因占位值退出（空白新环境会正常生成随机密钥；R20 要求保留既有密钥，不能静默轮换自定义密钥）。
- **建议修法**：Prepare 复用与服务端一致的规则提前校验现有 `JWT_SECRET`，发现占位或过短密钥时立即给出明确错误并退出，仅在键确实缺失或为空时生成随机密钥。

### [KI-23] `Required` `[release]` `PublicationRegistry` 与 `SubmissionRegistry` 的 `verifyBatchProof` 未校验证明长度（A07 / B03）
- **位置**：`contracts/PublicationRegistry.sol:45-48`、`contracts/SubmissionRegistry.sol:241-248`、`backend/internal/merkle/merkle.go:111-122`（`Verify`）、`backend/internal/handler/batches.go:453-459`（`verifyBatch`）
- **问题**：两份合约及后端离线 `merkle.Verify` 只验证折叠结果等于 `root`，未按 `count` 校验 `proof.length`；对多叶批次直接传入 `(batchId, root, [])` 会返回 `true`。官方独立核验 JS 端（`src/lib/handover-verifier.mjs:74-78`）已校验 `count === 2 && proof.length === 1`，Go `anchor.go:199-219` 也不接受外部证明而是本地重建根并按 `count = 2` 核对 `getBatch`；但 `README.md:54` 将合约列为 Remix 核对入口，直接调合约会遇到假阳性。
- **建议修法**：如承诺合约方法校验具体叶子包含性，按约定树形增加 `proof.length` 与 `batch.count` 的校验（保留单叶 `count == 1` 时 `proof.length == 0`），并补多叶与奇数叶空证明拒绝测试。

### [KI-24] `Required` `[release]` 相似度比较对超限文本截断后仍可能误判 `Identical` 为真（B04）
- **位置**：`backend/internal/similarity/similarity.go:62-74`（`normalize`）、`backend/internal/similarity/similarity.go:91-132`（`Compare`）
- **问题**：`normalize` 在达到 `maxRunes`（300000）后提前截断，但 `Compare` 直接比较 `string(normalizedA) == string(normalizedB)` 且未记录截断标记；两份前 30 万有效字符相同、尾部不同的文本会返回 `Identical: true`。
- **建议修法**：在 `normalize` 返回是否发生截断的布尔标记并在结果结构体暴露 `Truncated`，任一侧截断时不得仅凭前缀判定 `Identical: true`。

### [KI-25] `Required` `[release]` 成果任务补充说明弹窗缺请求序守卫，快速切换时旧响应可能覆盖新表单（B15a）
- **位置**：`src/pages/Assignments.jsx:382-450`（`openMetaEditor`、`handleSaveMeta`）
- **问题**：`openMetaEditor` 异步读取列表并更新 `metaLocal` 与表单，未校验请求序号或当前打开的目标任务 ID；关闭后快速打开另一任务时，晚返回的旧请求会覆盖目标记录，导致保存写错任务。
- **建议修法**：引入 `metaRequestRef` 递增序号并在回填前校验序号与目标 ID 一致，关闭弹窗或切号时使在途请求失效。

### [KI-26] `Required` `[release]` 成果提交页未使用 `estimateChainNow`、重置漏清哈希加载且回执缺账号检查（B15b）
- **位置**：`src/pages/Submit.jsx:70-116`（`reset`）、`src/pages/Submit.jsx:147-149`、`src/pages/Submit.jsx:181-215`（`handleSubmit`）
- **问题**：计算 EIP-712 `signatureDeadline` 使用最新块时间加 1 小时而未复用 `estimateChainNow`，当下一个打包交易的块时间跨越该截止时间时会回滚；`reset()` 推进了 `hashRequestRef` 却漏调 `setHashing(false)`，切号时可能遗留加载态；`tx.wait()` 后的 `setResult` 未确认当前账号未切换。
- **建议修法**：改用 `estimateChainNow` 估算链上当前时间，`reset()` 补全 `setHashing(false)`，在异步回执写回前核对账号与组件活跃状态。

### [KI-27] `Required` `[release]` 多个业务页面切号不重置表单/分页状态且批次清单异步合并未校验链上根（B15c）
- **位置**：`src/App.jsx:325-423`、`src/pages/Appeals.jsx:35-89`、`src/pages/Files.jsx:22-63`、`src/pages/Files.jsx:82-97`、`src/pages/Batches.jsx:71-122`
- **问题**：除 `<Handover key={accountKey} />` 外，其余页面切号时不强制重建，残留旧表单、选中项与页码（`Files.jsx` 删除尾页最后一条记录后页码越界显示空页）；`Batches.jsx` 异步拉回服务端清单合并前未校验当前链上 `root`，可能把链重置后的旧清单重新写入本地存储。
- **建议修法**：给切号敏感页面补充 `key={accountKey}`，`Files.jsx` 删除后校正越界页码，`Batches.jsx` 异步合并前按当前链、账号与批次根过滤。

### [KI-28] `Required` `[release]` `prepare-handover-demo.js` 合并环境文件未处理 `export` 前缀且旧清单缺 `genesisHash`（A10）
- **位置**：`scripts/prepare-handover-demo.js:50-80`（`reusableLegacy`、`envValue`、`mergeEnv`）、`scripts/deploy.js:36-46`
- **问题**：`envValue` 与 `mergeEnv` 的正则均不识别 `export KEY=...`，会导致原行与新行并存且 `dotenv.go` 优先读到旧值；普通重复键会保留多行同值而未去重；`reusableLegacy` 缺少 `genesisHash` 校验（因 `deploy.js` 未写入该字段）且直接耦合顶层 `rpcUrl`。
- **建议修法**：对齐 `dotenv.go` 受管键解析与去重规则（保留非受管项），让 `deploy.js` 写入创世哈希后再升级 `reusableLegacy` 并兼容旧清单，同时将 `expectedRpcUrl` 参数化以利测试。

### [KI-29] `Required` `[release]` 旧演示脚本 `start-demo.js` 端口提示与分支新默认端口冲突且轮询缺单次超时（A08 / B10）
- **位置**：`scripts/start-demo.js:14`、`scripts/start-demo.js:72-93`（`waitForRpc`）、`scripts/start-demo.js:162-171`、`backend/internal/config/config.go:53`
- **问题**：本分支将后端默认端口从 `8080` 改为 `18080`，但旧脚本 `start-demo.js` 仍提示访问 `http://127.0.0.1:8080` 且不提示复用交接 `.env` 时的 RPC 冲突；其 `waitForRpc` 循环只在请求之间检查总时限，单次挂起请求可能拖长等待。
- **建议修法**：端口提示与有效配置保持一致，显式提示两套演示的 RPC/交接开关差异（不擅自重写用户 `.env`），并为 `waitForRpc` 增加单次 `AbortSignal.timeout`。

### [KI-30] `Required` `[release]` `dotenv.go` 未剥离 UTF-8 BOM、去引号过宽且向上遍历至磁盘根目录（B17a）
- **位置**：`backend/internal/config/dotenv.go:19-41`（`LoadDotEnv`）、`backend/internal/config/dotenv.go:53-75`（`dotEnvCandidates`）
- **问题**：`LoadDotEnv` 未剥离文件开头的 UTF-8 BOM，会破坏 Windows 记事本保存后首行键名；`strings.Trim(value, "\"'")` 会剥离不配对或内部重复引号；`dotEnvCandidates` 在找不到 `.env` 时会一直向上遍历至磁盘根目录（行内 `#` 注释需先约定语法再决定是否剥离）。
- **建议修法**：读取后剥离单个开头 `\uFEFF`，仅成对移除包裹值的首尾引号，并在遇到 `.git` 或 `go.mod` 时停止向上搜索。

### [KI-31] `Required` `[release]` `database.go` 以语句执行连接级 PRAGMA，连接重建后外键约束失效（B17b）
- **位置**：`backend/internal/database/database.go:45-58`（`Open`）
- **问题**：`PRAGMA foreign_keys=ON` 与 `PRAGMA busy_timeout=5000` 通过 `db.Exec` 执行，仅作用于当前物理连接；当底层连接被替换或重连时，`foreign_keys` 会回到 `0`（已按临时库换连接实测确认）。
- **建议修法**：将连接级 SQLite PRAGMA 写入 DSN 查询参数或连接初始化钩子，确保每条新连接一致生效。

### [KI-32] `Required` `[release]` `SubmissionRegistry` 通用角色变更绕过事件索引且零地址撤销污染用户表（B17c）
- **位置**：`contracts/SubmissionRegistry.sol:134-143`（`grantStudent`、`revokeStudent`）、`backend/internal/chain/indexer.go:311-334`（`saveStudentAuthorization`）
- **问题**：通过 OpenZeppelin `grantRole`/`revokeRole` 直接管理 `STUDENT_ROLE` 不会发出自定义 `StudentAuthorized` 事件，导致索引器状态漂移；`revokeStudent(address(0))` 缺少非零检查，发出事件后索引器会插入零地址用户记录。
- **建议修法**：在合约覆写 `_grantRole`/`_revokeRole`（或让索引器订阅权威 `RoleGranted`/`RoleRevoked` 事件），拦截零地址撤销并在索引写入侧过滤零地址。

### [KI-33] `Required` `[release]` `[Test]` 多条高风险路径与多叶空证明/high-s 负例缺乏自动化回归测试（B18）
- **位置**：`backend/internal/chain/indexer_test.go`、`backend/internal/handler/server_test.go`、`backend/internal/handover/protocol_test.go:75-79`、`test/handover-protocol.js:47`、`test/SubmissionRegistry.test.js:415`、`test/publication-registry.js:64`、`scripts/test-prepare-handover-demo.cjs`
- **问题**：`Indexer.sync()`（分叉/重试/分片）、`events.go` 解析与回执验真、`config/dotenv.go`、HTTP 层批次确认/核验与跨教师权限、相似度 HTTP、角色撤权对账、`prepare-handover-demo.js` 构建顺序与样例密钥校验均缺直接回归测试（存在相邻测试）；Go 与 JS 协议测试的非法签名负例均只改恢复字节 `v`，缺少显式 high-s 延展签名负例；两份合约测试的空证明断言均只测了单叶 `count = 1`。
- **建议修法**：配合上述修复为各高风险分支补充最小回归测试，新增 high-s 负例与多叶空证明负例，并让 `SubmissionRegistry.test.js` 直接导入生产 `src/lib/merkle.js` 而非自建 `hashPair`。

### [KI-34] `Optional` `[release]` `merkle.Proof` 空层 panic、JS `getProof` 越界返缺失元素且边界输入校验不足（B17a）
- **位置**：`backend/internal/merkle/merkle.go:89-92`（`Proof`）、`src/lib/merkle.js:55-68`（`getProof`）
- **问题**：`merkle.Proof(nil, 0)` 直接读取 `len(layers[0])` 会 panic；JS `getProof` 对越界索引可能返回含 `undefined` 的数组（正常调用路径先构树并判错，未见线上请求触发路径）。
- **建议修法**：在 `merkle.Proof` 增加 `len(layers) == 0` 守卫，在 `getProof` 校验 `layers` 非空与 `index` 有效范围。

### [KI-35] `Optional` `[release]` `ratelimit.go` 关停关闭共享 Redis 客户端存在竞态风险且每次先走本地锁（B19）
- **位置**：`backend/internal/handler/ratelimit.go:70-73`、`backend/internal/handler/ratelimit.go:107-145`（`CloseRedisRateLimit`、`rateLimit`）
- **问题**：`CloseRedisRateLimit` 非原子地置空全局 `redisRateClient`，关停超时仍有在途请求时可能产生数据竞争；`rateLimit` 启用 Redis 时仍先获取进程内 `limiter` 锁并计数（若调整顺序需同步明确 Redis 故障回退语义）。
- **建议修法**：用 `atomic.Pointer[redis.Client]` 管理全局客户端并在关停流程确保不再并发使用；明确故障回退计数口径后决定是否跳过本地计数。

### [KI-36] `Optional` `[neither]` `start-handover-demo.js` 停机未取消定时器导致固定等待，端口探测仅查 IPv4（A09）
- **位置**：`scripts/start-handover-demo.js:25-27`（`defaultSleep`）、`scripts/start-handover-demo.js:81-122`（`isPortListening`、`assertPortsFree`）、`scripts/start-handover-demo.js:491-515`（`cleanup`）
- **问题**：`cleanup` 使用 `Promise.race([entry.exitedPromise, sleep(timeouts.stop)])` 但未取消未胜出的定时器，正常退出后事件循环仍需等待约 3 秒；端口预检仅探测 `127.0.0.1`（链与核验页仅绑 IPv4，Go 监听通配地址）；Windows 删除临时二进制目录缺有限重试（尚未证实必然残留）。
- **建议修法**：为停机等待定时器增加 `clearTimeout`（或 `.unref()`），删除临时目录加有限重试，并按实际监听地址族完善冲突探测。

### [KI-37] `Optional` `[neither]` `handover-qbft.mjs` 与 `test-handover-flow.mjs` 缺中断信号清理、HTTP 状态检查与超时空值保护（A13）
- **位置**：`scripts/handover-qbft.mjs:38-41`、`scripts/handover-qbft.mjs:55-63`（`rpc`）、`scripts/handover-qbft.mjs:131-139`、`scripts/test-handover-flow.mjs:52-56`（`stop`）、`scripts/test-handover-flow.mjs:138-139`、`scripts/test-handover-besu.mjs:124-127`
- **问题**：正常与异常分支已有清理逻辑，但缺少 `SIGINT`/`SIGTERM` 钩子且 `stop()` 无超时强杀（易滞留子进程与临时密钥目录）；`handover-qbft.mjs` 的 `rpc()` 未校验 `response.ok`；`test-handover-flow.mjs:138` 在弱密钥子进程超时时会把 `delay` 返回的 `null` 直接解构而抛出 `TypeError`，掩盖真实超时原因。
- **建议修法**：补齐信号清理与有界退出等待，`rpc()` 检查 `response.ok`，`test-handover-flow.mjs` 先判空再解构并保留原始失败阶段。

### [KI-38] `Optional` `[neither]` `SubmissionByID` 不存在时返回 502、非正配置静默生效且导出忽略非法任务参数（B19）
- **位置**：`contracts/SubmissionRegistry.sol:265-266`、`backend/internal/chain/client.go:215-236`（`SubmissionByID`）、`backend/internal/handler/submissions.go:257-264`、`backend/internal/config/config.go:59-65`、`backend/internal/handler/stats.go:113-117`（`exportReport`）
- **问题**：查询不存在记录时合约回滚 `"submission not found"`，调用链将其作为 502 返回而非 404；`config.Load` 接受非正 `MAX_UPLOAD_MB` 与 `JWT_EXPIRY`；`exportReport` 静默忽略非数字 `chainAssignmentId` 并按其余条件继续导出。
- **建议修法**：`SubmissionByID` 识别 `"submission not found"` 返回 `(nil, nil)`；配置加载校验正数上限/时长；非法 `chainAssignmentId` 直接返回 400。

### [KI-39] `Optional` `[neither]` 多个页面同步释放下载 `ObjectURL`，存在特定浏览器下载空文件风险（B19）
- **位置**：`src/pages/Batches.jsx:284`、`src/pages/Files.jsx:74`、`src/pages/Records.jsx:136`、`src/pages/Records.jsx:199`、`src/pages/Stats.jsx:157`
- **问题**：共有 4 个页面、5 处下载逻辑在 `link.click()` 后立即执行 `URL.revokeObjectURL(url)`（而 `src/pages/Handover.jsx:351` 使用延迟 1 秒释放），在部分浏览器中可能提前撤销对象 URL。
- **建议修法**：抽取统一下载辅助函数并延迟释放对象 URL。

### [KI-40] `Optional` `[neither]` `appeals.go` 按 UTF-8 字节长度校验申诉理由，与接口描述的字符语义不一致（附注）
- **位置**：`backend/internal/handler/appeals.go:37-41`（`createAppeal`）、`backend/internal/handler/openapi.yaml:1013`
- **问题**：提示与文档均声明“申诉理由至少 4 个字”，但 `len(reason) < 4` 按 UTF-8 字节判断，两个汉字即可通过校验。
- **建议修法**：改用 `utf8.RuneCountInString(reason) < 4` 并补中文短输入边界测试。

### [KI-41] `Optional` `[neither]` `Verify.jsx`、`Stats.jsx` 与 `Assignments.jsx` 存在局部加载态或错误展示错位（附注）
- **位置**：`src/pages/Verify.jsx:67-88`（`handleFile`）、`src/pages/Stats.jsx:78-132`、`src/pages/Assignments.jsx:542-549`、`src/pages/Assignments.jsx:671`
- **问题**：`Verify.jsx` 过期哈希任务在 `finally` 无条件清除 `hashing`；`Stats.jsx` 成果任务详情与研究者详情共享单一 `detailLoading` 状态；`Assignments.jsx` 批量授权/撤销失败写入 `error`，而该 `error` 仅在创建任务表单区域渲染。
- **建议修法**：`Verify.jsx` 按 `requestId` 收尾 `hashing`，`Stats.jsx` 拆分两个独立加载标记，`Assignments.jsx` 区分创建任务与批量授权错误状态。

### [KI-42] `Optional` `[neither]` `seed.js` 逾期任务时间窗口过紧，易受出块耗时波动影响（附注）
- **位置**：`scripts/seed.js:92-99`、`scripts/seed.js:127-137`
- **问题**：演示脚本将逾期任务截止时间设为最新块时间戳加 3 秒，若建任务交易确认期间区块时间推进超过 3 秒则会触发合约 `"deadline in past"` 回滚（常规快速本地节点下未证明必败）。
- **建议修法**：适当放宽演示窗口或改用 Hardhat 显式推进链时间，确保脚本稳定性。

### [KI-43] `Optional` `[neither]` 独立核验页 `readRpcUrl` 未提前拒绝含用户信息 URL 且 CLI 空参数语义不明确（A12）
- **位置**：`verifier/app.mjs:79-90`（`readRpcUrl`）、`src/lib/handover-verifier.mjs:80-84`、`src/lib/handover-verifier.mjs:215-217`、`scripts/verify-handover.mjs:4-16`
- **问题**：含 `username`/`password` 的 RPC URL 在核心验证函数已被拒绝，但 `verifier/app.mjs` 未提前拦截，导致外层显示泛化的不可用文案；CLI 第 5 参数传入空字符串时被静默当作省略处理（v2 缺父证仍判 `unavailable` 不会误通过）。
- **建议修法**：在 `readRpcUrl` 提前检查并拒绝 `url.username || url.password` 并给出明确提示；CLI 按 `process.argv.length` 明确区分“未传”与“空路径”，并为状态码映射保留未知状态兜底。

### [KI-44] `Nit` `[neither]` `deploy-handover.js` 缺参时先抛地址解析错误导致末尾提示不可达（A14）
- **位置**：`scripts/deploy-handover.js:14-18`
- **问题**：在非 `handoverLocal` 网络下缺少管理员或锚定员环境变量时，空串直接传入 `ethers.getAddress('')` 提前抛解析异常，未进入第 16-18 行友好提示（传入零地址或两个相同合法地址仍可触发第 17 行）。
- **建议修法**：先判空并提示缺失变量名，再调用 `ethers.getAddress`。

### [KI-45] `Nit` `[neither]` `[Test]` `test-handover-qbft-timeout.mjs` 未接入 `package.json` 测试脚本（A14）
- **位置**：`scripts/test-handover-qbft-timeout.mjs`、`package.json:17-27`
- **问题**：该超时与重试单测可直接独立运行且无需启动 Besu，但未注册到 `package.json` 的 npm scripts 中。
- **建议修法**：将其加入 `package.json` 现有测试入口或独立脚本项，便于常规回归执行。

---

## 三、Performance & Scale（性能、容量与包体）

### [KI-46] `Required` `[release]` `[Scale]` 文本查重 `normalize` 全量转小写并按字节预分配 `[]rune` 造成不必要内存放大（B04）
- **位置**：`backend/internal/similarity/similarity.go:62-74`（`normalize`）、`backend/internal/handler/similarity.go:43-54`（`compareSimilarity`）
- **问题**：`normalize` 仅保留前 30 万有效字符，却先全量读入两份文件内容、调用 `strings.ToLower(text)` 与全量 `[]rune(...)` 转换，并按原始字节长度 `len(text)` 预分配切片，导致大文本请求产生显著内存开销（具体峰值倍数与 OOM 并发数尚未实测）。
- **建议修法**：改用 `for _, r := range text` 结合 `unicode.ToLower(r)` 流式遍历，按 `min(len(text), maxRunes)` 预分配并在达到上限后立即中止（同步配合 `[KI-24]` 标记截断）。

### [KI-47] `Required` `[release]` `[Scale]` 链索引器整段 `FilterLogs` 无区块分片且单次超时固定，大跨度同步易失败（B17c）
- **位置**：`backend/internal/chain/indexer.go:76-82`（`syncWithTimeout`）、`backend/internal/chain/indexer.go:132-235`（`sync`）
- **问题**：索引器每次以单一 `from..latest` 范围拉取五类事件且总超时固定 20 秒，在区块跨度较大或节点限制单次查询块数时可能反复超时而无法推进检查点。
- **建议修法**：按固定块高窗口分片扫描并在每片事务提交后推进检查点。

### [KI-48] `Optional` `[release]` `[Scale]` `HandoverVersion.PDF` 存入 SQLite 大 BLOB 配合单连接池可能排队阻塞其他请求（B17b）
- **位置**：`backend/internal/model/handover.go:13`（`HandoverVersion`）、`backend/internal/database/database.go:47-49`（`Open`）、`backend/internal/handler/handover.go:318-329`（`handoverFile`）
- **问题**：列表与批次准备查询已 `Omit("pdf")`，但下载 PDF 时通过 `SetMaxOpenConns(1)` 的单连接读取大 BLOB 到内存后再写入响应，并发上传/下载较大 PDF 时可能令其他数据库操作排队等待。
- **建议修法**：若目标负载包含大文件并发访问，将交接 PDF 改为受控文件系统对象存储（数据库仅保存路径与校验摘要），或评估 SQLite 读写分离配置。

### [KI-49] `Optional` `[release]` `[Scale]` 通用 `bindJSON` 缺 Body 大小上限且 HTTP 服务缺少读写与空闲超时（B16b）
- **位置**：`backend/internal/handler/response.go:45-51`（`bindJSON`）、`backend/cmd/server/main.go:86-90`
- **问题**：除交接部分路由单独包装 `MaxBytesReader` 外，通用 `bindJSON` 未统一限制请求体大小；`http.Server` 仅配置 `ReadHeaderTimeout`，缺少整体 `ReadTimeout`、`WriteTimeout` 与 `IdleTimeout`。
- **建议修法**：在 `bindJSON` 中默认包裹合理的 `http.MaxBytesReader` 上限（允许特殊路由覆盖），并为 `http.Server` 配置读写与空闲超时。

### [KI-50] `Optional` `[neither]` `[Scale]` `listBatches` 存在逐条统计查询且未命中索引时回退加载全部历史清单（B16a）
- **位置**：`backend/internal/handler/batches.go:364-382`（`listBatches`）、`backend/internal/handler/submissions.go:339-383`（`findProofForSubmission`）
- **问题**：`listBatches` 对每个批次单独执行一次 `BatchManifest` Count 查询；`findProofForSubmission` 在条目索引未命中时会加载并反序列化历史 `batch_manifests` 全表（命中即提前返回，未命中时随历史清单线性增长）。
- **建议修法**：`listBatches` 合并为单次聚合或 `IN` 查询；为旧清单保留兼容前提下，启动时回填 `batch_manifest_entries` 或限定回退查询范围。

### [KI-51] `Optional` `[neither]` `[Scale]` 文件上传与服务端核验将 `ParseMultipartForm` 内存阈值设为单文件上限（B16b）
- **位置**：`backend/internal/handler/files.go:28-29`（`uploadFile`）、`backend/internal/handler/verify.go:115-116`（`hashUploadedFile`）
- **问题**：两处已设置请求总上限并使用 `io.Copy` 流式处理，但将 `ParseMultipartForm` 内存缓冲阈值设成了 `s.cfg.MaxUploadBytes`（默认 50 MB），并发上传时内存占用随并发数叠加。
- **建议修法**：将 `ParseMultipartForm` 内存阈值收紧到合理小值（如 4–8 MB），超出部分交由临时文件承接并在 `defer RemoveAll()` 清理。

### [KI-52] `Optional` `[neither]` `[Scale]` `auth_nonces` 仅按请求地址清理过期记录，随机地址请求会导致表持续增长（B08）
- **位置**：`backend/internal/handler/auth.go:49-58`（`authNonce`）
- **问题**：签发新 nonce 时只执行 `WHERE address = ? AND expires_at < ?` 删除同一地址的旧记录，未认证调用方持续使用随机钱包地址请求 `/auth/nonce` 会导致过期行长期残留。
- **建议修法**：在写入或后台定时任务中按全局 `expires_at < ?` 批量清理过期 nonce 记录。

---

## 四、Architecture（架构与契约）

### [KI-53] `Required` `[release]` `openapi.yaml` 缺失全部交接接口定义且多处既有权限与参数说明漂移（A11 / 附注）
- **位置**：`backend/internal/handler/openapi.yaml:269-321`、`backend/internal/handler/openapi.yaml:679-695`、`backend/internal/handler/openapi.yaml:1013`、`backend/internal/handler/users.go:157-187`、`backend/internal/handler/submissions.go:138-149`
- **问题**：`/api/v1/handover` 下的 9 个路由在 OpenAPI 规范中完全缺失；既有规范中 `/users/{id}/role` 与 `/users/{id}/wallet` 描述为“教师/管理员”，实际仅允许 `admin`；`/submissions` 声明了 `student` 查询参数但处理器仅读取 `late`/`duplicate`（未读 `student`）；申诉理由校验差异见 `[KI-40]`。
- **建议修法**：补齐 9 个交接路由定义，并同步修正上述角色、查询参数与校验说明以对齐实际处理器行为。

### [KI-54] `Optional` `[neither]` GoLand 后端运行配置硬编码根目录模块名 `ChainProof-handover` 存在可移植性风险（A06 / B10）
- **位置**：`.run/Handover 3 - Backend.run.xml:3`、`README.md:18`、`README.md:81`
- **问题**：共享配置写死 `<module name="ChainProof-handover" />`，与 README 约定目录名一致但与当前仓库名 `ChainProof` 不同；一键 `npm run demo:handover` 不依赖该 XML，未实跑 GoLand 前无法断定必败，且单改为另一固定名只会转移问题。
- **建议修法**：在 GoLand 中以不同仓库目录名验证分步启动，采用经验证的可移植模块配置并同步 README 说明。

### [KI-55] `FYI` `[neither]` `SubmissionRegistry` 允许全零摘要与任一教师切换任务状态，需明确产品约束（附注）
- **位置**：`contracts/SubmissionRegistry.sol:127-132`（`setAssignmentActive`）、`contracts/SubmissionRegistry.sol:145-194`（`submit`）
- **问题**：合约未禁止全零 `fileHash`，且 `setAssignmentActive` 按 `TEACHER_ROLE` 判权而非仅任务创建者；当前文档未见明确禁止全零摘要或限制仅创建者开关任务的合约约束。
- **建议修法**：作为后续合约版本的产品约束确认，避免在无契约变更依据下改动现有链上权限语义。

### [KI-56] `FYI` `[neither]` `hardhat.config.js` 本地 `solc` 版本与 `package.json` 范围存在重锁漂移可能（附注）
- **位置**：`hardhat.config.js:7-22`、`package.json:39`、`package-lock.json`
- **问题**：当前 `package-lock.json` 锁定 `solc` 为 `0.8.24`，与 `hardhat.config.js` 一致且无现实漂移；但 `package.json` 使用 `^0.8.24`，重新生成锁文件时可能升级编译器版本而绕过本地子任务匹配。
- **建议修法**：重锁依赖时校验 `solc` 实际版本，或按需精确锁定版本声明。

### [KI-57] `FYI` `[neither]` `merkle.Build` 奇数末叶复制约定需与数量校验契约保持一致（附注）
- **位置**：`backend/internal/merkle/merkle.go:61-87`（`Build`）、`src/lib/merkle.js:29-53`（`buildMerkleTree`）
- **问题**：Go 与 JS 两端均约定奇数节点复制末叶，单纯依赖根值不能替代条目数量与唯一性校验；为保证历史批次兼容不应直接更换树形。
- **建议修法**：保持现有树形不变，优先通过 `[KI-15]` 与 `[KI-23]` 补齐数量、唯一性与路径长度校验。

---

## 五、Readability & Lean（可读性与精简）

### [KI-58] `Nit` `[neither]` `[Lean]` `start-handover-demo.js` 保留未使用常量 `RPC_CHAIN_ID_HEX` 且 `Handover.jsx` 重复定义签名类型（A14）
- **位置**：`scripts/start-handover-demo.js:21`、`src/pages/Handover.jsx:11-22`、`src/lib/handover.mjs:7-18`
- **问题**：`RPC_CHAIN_ID_HEX` 无引用；`Handover.jsx` 重复手写了与 `handover.mjs` 完全相同的 EIP-712 `Delivery`/`Receipt` 类型定义。
- **建议修法**：删除死常量，从 `src/lib/handover.mjs` 导出并复用类型常量。

### [KI-59] `Nit` `[neither]` `[Lean]` `chain/client.go` 存在重复 ABI 方法查找，且 `AssignmentEvents` 额外查询未持久化区块时间（B20）
- **位置**：`backend/internal/chain/client.go:80-84`（`call`）、`backend/internal/chain/client.go:102-294`、`backend/internal/chain/events.go:380-397`（`AssignmentEvents`）
- **问题**：8 个读方法在 `call()` 内部已查 ABI 方法的前提下又前置重复调用 `c.method()`；`AssignmentEvents` 额外发起 `BlockTime` RPC 但 `saveAssignment` 并未持久化 `CreatedAt`。注：`AllSubmissions` 与 `Batches` 为 `Reader` 接口方法且被 `backend/internal/chain/integration_test.go:40-52` 调用，不应视作死代码直接删除。
- **建议修法**：移除冗余前置 `c.method()` 检查；确认无调用方依赖 `Assignment.CreatedAt` 后省去多余 `BlockTime` RPC。

### [KI-60] `Nit` `[neither]` `[Lean]` `submissions.go` 重复实现单条记录查询鉴权且 `files.go` 函数注释错位（B20）
- **位置**：`backend/internal/handler/submissions.go:176-196`（`getSubmission`）、`backend/internal/handler/submissions.go:318-337`（`loadPermittedSubmission`）、`backend/internal/handler/files.go:167-168`、`backend/internal/handler/files.go:245`
- **问题**：`getSubmission` 与 `loadPermittedSubmission` 逻辑完全重复；`sanitizeFileName` 的注释误放在 `listFiles` 上方。
- **建议修法**：让 `getSubmission` 直接复用 `loadPermittedSubmission`，将注释移回 `sanitizeFileName` 上方。

### [KI-61] `Nit` `[neither]` `[Lean]` 前端存在未消费导入/属性/死导出及多页重复的任务标题与时间格式化逻辑（B20）
- **位置**：`src/pages/Files.jsx:3`、`src/App.jsx:342`、`src/components/Layout.jsx:46`、`src/lib/hash.js:27-31`、`src/pages/Dashboard.jsx:5`、`src/pages/Records.jsx:8`、`src/pages/Verify.jsx:8`、`src/pages/Appeals.jsx:13-23`、`src/pages/AuditLogs.jsx:38`、`src/pages/Files.jsx:7-17`、`src/pages/Profile.jsx:19-28`
- **问题**：`Files.jsx` 未消费 `Badge` 导入，`App.jsx` 传给 `Submit` 的 `submissions` prop 未使用，仓内未见 `NAV_ITEMS` 与 `sha256Text` 的消费方；3 个页面重复定义相同 `assignmentTitle`，多个页面各自手写 `toLocaleString` 时间格式化（日期/分钟/秒精度有别）。
- **建议修法**：移除确认无外部消费的导入/属性，将 `assignmentTitle` 与统一精度时间格式收口到 `src/lib/format.js`；删除 `NAV_ITEMS`/`sha256Text` 前确认无外部脚本引用。

### [KI-62] `FYI` `[neither]` `[Lean]` `config.Config.Env` 与 `chain.Deployment.RPCURL` 当前未见后续消费方，调整前需确认兼容性（B20）
- **位置**：`backend/internal/config/config.go:17`、`backend/internal/chain/deployment.go:12`
- **问题**：`cfg.Env` 当前在后端无后续读取，`Deployment.RPCURL` 在后端结构体反序列化后无引用；但前者直接服务于 `[KI-02]` 生产配置校验，后者属于 `src/deployment.json` 序列化结构字段。
- **建议修法**：保留 `Env` 供 `[KI-02]` 使用，保留 `RPCURL` 以兼容部署清单结构与潜在的 `chainId`/RPC 一致性检查。
