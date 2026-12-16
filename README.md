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

前提：用 GoLand 打开 **`ChainProof-handover` 根目录**，而不是只打开 `backend`。共享运行配置位于项目根的 `.run/`，需要本机已安装 Go 1.25、Node.js 与 npm。第一次取仓库若还没有 `node_modules`，在 GoLand 的终端或 npm 工具窗口对根目录执行一次 `npm ci`；依赖安装不属于每次启动步骤。

在 GoLand 右上角运行配置下拉框依次执行：

| 顺序 | 配置 | 实际入口 | 作用与判断方式 |
|---|---|---|---|
| 1 | **Handover 1 - Chain** | `npm run demo:handover:chain` | 启动 127.0.0.1:18545、链 ID 31337 的 Hardhat 本地节点。看到监听提示后保持运行。 |
| 2 | **Handover 2 - Prepare** | `npm run demo:handover:prepare` | 在这条链上部署或复用两套合约、重新构建前端、导出 ABI 与演示可信配置，并补齐 `backend/.env`。退出码为 0 后即可。 |
| 3 | **Handover 3 - Backend** | Go Package `chainproof/backend/cmd/server`，工作目录 `backend` | 编译并运行 Go 后端，同时托管统一前端。打开 `http://127.0.0.1:8080`。 |
| 4 | **Handover 4 - Verifier**（可选） | `npm run dev:verifier` | 启动独立核验页 `http://127.0.0.1:5174`。演示“平台关站仍可核验”时只停止 Backend，保留 Chain。 |

说明：

- Prepare 是短任务，运行结束会自动停止；Chain 和 Backend 是常驻服务。每次新开一条新链都要运行一次 Prepare；同一条链重复运行时，会按创世哈希与合约代码复用已部署的两个登记合约，不会重复部署，也不会覆盖已有 JWT 密钥。
- Prepare 不写死私钥。部署账户来自 Hardhat 本地测试账户；脚本把默认交付方、接收方写入本地配置和演示可信文件，并把 Go 的旧成果留证模块指向同一 RPC 与另一合约。它不会打印秘密。
- 若 Backend 已经在运行，再执行 Prepare 后请重启 Backend，让它重新读取 `.env` 和最前面的合约地址；静态前端刷新页面即可。
- `http://127.0.0.1:8080/health` 中 `chain: ok` 表示旧成果模块 RPC 与合约可读，`database: ok` 表示后端数据库正常。版本交接实际使用的合约以侧边栏/交接工作区显示地址及 `handover-deployments/handoverLocal.json` 为准。
- 首次在 GoLand 运行 Backend 若报 `模块在项目中不存在`，确认打开的是项目根并已等待 Go 模块索引完成；仓库内 `.run/Handover 3 - Backend.run.xml` 已显式绑定根模块。

### Remix 是什么角色？

**全部启动依赖都可以在 GoLand 中运行，Remix 不是启动前提。** Hardhat 节点、合约部署、前端构建、Go 后端与独立核验器由 GoLand 的四个配置负责。Remix 只适合作为“查看已部署登记合约”的可选窗口：

1. 在 Remix 打开 Prepare 生成的 `handover-deployments/PublicationRegistry.abi` 对应源码，编译目标 Solidity 0.8.24、EVM berlin、优化 200、viaIR（仅在 Remix 自己重新编译时相关）。
2. 将 Remix 环境连到 External HTTP Provider `http://127.0.0.1:18545`，或使用已连接该 RPC 的浏览器钱包；不要选独立的 Remix VM。
3. 用 Prepare 输出或 `handover-deployments/handoverLocal.json` 中的地址加载已部署的 `PublicationRegistry`，即可调用 `getBatch(batchId)`、`verifyBatchProof(...)` 做只读核对。要在 Remix 里自己重新部署一份合约用于学习也可以，但那会得到另一套地址，不会自动接入主站和独立核验配置。

## 二、页面入口与证据流转

- **统一工作台** `/`：两条路径的入口卡、说明、单方留证统计与最近记录，侧边栏按“工作台 / 成果证据 / 项目与协作 / 档案与治理”分组。
- **成果证据**：成果提交、留证核验、版本交接。旧单方留证仍走原 `SubmissionRegistry`，原有 EIP-712 提交签名、成果任务、批次锚定与 Merkle Proof 均保留。
- **项目与协作**：研究项目、成果任务、批次锚定、内容比对。项目负责人可建项目、发布成果任务并授权研究者钱包；研究者按任务提交成果；管理者可按批次批量锚定。
- **档案与治理**：留证档案、文件归档、异议申诉、统计报表、审计日志。文本相似度仅提供人工复核线索。
- **版本交接** `/handover`：交付方上传 v1、v2 并签署交付声明；接收方本地复算并签收 v2；锚定员登记批次；双方下载各自凭证，外部验证器在不访问业务后端的条件下逐项复算。

两版同时登记时会共享同一个业务批次和区块时间，版本先后由“v2 引用 v1 的版本承诺”以及签名内容区分；平台显示的业务时间与链上确认时间分开记录。单方留证按自己的任务与批次独立运行，两者只在统一入口、共享网络和本地后端层集成，不互相把旧字段冒充成交接凭证。

## 三、技术实现

| 层 | 技术 | 在系统中的职责 |
|---|---|---|
| 前端 | React 18、Vite 5、ethers v6 | 统一工作台、钱包连接、本地 SHA-256、签名、凭证下载、错误与重试提示 |
| 旧成果留证合约 | Solidity 0.8.24 `SubmissionRegistry` | 项目负责人/研究者权限、成果任务、EIP-712 提交、批次与 Merkle proof |
| 版本交接合约 | Solidity 0.8.24 `PublicationRegistry` | 管理员/锚定员分权、append-only 批次、撤回事件、按承诺验证包含性 |
| 后端 | Go 1.25、Gin、GORM、SQLite | 用户与项目、文件归档、事件索引、交接草稿与签名、批次准备/确认、审计与相似度、托管 `dist/` |
| 密码学 | SHA-256、EIP-712 typed data、Keccak-256 Merkle | PDF 原始字节摘要、绑定链 ID/合约域/版本/地址的签名、叶子与批量根 |
| 独立核验 | TypeScript/ES 模块、静态浏览器页、CLI | 不访问 ChainProof API/数据库；仅凭留存的原件、JSON 凭证、公开 ABI 与 RPC 核对摘要、签名、父版、证明与区块登记 |
| 可选联盟链实验 | Besu QBFT | 四进程四验证者演示进程故障与跨节点核对；不是本地单机演示前置依赖 |

## 四、源码结构

```text
ChainProof-handover/
├─ .run/                         # GoLand 四个共享运行配置
├─ contracts/                    # SubmissionRegistry + PublicationRegistry
├─ scripts/                      # 部署、统一准备、独立验证、流程/故障测试
├─ src/                          # React 统一工作台与兼容的旧留证功能实现
├─ verifier/                     # 独立浏览器核验页
├─ backend/                      # Go API、索引器、协议、存储、独立验证核心的 Go 侧
├─ test/                         # Hardhat 合约/协议/独立核验单元测试
└─ docs/reference/               # 当前操作手册、AI 计划/记录与历史课程材料
```

## 五、验证、边界与排错

- 自动测试覆盖：Hardhat 合约与协议/独立核验/恢复逻辑；Go 后端处理器、协议、配置、索引；独立核验页与生产构建；GoLand 准备脚本的幂等复用与本地数据库/JWT 保留。最近一次全量合约测试为 **41 项通过**，准备脚本回归为 **5 项通过**，Go 集成后的后续复测结果以任务完成记录为准。准备脚本回归可运行 `npm run test:prepare-demo`。
- 初始演示只涉及本地测试钱包与本地链。真实 MetaMask 弹窗、切号、切链属于人工手测范围；实际 Besu 多节点与单节点停机是独立测试路径，外部网络部署需各机构自己保管节点、密钥和副本。
- 原文、姓名、成员编号、邮箱等不上链；`backend/.env`、数据库、上传原件、测试快照与工具目录不提交。演示证书只用于本地测试，**不要把真实个人私钥、生产密钥或隐私材料导入、提交或上传公开仓库**。
- 页面若提示钱包链 ID 不符，请在 MetaMask 选择 RPC `http://127.0.0.1:18545`、链 ID `31337`；旧链重启后要重新部署并重签，旧凭证不应被新链接受。
- GoLand 配置可从顶部下拉框选，不需要先开 PowerShell 再切回 IDE；仅有首次安装 npm 依赖、某些证书/网络代理环境或 CLI 自动验收时，才需要在 IDE 终端或命令行执行一条命令。

更细的手测步骤、MetaMask 账户说明、独立核验命令见 [科研交接手测与答辩演示](docs/reference/科研交接手测与答辩演示.md)。[AI交接文档](docs/reference/AI交接文档.md)与[AI任务完成记录](docs/reference/AI任务完成记录.md)记录实现轮次与验收边界；`docs/00`–`docs/10` 等早期课程文档主要保留旧单方留证模块的设计背景，遇到术语或启动方式冲突时以本 README 和最新手测文档为准。
