# 链证 ChainProof

**面向科研协作的成果留证与版本交接平台**

ChainProof 把两类真实需求放进同一个科研工作台：

| 路径 | 解决什么 | 核心证据 |
|---|---|---|
| **成果提交与留证**（单方留证） | 研究报告、实验数据、图表、手稿或团队内部交付物在某个时间点已经形成，提交者希望在平台之外也能自行复核 | PDF 原始字节 SHA-256、研究者钱包签名、提交者、成果任务、区块时间、批次 Merkle 凭证 |
| **版本交接与签收**（多方确认） | 跨机构联合研究中，交付方和接收方需要确认“交付的是哪一版、双方分别确认了什么”，而不是只证明一批同名文件存在 | 同一成果的 v1/v2 版本承诺、交付方对 v1/v2 的 EIP-712 交付声明、接收方对 v2 的签收声明、同批 Merkle 路径、链上登记与可长期留存的 JSON 凭证 |

两条路径共用一个 React 工作台、一个 Go 后端、一个本地 RPC 与同一套证据档案。内部 API、数据库字段仍保留 `course / assignment / submission / student / teacher` 等兼容名称，界面与用户可见文案已统一为“科研项目、成果任务、成果提交、研究者、项目负责人”等术语；这不是两套互不相干的系统。

> 面向课程设计与答辩。链上登记证明“某份文件摘要与声明在对应区块登记并由哪个地址确认”，不自动证明原创、学术质量、署名身份的法律效力或接收方对内容的学术认可。

## 一、在 GoLand 里启动（推荐，不需要外部终端）

前提：用 GoLand 打开**仓库根目录**（当前 `master` 仓库名为 `ChainProof`），而不是只打开 `backend`。共享运行配置位于项目根的 `.run/`，需要本机已安装 Go 1.25、Node.js 与 npm。第一次取仓库若还没有 `node_modules`，在 GoLand 的终端或 npm 工具窗口对根目录执行一次 `npm ci`；依赖安装不属于每次启动步骤。

> 提示：`.run/Handover 3 - Backend.run.xml` 当前绑定 `<module name="ChainProof-handover" />`（见 `docs/known-issues.md` KI-54）。若本地根目录名为 `ChainProof`，使用 **Handover 0 - All** 不受影响；使用分步 **Handover 3 - Backend** 前如 GoLand 提示模块不存在，请先在运行配置中将模块切换为当前根模块。

### 一键自动启动（推荐）

在 GoLand 右上角运行配置下拉框选择 **Handover 0 - All**（对应 `npm run demo:handover`）。这一个进程会启动 Hardhat 并执行统一 Prepare（同时在后台并行把 Go 后端编译到临时目录，且在两套合约均落盘后再执行前端构建），完成后运行后端并托管前端；无需逐个点运行，也无需先在终端手动启动节点。

- 默认工作台为 `http://127.0.0.1:18080`，RPC 为 `http://127.0.0.1:18545`，后端健康检查为 `http://127.0.0.1:18080/health`。默认避开 `8080`，因为 Windows 上 Steam 的 CEF 调试服务可能占用 `127.0.0.1:8080`，与 Go 后端的监听冲突；已有终端若显式设置了 `HTTP_PORT=8080`，重启前仍以该旧端口为准。需要同时启动独立核验页（默认 `http://127.0.0.1:5174`）时，在仓库根执行 `npm run demo:handover:all`（或给 `demo:handover` 追加 `-- --with-verifier`）；也可以只另外运行 **Handover 4 - Verifier**。
- 启动前会检查目标端口；只要 RPC、后端或（启用核验页时）核验页端口已被占用，就报错退出，**不会结束已有节点或后端**。需要并行保留旧环境时，可设置 `HANDOVER_DEMO_RPC_PORT`、`HANDOVER_DEMO_HTTP_PORT`、`HANDOVER_DEMO_VERIFIER_PORT` 后运行总控；钱包网络与核验页里的 RPC 要相应改成新的 RPC 地址。
- 总控仍会把本次构建、部署清单和本地配置写到当前仓库，并使用 `backend/.env` 里已有的数据库地址或默认演示库（保留已有数据库地址和 JWT 密钥）。Go 二进制只存在于临时目录；退出时不会提交任何文件。按 `Ctrl+C` 或在 GoLand 点停止，只清理本次总控启动的子进程。
- 需要逐步观察 Chain、Prepare、Backend、Verifier 的日志时，保留下面的分步配置。`npm run demo:handover -- --help` 可查看总控参数和环境变量。

### 分步启动（GoLand 四个共享配置）

在 GoLand 右上角运行配置下拉框依次执行：

| 顺序 | 配置 | 实际入口 | 作用与判断方式 |
|---|---|---|---|
| 1 | **Handover 1 - Chain** | `npm run demo:handover:chain` | 启动 127.0.0.1:18545、链 ID 31337 的 Hardhat 本地节点。看到监听提示后保持运行。 |
| 2 | **Handover 2 - Prepare** | `npm run demo:handover:prepare` | 在这条链上部署或复用两套合约、重新构建前端、导出 ABI 与演示可信配置，并补齐 `backend/.env`。退出码为 0 后即可。 |
| 3 | **Handover 3 - Backend** | Go Package `chainproof/backend/cmd/server`，工作目录 `backend` | 编译并运行 Go 后端，同时托管统一前端。打开 `http://127.0.0.1:18080`（会读取 `backend/.env` 的 `HTTP_PORT`；若你显式设置过 `8080`，以该值为准）。 |
| 4 | **Handover 4 - Verifier**（可选） | `npm run dev:verifier` | 启动独立核验页 `http://127.0.0.1:5174`。演示“平台关站仍可核验”时只停止 Backend，保留 Chain。 |

说明：

- Prepare 是短任务，运行结束会自动停止；Chain 和 Backend 是常驻服务。每次新开一条新链都要运行一次 Prepare；同一条链重复运行时，会按创世哈希与合约代码复用已部署的两个登记合约，不会重复部署，也不会覆盖已有 JWT 密钥。
- Prepare 不写死私钥。部署账户来自 Hardhat 本地测试账户；脚本把默认交付方、接收方写入本地配置和演示可信文件，并把 Go 的旧成果留证模块指向同一 RPC 与另一合约。它不会打印秘密。
- 若 Backend 已经在运行，再执行 Prepare 后请重启 Backend，让它重新读取 `.env` 和最新的合约地址；静态前端刷新页面即可。
- `http://127.0.0.1:18080/health` 中 `chain: ok` 表示旧成果模块 RPC 与合约可读，`database: ok` 表示后端数据库正常。若旧地址返回的是 Steam 页面、业务接口报 404，先核对端口和进程，不要把端口冲突误判为数据库或代码故障。侧边栏底部的“成果留证”地址为单方 `SubmissionRegistry`；版本交接实际使用的 `PublicationRegistry` 地址以版本交接工作区顶栏显示及 `handover-deployments/handoverLocal.json` 为准。
- 首次在 GoLand 运行 Backend 若报 `模块在项目中不存在`，确认打开的是项目根并已等待 Go 模块索引完成；仓库内 `.run/Handover 3 - Backend.run.xml` 已显式绑定根模块。

### Remix 是什么角色？

**全部启动依赖都可以在 GoLand 中运行，Remix 不是启动前提。** Hardhat 节点、合约部署、前端构建、Go 后端与独立核验器由 GoLand 的一键或分步配置负责。Remix 只适合作为“查看已部署登记合约”的可选窗口：

1. 在 Remix 打开 Prepare 生成的 `handover-deployments/PublicationRegistry.abi` 对应源码，编译目标 Solidity 0.8.24、EVM berlin、优化 200、viaIR（仅在 Remix 自己重新编译时相关）。
2. 将 Remix 环境连到 External HTTP Provider `http://127.0.0.1:18545`，或使用已连接该 RPC 的浏览器钱包；不要选独立的 Remix VM。
3. 用 Prepare 输出或 `handover-deployments/handoverLocal.json` 中的地址加载已部署的 `PublicationRegistry`，即可调用 `getBatch(batchId)`、`verifyBatchProof(...)` 做只读核对。要在 Remix 里自己重新部署一份合约用于学习也可以，但那会得到另一套地址，不会自动接入主站和独立核验配置。

## 二、页面入口与证据流转

统一工作台是侧边栏切换的单页应用（无前端 URL 路由，直接访问根地址 `http://127.0.0.1:18080` 后通过左侧导航或总览入口卡切换页面）：

- **工作台（总览 / 个人资料）**：两条路径的入口卡、说明、单方留证统计与最近记录，侧边栏按“工作台 / 成果证据 / 项目与协作 / 档案与治理”分组。
- **成果证据**：成果提交、留证核验、版本交接。旧单方留证仍走原 `SubmissionRegistry`，原有 EIP-712 提交签名、成果任务、批次锚定与 Merkle Proof 均保留。
- **项目与协作**：研究项目、成果任务、批次锚定、内容比对。项目负责人可建项目、发布成果任务并授权研究者钱包；研究者按任务提交成果；管理者可按批次批量锚定。
- **档案与治理**：留证档案（支持每页 25/50 条分页）、文件归档、异议申诉、统计报表、审计日志。文本相似度仅提供人工复核线索。
- **版本交接（侧边栏【成果证据 → 版本交接】或总览入口卡）**：交付方上传 v1、v2 并签署交付声明；接收方本地复算并签收 v2；锚定员登记批次；双方下载各自凭证，外部验证器在不访问业务后端的条件下逐项复算。

两版同时登记时会共享同一个业务批次和区块时间，版本先后由“v2 引用 v1 的版本承诺”以及签名内容区分；平台显示的业务时间与链上确认时间分开记录。单方留证按自己的任务与批次独立运行，两者只在统一入口、共享网络和本地后端层集成，不互相把旧字段冒充成交接凭证。

## 三、技术实现

| 层 | 技术 | 在系统中的职责 |
|---|---|---|
| 前端 | React 18、Vite 5、ethers v6 | 统一工作台、13 页 `React.lazy` 懒加载与 `vendor-react`/`vendor-ethers` 分包、`stripDeploymentAbiPlugin`、钱包连接、401 合并重试、本地 SHA-256、签名与凭证下载 |
| 旧成果留证合约 | Solidity 0.8.24 `SubmissionRegistry`（Cancun） | 项目负责人/研究者权限、成果任务、EIP-712 提交、批次与 Merkle proof |
| 版本交接合约 | Solidity 0.8.24 `PublicationRegistry`（Berlin） | 管理员/锚定员分权、append-only 批次登记、按 Merkle 叶子验证批次包含性 |
| 后端 | Go 1.25、Gin、GORM、SQLite（WAL 读写分离 `OpenPair`）+ 可选 Redis 限流 | 用户与项目、流式文件上传与 Gzip/静态缓存、合并分片扫链与链读缓存、异步批量审计、交接草稿与长连接锚定确认、相似度与托管 `dist/` |
| 密码学 | SHA-256、EIP-712 typed data、Keccak-256 Merkle | PDF 原始字节摘要、绑定链 ID/合约域/版本/地址的签名、排序对叶子与批量根 |
| 独立核验 | 原生 ES 模块（`.mjs`）、静态浏览器页、Node CLI | 不访问 ChainProof API/数据库；仅凭留存的原件、JSON 凭证、公开 ABI 与 RPC 核对摘要、签名、父版、证明与区块登记（含 WebCrypto 硬件 SHA-256 与单次核验 RPC 去重） |
| 可选联盟链实验 | Besu 25.6.0 QBFT | 四进程四验证者演示进程故障与跨节点核对；不是本地单机演示前置依赖 |

## 四、源码结构

```text
ChainProof/
├─ .run/                         # GoLand 共享配置：Handover 0 All + 分步 1–4
├─ contracts/                    # SubmissionRegistry + PublicationRegistry
├─ scripts/                      # 部署、统一准备、独立验证、流程/故障/性能测试
├─ src/                          # React 统一工作台与兼容的旧留证功能实现
├─ verifier/                     # 独立浏览器核验页
├─ backend/                      # Go API、OpenAPI、读写分离 SQLite、索引器、交接协议与锚定确认
├─ test/                         # Hardhat 合约/协议/独立核验/恢复单元测试
└─ docs/                         # 00–13 规范/报告/验收、known-issues 台账、defense 答辩图表、evidence 证据与 reference 手册
```

## 五、验证、边界与排错

- **当前功能、需求与首次验收：** [12-需求与功能追溯矩阵](docs/12-需求与功能追溯矩阵.md)说明为什么需要单方留证与版本交接两条路径、R01–R22 对应的页面/边界及必须自洽的业务规则；[11-验收测试指南](docs/11-验收测试指南.md) v3.3 是代理隔离代测后的人工精简版：原 27 项中 P0-05/06/07 与 P2-02 已实际执行并整项移出，P2-01、P2-03 只留尚未覆盖的安装/后端恢复残留；保留的 23 项（含这 2 项残留）仍需真人交互或观察。实际完成内容、证据和边界见[代理代测记录](docs/evidence/2026-12-21-agent-acceptance/README.md)；现行未修复问题台账见 [已知问题清单](docs/known-issues.md)。
- **自动测试与基准覆盖（`master` 当前实测）：** `npm test` **41/41 通过**（合约、交接协议、独立核验、锚定恢复）；`npm run test:demo-stack` **8/8 通过**；`npm run test:prepare-demo` **7/7 通过**；`node --test scripts/frontend-perf.test.mjs` **6/6 通过**；`node --test scripts/test-handover-qbft-timeout.mjs` **2/2 通过**；Go 后端 `go vet ./...` 与 `go test -count=1 ./...`（9 个测试包，114 run / 113 pass / 1 skip）通过；`npm run build`（208 模块、无 500 kB 告警）与 `npm run build:verifier` 通过；另含 5 项 Go 性能基准。2026-12-21 隔离代测证据与 2026-12-24 性能优化全量回归结果详见 [测试计划与报告第 12–15 节](docs/05-测试计划与报告.md)。自动通过不替代真实 MetaMask 人工验收。
- 初始演示只涉及本地测试钱包与本地链。真实 MetaMask 弹窗、切号、切链属于人工手测范围；实际 Besu 多节点与单节点停机是独立测试路径，外部网络部署需各机构自己保管节点、密钥和副本。
- 原文、姓名、成员编号、邮箱等不上链；`backend/.env`、数据库、上传原件、测试快照与工具目录不提交。演示证书只用于本地测试，**不要把真实个人私钥、生产密钥或隐私材料导入、提交或上传公开仓库**。
- 页面若提示钱包链 ID 不符，请在 MetaMask 选择 RPC `http://127.0.0.1:18545`、链 ID `31337`；旧链重启后要重新部署并重签，旧凭证不应被新链接受。
- GoLand 配置可从顶部下拉框选，不需要先开 PowerShell 再切回 IDE；仅有首次安装 npm 依赖、某些证书/网络代理环境或 CLI 自动验收时，才需要在 IDE 终端或命令行执行一条命令。

更细的手测步骤、MetaMask 账户说明、独立核验命令见 [科研交接手测与答辩演示](docs/reference/科研交接手测与答辩演示.md)。[AI交接文档](docs/reference/AI交接文档.md)与[AI任务完成记录](docs/reference/AI任务完成记录.md)记录实现轮次与验收边界；[文档索引](docs/00-文档索引.md)汇总全仓库权威入口、双域规范文档与历史证据快照。
