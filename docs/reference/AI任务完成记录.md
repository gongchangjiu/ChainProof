# ChainProof AI 任务完成记录

每轮记录范围、改动、验收命令与实际结果、失败和回滚复测、验收检查点。正式验收未通过时暂停下一轮。测试先行阶段的预期失败作为 RED 单独记录。

## 第 1 轮｜科研成果交接凭证协议

- 状态：验收通过。
- 上一轮基线：`35e3e25cbae982021f5770f8b1a51dd9dd1c83d7`。
- 实施分支：`feature/handover-protocol-v1`。
- 本轮范围：固定签名及哈希协议，建立 JavaScript 和 Go 的实现与共用测试向量，运行旧功能回归。
- 测试先行检查点：`9806d99352a157ce9d988207475050f3645380e9`。`hardhat test test/handover-protocol.js` 因缺少协议模块失败，`go test ./internal/handover` 因协议类型和函数尚未实现编译失败，均为预期 RED。
- 验收代码提交：`1d2c0a86e2f86aef762639fad483c526467a4246`。通过标签 `chainproof-handover-r1` 可检出含本轮文档的完整验收版本。回退标签 `chainproof-handover-r0` 对应第 1 轮基线。

### 验收证据

| 命令 | 实测结果 |
|---|---|
| `npm test` | 退出码 0。22 项通过，其中新增协议测试 3 项，既有合约测试 19 项 |
| `npm run build` | 退出码 0。Vite 构建通过，保留基线中的 CJS API 与资源体积提示 |
| `go test -count=1 ./...`（`backend`） | 退出码 0。后端包和新增协议测试通过。依赖外部 RPC 的旧集成用例按项目既有条件运行 |
| `go test -count=1 -cover ./internal/handover`（`backend`） | 退出码 0。Go 协议包语句覆盖率 90.4% |
| `go vet ./...`（`backend`）与 `git diff --check` | 退出码均为 0 |

Node.js 24.16.0、npm 11.13.0、Go 1.25.0。两种实现读取同一份 [固定测试向量](../../test/fixtures/handover-v1.json)，核对 PDF 字节、ABI 元数据、EIP-712 交付与签收摘要、版本承诺和 Merkle 路径。覆盖内容变更、签名角色错配、链 ID 或合约域变化、非规范编码和缺失签收。示例 PDF 字节与签名仅供测试。

### 失败、回退与复测

首次正式验收中，Go 测试夹具用不可空的 `hexutil.Bytes` 解码 v1 的 `receiverSignature: null`，报告 `json: cannot unmarshal non-string into Go struct field .Versions.ReceiverSignature of type hexutil.Bytes`。当次批处理最终退出码为 0，但 Go 输出明确失败，因此判定该轮未通过。保留失败差异，在独立的 `ChainProof-handover-baseline` 工作树检出基线 `35e3e25cbae982021f5770f8b1a51dd9dd1c83d7`。基线复测通过 19 项合约测试、前端构建和 Go 全量测试。将 Go 夹具的可空签名显式解码为指针，再用逐条检查退出码的命令复测。上表均为修正后的结果。

## 第 2 轮｜链上登记合约和独立部署

- 状态：验收通过。回退点 `chainproof-handover-r1`，验收标签 `chainproof-handover-r2`。
- [登记合约](../../contracts/PublicationRegistry.sol) 只追加批次，拒绝零输入和重复编号，分离管理员与锚定角色。锚定账户轮换后，旧批次和证明仍可查询。
- [部署脚本](../../scripts/deploy-handover.js) 默认使用单独的 `handoverLocal` 网络（本地 18545 端口），生成含链 ID、创世哈希、合约地址、部署回执定位和 ABI 的清单。清单默认写入忽略的 `handover-deployments/handoverLocal.json`。
- RED 提交 `00810df`。5 个新测试在合约编写前均因 `HH700: Artifact for contract "PublicationRegistry" not found` 失败。GREEN 提交 `a474990d22ffc8180e1331701f8109eaccf09df3`。
- `npm test` 通过 27 项，新增登记合约测试 5 项。`npm run build`、后端 `go test -count=1 ./...` 与 `go vet ./...`、`git diff --check` 通过。正式验收阶段无失败。
- 在另起的 Hardhat HTTP 节点执行 `npm run deploy:handover`，核对生成清单和 RPC 链身份，通过独立锚定账户实际提交两叶批次，读回批次根并核验 v2 证明。锚定交易为 `0xaa6520c04b5ceb2c31533452c0a5d8779fa520382e036af4121390140e8a7c0f`。测试结束已关闭临时节点。旧部署清单的文件摘要前后一致。

## 第 3 轮｜交付、签收、批次确认及导出

- 状态：验收通过。上一轮 `chainproof-handover-r2`，本轮 `chainproof-handover-r3`。测试先行提交 `4193f77`（接口与协议辅助函数未实现，预期编译失败），验收代码 `b91465e6073908151400247cacdaeed1c0870e8b`。
- 增加科研交接页面、参与钱包限制、SQLite 私有原件与交付状态、v1 冻结、v2 父引用和签收。接收页面在浏览器内复算 PDF 字节哈希。锚定员通过钱包发送交易，后端从交付链核对已成功的登记回执和合约数据，再开放凭证导出。支持拿原交易哈希安全重试确认。
- 首次全量复测发现 `TestConfirmAnchor/deployment_changes_during_state_check` 未拒绝核验过程中更换的部署区块。上一轮独立工作树切换到 `chainproof-handover-r2`，原有 27 项 Hardhat 测试、前端构建和 Go 全量测试通过。第三轮将部署区块的当前哈希核对移到历史状态查询之后，再复测通过。后续命令显式检查原生命令退出码，以避免吞掉 Go 测试退出码。
- 最终 `go test -count=1 ./...` 与 `go vet ./...`、`npm test`（27 项）、`npm run build`、`git diff --check` 均通过。`node scripts/test-handover-flow.mjs` 使用真实 Go HTTP 服务、SQLite、三个测试钱包和 Hardhat RPC 实测两版提交、签收、成功登记、重复确认、两版凭证复算。临时链登记交易 `0x844ffc9909e5d646f777fe0a1019478fc53ca77e88044a35177f919d0cadb27f`。脚本使用真实协议测试钱包，浏览器 MetaMask 交互留作团队手测。

## 第 4 轮｜独立核验与 Hardhat 整体验收

- 状态：验收通过。回退点 `chainproof-handover-r3`，本轮验收标签 `chainproof-handover-r4`。RED 提交 `d13a054`（独立模块缺失），GREEN 提交 `51e301175bcdb37f6a414a8daec21d87fc85ba9b`。
- [独立核验核心](../../src/lib/handover-verifier.mjs) 同时服务于 [浏览器页面](../../verifier/index.html) 和 [CLI](../../scripts/verify-handover.mjs)。以单独取得的部署与角色配置为信任入口，分项复核文件、元数据、交付、签收、父版和链上登记。读者留存原件与凭证后，工具不访问业务数据库或 API。
- Hardhat 30 项通过。Go 全量测试和 `go vet`、`npm run build`、`npm run build:verifier`、`git diff --check` 通过。关闭真实 Go 服务后，CLI 从临时 Hardhat 节点完成正向核验。错配版本、改一个字节和改标题被发现。停止 RPC 后，文件仍可比对，链上项显示无法核验。该次锚定交易 `0xc4fb138d3abf258dd1f4eb3ac5e3419d24eb35c999ea796e863337c343886696`。
- 无头 Edge 对独立生产构建实测了 v1、v2、错文件、RPC 503、畸形 JSON 与 320px 单栏布局。该浏览器测试采用模拟 RPC。真实 RPC 与主站停服组合场景由独立核心与 CLI 自动化脚本验证。

## 第 5 轮｜Besu 四验证节点与整体验收

- 状态：实现和整体验收通过。回退点 `chainproof-handover-r4`，验收标签 `chainproof-handover-r5`。先行测试提交 `3989ebc`，预期报缺少 QBFT 启动模块。代码提交 `9f86b5a0b6cdf8babdf57c3b1408629a4082226c`。
- 使用 Besu 25.6.0 和已校验的 Zulu Java 21.0.13.1。四个 Besu 进程各有身份、密钥、数据目录和 RPC，使用同一创世配置和节点许可列表。新增登记合约使用 Berlin EVM 目标，以匹配测试链，原有作业合约保持 Cancun。Java 与 Besu 便携包完整下载后以官方 SHA-256 核对。首次下载方式遇到超时，改用系统 HTTP 下载并以 Windows `tar.exe` 解包后成功。
- 从代码提交的干净签出，复用与锁文件对应的已安装依赖，重跑 `npm test`（30 项）、`npm run build`、`npm run build:verifier`、后端 `go test -count=1 ./...`、`go vet ./...`、`node scripts/test-handover-flow.mjs`、`npm run test:handover:besu` 和 `git diff --check`。全部通过，工作树无修改。该轮正式验收无测试失败。
- Hardhat 端到端复测登记交易 `0x672312161e2b5c99ac00235f04e5ff62c7744134a657c0bf568b19cbb37fc898`。Besu 使用链 ID 13371，登记合约 `0x81B6c41605789f22F2A5B67A4c44274baD61d9AA`。真实交接批次 1 的交易 `0xb2c8618733c08c4a360d3f4ed418165117ab44b1f92f77a0686aafc7ee135f1a`，四节点确认区块 16 的哈希为 `0x541a5ba95b79be7052089d3790de873f0f93c19873fad4787743be9fee258232`，批次根为 `0xe97d7f72ba2e5a280b7e163b700c489c759862f5138c4fd4a2a0c5b68b780a19`。Go 停止后从另一个节点核验成功。
- 停止节点 1，确认其 RPC 不可达。剩余节点确认批次 2 的交易 `0x5faeee7bfb57337c7b35e290a55a41dbd9cfb3fe45a818dc6099e4630885b2fb`。三个节点核对区块 22 的哈希 `0xa7a985d3d2597f77e013fc60ce2ba6d845a85d29f2219c2678dff439ca774578`、批次根及证明均一致。临时网络结束后清理，交易编号作为实测记录保留，复现时会产生新交易编号。

## 第 6 轮｜独立审查修复

- 验收基线 `chainproof-handover-r5`（`4b8e5f1`），修复版标签 `chainproof-handover-r6`。启动科研交接前验证 JWT 密钥。真实 Go 进程拒绝缺失、默认及占位三种配置，配置测试另覆盖长度边界与旧作业模式。
- 独立核验检查 v1、v2 的批次编号、Merkle 根及互相对应的兄弟叶。新增回归证明旧版接受一对各自有效但分别登记的凭证，修复后拒绝。已验收的同批凭证仍可通过。
- 锚定恢复先查链上批次，再查交易与回执。已登记时恢复确认，仍待确认时保留原记录。RPC 同时查不到交易和回执或交易明确失败时，用户可复查并清除本地记录。九项回归覆盖状态分类、冲突和复查。
- 交付方可原子替换 v1、v2 的未签名草稿。替换和签名更新均核对当前状态，签名更新还核对所验签的摘要。接口测试覆盖错权限、无效替换、两版替换、旧签名和签署冻结。
- 集成期间首次真实流程因 GORM 的数据库列映射失败。另在独立工作树检出 `chainproof-handover-r5`，30 项 Hardhat 测试、Go 全量测试和旧端到端流程通过。修复改用模型字段映射后重跑整轮。
- 最终通过 `npm test`（41 项）、`npm run build`、`npm run build:verifier`、`go test -count=1 ./...`、`go vet ./...`、`git diff --check` 与真实 Hardhat 流程。`node --test scripts/test-handover-qbft-timeout.mjs` 的两项测试通过。用 1 毫秒的启动上限实测退出码 1，并确认四个节点均输出高度、对等节点数和交易诊断。
- 连续两次运行 `npm run test:handover:besu` 均通过。每次都先确认四节点的验证者集合与共同区块，停止节点 1 后等剩余节点共同出块，再提交和核对批次 2。两次停机后批次分别在高度 44 和 33 确认，交易分别为 `0x3701046fe943f5b560bd6280f90aeac54619b1b47f24de812fc839f63367a8a9` 与 `0xf7c123a5c81d98ce661ad6c94fc181ffef618502f89fd05ad7f7da0380b84f6a`。真实 MetaMask 浏览器交互仍按手测指南复核。

交付目标为 GitHub 仓库 `gongchangjiu/ChainProof` 的 `feature/handover-protocol-v1`。WorkBuddy 快照从同一验收提交导出，提交号与发布核对结果写入快照内《归档说明》。手测与恢复见 [科研交接手测与答辩演示](科研交接手测与答辩演示.md) 和 [AI 交接文档](AI交接文档.md)。

## 第 7 轮｜统一科研工作台与一键演示

- 状态：实现、自动回归和本地启动集成验收通过；真实 MetaMask 弹窗仍列为人工手测。基线为 `chainproof-handover-r6`，分支保持不变。
- 产品口径：单方“成果提交与留证”和多方“版本交接与签收”是同一科研工作台的两条证据路径。旧 UI/后端提示中的作业、课程、学生、教师、学号等改为科研成果留证语境；内部 API、模型和旧接口字段兼容不改，避免破坏既有数据与测试。
- 统一入口：React 侧边栏按工作台/成果证据/项目与协作/档案与治理分组；总览提供两条路径入口、适用场景与统一证据说明；版本交接页标签、占位和网络提示同步改称版本登记网络。旧浏览器构建的标题与元信息更新为科研成果留证与版本交接。
- GoLand 启动：根目录 `.run/` 四个共享配置为 Chain、Prepare、Backend、Verifier；Go 运行配置显式绑定根模块，工作目录为 `backend`。`scripts/prepare-handover-demo.js` 统一检查同一 Hardhat RPC，幂等部署/复用 PublicationRegistry 与 SubmissionRegistry，构建前端，生成 Remix 可选 ABI、演示可信清单，并保留已有数据库地址/JWT 密钥写入本地 `.env`。同链幂等复用修复了 RPC 十六进制 chainId 与清单十进制值直接字符串比较的问题。
- 集成实测：在 GoLand 启动 Backend，确认新编译进程从 GoLand 临时目录运行，实际监听 8080；统一准备脚本部署并第二次复用两个合约，重启后 `/health` 返回 `chain: ok`、`database: ok`；托管静态页标题与新统一工作台截图核对通过（两条路径、分组导航、统一网络地址显示）。完整前端与独立核验页生产构建通过。
- 回归结果：`npm test` 41 passing；`go test -count=1 ./...` 所有 Go 包通过；`go vet ./...` 与 `git diff --check` 退出码 0；`node scripts/test-handover-flow.mjs` 返回真实 Hardhat RPC 的两版签署、签收、批次确认、两版凭证导出，并在关闭业务端后完成独立核验、父版/错配/篡改检测及 RPC 停止时无法核验，全部通过。该脚本用临时环境，不复用本地数据库。
- 目标复核补强：检查准备脚本时发现旧实现虽打印“保留 DATABASE_URL/JWT_SECRET”，实际会覆盖已有值。已改为读取已有非空值并保留，缺失时才使用默认演示库或生成随机 JWT；`npm run test:prepare-demo` 新增 5 项回归，覆盖本地配置保留、首次随机密钥、十六进制/十进制 chainId 归一、创世哈希和字节码校验、旧合约地址与 ABI 判重。实际对 GoLand 启动的 18545 链重复运行 Prepare，两套合约均复用，准备前后数据库地址和 JWT 摘要一致。
- 文档：README 与手测手册改为当前统一口径，明确 Remix 只是可选只读核对工具，不是启动依赖；旧 `docs/00`–`docs/10` 保留为历史单方模块材料。未新增或改写协议密码学，不把本次界面/启动集成验收声称为新的保密或法律保证。

## 第 8 轮｜交接演示一键启动总控与测试文档更新

- 状态：实现、自动回归、隔离真实全栈冒烟及文档更新通过。基线为第 7 轮工作树（分支 `feature/handover-protocol-v1`）；本轮没有创建新提交、未推送，真实 MetaMask 弹窗与四节点 Besu 人工演示仍不在本轮自动验收范围。
- 总控：[`scripts/start-handover-demo.js`](../../scripts/start-handover-demo.js) 导出 `runDemo` 及端口、RPC、健康检查、参数解析辅助函数，并提供 CLI。按 Chain → 统一 Prepare → 临时目录 Go 后端 →（可选）独立 Vite 核验页顺序启动；默认 RPC `18545`、HTTP `8080`，`--with-verifier` 时核验页 `5174`。`HANDOVER_DEMO_RPC_PORT`、`HANDOVER_DEMO_HTTP_PORT`、`HANDOVER_DEMO_VERIFIER_PORT` 可改端口；未知参数、非法端口、目标已监听或依赖开始失败时直接报错，不结束既有服务。
- 就绪与清理：RPC 等待核对 `eth_chainId`（默认 31337）；后端轮询 `/api/v1/health`（注：实际总控代码轮询 `/health`，后端同时注册 `/health` 与 `/api/v1/health` 两个等价路由）并核对 `status`、`database`、`chain` 都为 `ok`；带核验页时再等待其 HTTP 入口。任一依赖失败、运行中后端异常退出或收到中止信号都会回收本次已启动子进程；Windows 使用 `taskkill /T /F`，POSIX 回收对应进程组，并释放临时 Go 构建目录。Go 源码只编译到系统临时目录，不在仓库新增可执行文件。
- 统一准备脚本的配套修正：[`scripts/prepare-handover-demo.js`](../../scripts/prepare-handover-demo.js) 接受/读取总控传入的隔离 RPC、HTTP 端口与部署清单路径，后端 `.env` 写回 `HANDOVER_RPC_URL`、`CHAIN_RPC_URL`、`HANDOVER_DEPLOYMENT_FILE` 与 `HTTP_PORT`；已有数据库地址与 JWT 密钥等非空配置继续保留，缺失时才初始化，避免多环境互相覆盖。登记网络设置仍刷新到本次链。 [`scripts/test-prepare-handover-demo.cjs`](../../scripts/test-prepare-handover-demo.cjs) 新增对应回归，合计 6 项通过。
- 一键入口：`package.json` 增加 `demo:handover`、`demo:handover:all`、`test:demo-stack`；GoLand 新增共享运行配置 [`.run/Handover 0 - All.run.xml`](../../.run/Handover%200%20-%20All.run.xml)，默认覆盖完整工作台链路，原 Chain、Prepare、Backend、Verifier 四个分步配置保留；独立核验页按选项启动，不是无参数默认常驻进程。
- 自动回归：新增 [`scripts/handover-demo-stack.test.js`](../../scripts/handover-demo-stack.test.js)，`npm run test:demo-stack` **7/7 通过**，覆盖参数与默认值、端口占用不伤已有服务、RPC 链身份与未就绪/错误响应、health 三字段门禁、真实 Node fixture 下的顺序与透传/中止清理、Prepare 失败清理本地链、后端异常退出传播。`npm run test:prepare-demo` **6/6 通过**。本轮只改启动/测试/文档相关文件，没有修改链上协议、合约逻辑或 Go 业务实现；既有 `npm test` 41 项是前轮基线，不把前轮结果写成今天重跑。
- 真实隔离冒烟：临时副本 `chainproof-handover-smoke-*` 不复制原 `backend/.env` 与 `backend/data`，`node_modules` 仅联接复用依赖；用随机空闲端口 `13993/13994/13995` 启动真实 Hardhat、统一 Prepare、临时 Go 后端、SQLite、工作台静态托管与独立 Vite 核验页。确认 Prepare 编译部署两个登记合约、生成两套部署清单与前端 `dist/`，后端健康检查通过、两个页面可访问；`AbortSignal` 中止后三个端口均拒绝连接、临时副本删除，未触碰当时已被 GoLand 占用的 18545/8080。CLI 帮助退出 0；目标端口占用下 `npm run demo:handover` 退出 1。临时冒烟脚本随后删除，只保留可重复运行的两个 npm 回归入口。
- 文档：更新 [README](../../README.md)（一键入口、端口/环境覆盖、数据与清理边界、分步保留、测试结果）、[科研交接手测与答辩演示](科研交接手测与答辩演示.md)（一键与分步操作、鉴权/钱包手测提醒、回归命令）、[测试报告](../05-测试计划与报告.md)（第 12 节：7+6 用例逐项结果、真实隔离冒烟证据与边界；旧章节明确保留历史口径）、[部署使用与演示](../10-部署使用与演示.md)、[开发与部署手册](../06-开发与部署手册.md)（新增第 3.0 节和当前入口提示，旧单方流程保留）。测试文档区分自动回归/真实进程冒烟、人工钱包测试，以及“在现有数据库上启动”和“隔离副本”不同语义，不把一键总控描述成自动复制仓库或清理数据库。Node 24 直接 `node` 启动的回退 npm 命令有 `DEP0190` 提示，不影响本轮通过；GoLand/npm 入口不受影响。

## 第 9 轮｜默认端口避让（18080）与隔离代理代测（2026-12-21）

- 状态：端口迁移回归与隔离代理代测通过；人工验收清单保留需真实 MetaMask 与界面走查的 23 项（含 2 项残留）。基线提交 `61f2273`，相关提交 `1561a62` 与 `cf53994`。
- 默认端口避让：实测确认 Windows 上 Steam CEF 调试服务占用 `8080` 会导致业务页面返回 404 或 Steam 页面；将工作台后端、准备脚本与前端代理默认端口调整为 `18080`（RPC 维持 `18545`，独立核验页维持 `5174`）。回归 `npm run test:demo-stack`（7/7）、`npm run test:prepare-demo`（6/6）、Go 全包测试、`go vet ./...` 与 `npm run build` 均通过，详录见 [05-测试计划与报告 第 13 节](../05-测试计划与报告.md#13-2026-12-21-默认端口避让与文档验收细化)。
- 隔离代理代测：在系统临时副本与独立端口（`18645/18180/5299`）上实跑 `npm test`（41 passing）、Go 全量测试（82 run / 81 pass / 1 skip）、`node scripts/test-handover-flow.mjs`、独立核验页真实浏览器 E2E（含停业务后端正例与原件篡改检测，见 [13-P0-06独立验收实测记录](../13-P0-06独立验收实测记录.md)）、18 例 CLI 矩阵、三端口冲突拒绝、同链重复 Prepare 幂等及换链后旧证失败关闭与索引隔离。人工验收指南 [11-验收测试指南](../11-验收测试指南.md) 据此精简为 23 项保留项（含 `TC-P2-01`、`TC-P2-03` 残留），全部脱敏证据归档于 [2026-12-21 代理代测记录](../evidence/2026-12-21-agent-acceptance/README.md)，报告口径见 [05-测试计划与报告 第 14 节](../05-测试计划与报告.md#14-2026-12-21-代理隔离代测与人工范围精简v32)。
- 已知问题台账：新增全仓活台账 [docs/known-issues.md](../known-issues.md)（`cf53994`），按安全、正确性、性能、架构与可读性分轴登记审查发现与阻塞级别。

## 第 10 轮｜全栈性能优化、合并 `master` 与全仓文档对齐（2026-12-23/24）

- 状态：性能优化分支与功能分支均已合入主仓库 `ChainProof` `master@fbd8222`，自动回归全部通过；真实 MetaMask 弹窗与四节点 Besu 仍按手测文档人工验证。
- 全栈性能优化（`perf/plan-a-optimization@0c3ed59` → `c378530`）：
  - 数据库与算法：SQLite WAL 读写分离、URI 编码、复合索引与只读查询（`de8c686`）；流式文本查重与低分配 Merkle 树（`e2407c9`）。
  - 后端服务与链交互：流式文件上传核验、流式 Gzip、静态资源缓存与原子限流（`1ab57f0`）；链索引器合并分片同步、Handover 长连接与链查询缓存（`92f23c3`）；前端登录缓存、401 合并重试与后端角色对账（`084dbb9`）。
  - 核验器、前端与脚本：独立核验器 WebCrypto SHA-256、并发去重 RPC 缓存与本地 Merkle 防伪（`c8579be`）；Vite 拆包、路由懒加载与渲染分页（`aae8978`）；`start-handover-demo.js` 在启动本地链与 Prepare 时后台并行编译 Go 后端，`prepare-handover-demo.js` 调整为两套合约都落盘后再构建前端（`0c3ed59`）。
- 合并、台账核销与文档对齐：合入性能分支后核销多项已知问题（`7fab6bc`），随后将 `feature/handover-protocol-v1` 合入 `master@fbd8222`；本次并随 `openapi.yaml` 补齐核销 `KI-53`，并统一刷新全仓活跃与历史归档文档口径。
- 2026-12-24 实跑自动回归（`master@fbd8222`）：
  - 根目录：`npm test` **41/41**、`npm run test:demo-stack` **8/8**、`npm run test:prepare-demo` **7/7**、`node --test scripts/frontend-perf.test.mjs` **6/6**、`node --test scripts/test-handover-qbft-timeout.mjs` **2/2**。
  - 前端构建：`npm run build`（208 模块、0 告警）与 `npm run build:verifier`（153 模块）通过。
  - 后端（`backend/`）：`go vet ./...` 通过；`go test -count=1 ./...` 覆盖 9 个测试包，**114 run / 113 pass / 1 skip**；5 项 Go 性能基准通过。
  - 详录见 [05-测试计划与报告 第 15 节](../05-测试计划与报告.md)，未修复问题继续追踪于 [docs/known-issues.md](../known-issues.md)（含 `.run/Handover 3 - Backend.run.xml` 模块名 `KI-54` 等）。
