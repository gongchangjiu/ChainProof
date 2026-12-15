# 链证 ChainProof

科研交接版新增两版交付、签收、批次登记和站外核验。使用「科研交接」入口，按[手测与答辩演示](docs/reference/科研交接手测与答辩演示.md)运行。各轮结果与回退点见 [AI 任务完成记录](docs/reference/AI任务完成记录.md) 和 [AI 交接文档](docs/reference/AI交接文档.md)。下文保留课程作业存证功能的使用说明。

**面向作业与科研成果的可信时间戳与学术优先权存证系统**

> 区块链技术与应用 / 区块链创新创业 2 课程项目  
> React 18 + Go 1.25 + Solidity 0.8.24 + Hardhat + MetaMask

## 项目简介

链证 ChainProof 不保存文件原文，也不自动判定抄袭。系统在浏览器本地计算文件 SHA-256，学生用钱包对 EIP-712 结构化数据签名，合约验签后把文件哈希、提交者、作业编号和区块时间写入链上。任何第三方都可以用原文件重新计算哈希并核对链上记录，不需要信任平台数据库。

它主要回答四个问题：

- 某份内容在某个时间点是否已经存在；
- 由哪个钱包地址提交；
- 平台是否可能事后修改提交时间或删除记录；
- 一批记录能否用 Merkle Proof 低成本锚定并独立验证。

需要明确边界：链证只证明“某内容在某时刻已存在、由某地址提交”，**不证明原创**，也不替代查重、学术委员会或司法鉴定。本地 Hardhat 链仅用于课程演示，不等同于生产级可信时间戳服务。

## 核心能力

| 角色 | 能力 |
|---|---|
| 学生 | 钱包签名登录、本地 SHA-256、EIP-712 提交存证、重复/逾期提示、原文归档、JSON 收据、打印 PDF、申诉 |
| 教师 | 创建作业、补充描述/课程/附件、批量授权学生、Merkle 批次锚定、proof 验证、统计报表、CSV 导出、申诉处理、审计日志 |
| 验证者 | 按原文件或哈希查询、查看链上时间线、验证批次 Merkle Proof |
| 运维（仅后端） | 手工在数据库中维护角色与绑定钱包，无前端界面；课程演示不涉及 |

## 技术架构

```text
学生 / 教师 / 第三方验证者
        │
        ├── MetaMask 签名 / 交易 ─────► SubmissionRegistry（Solidity）
        │                                作业、存证、批次、角色
        │
        └── REST API ─────────────────► Go 后端（Gin + GORM + SQLite）
                                         用户、文件、事件索引、Merkle 清单
                                         查重、统计、审计、申诉通知
                                               │
                                               └── 浏览器访问 http://127.0.0.1:8080
```

链上负责时间与顺序的最终事实，链下数据库负责查询、文件、报表与业务元数据；链下索引可以由链上事件重建。文件原文、姓名、学号、邮箱不上链。

## 技术栈

| 层 | 技术 |
|---|---|
| 智能合约 | Solidity 0.8.24、OpenZeppelin 5.x、EIP-712、Merkle Proof |
| 合约开发与测试 | Hardhat、Chai、Remix IDE（可选） |
| 前端 | React 18、Vite 5、ethers v6 |
| 钱包 | MetaMask（chainId 31337 本地链） |
| 后端 | Go 1.25、Gin、GORM、SQLite（WAL） |
| 可选组件 | Redis（多实例共享限流） |
| 文档 | Markdown、OpenAPI 3.0 |

## 目录结构

```text
.
├─ contracts/                  # SubmissionRegistry.sol
├─ scripts/                    # 部署、演示数据、一键启动
│  ├─ deploy.js                # 部署合约并生成 src/deployment.json
│  ├─ seed.js                  # 写入演示数据
│  └─ start-demo.js            # npm run demo 的入口
├─ test/                       # Hardhat 合约测试
├─ src/                        # React 前端
│  ├─ components/              # 布局、图标、Toast、通用 UI
│  ├─ lib/                     # API、链交互、哈希、Merkle、查重
│  ├─ pages/                   # 总览、提交、验证、作业、批次、记录等
│  └─ deployment.json          # 部署脚本生成的地址与 ABI
├─ backend/                    # Go 后端
│  ├─ cmd/server/              # 启动入口
│  ├─ internal/
│  │  ├─ auth/                 # JWT、钱包签名校验
│  │  ├─ chain/                # ABI 读取、事件解析、索引器
│  │  ├─ config/               # 环境变量与 .env 读取
│  │  ├─ database/             # SQLite 打开与自动迁移
│  │  ├─ handler/              # REST API、OpenAPI、限流
│  │  ├─ merkle/               # Merkle 树、Proof、清单
│  │  ├─ model/                # GORM 模型
│  │  └─ similarity/           # 文本相似度
│  ├─ .env.example             # 配置模板
│  ├─ go.mod
│  └─ data/                    # 运行时数据库与上传文件（不提交）
├─ docs/                       # 00–10 文档与 defense/ 答辩材料
├─ hardhat.config.js
├─ vite.config.js
├─ package.json
├─ package-lock.json
├─ .gitignore
└─ README.md
```

不会提交到 Git 的内容：`node_modules/`、`dist/`、`artifacts/`、`cache/`、`backend/.env`、`backend/data/`、`.idea/` 与工具缓存。课程报告与参考资料位于 `docs/reference/`，随仓库一并发布。详见 [.gitignore](.gitignore)。

## 快速开始

### 环境要求

| 项目 | 要求 |
|---|---|
| 操作系统 | Windows 10/11（PowerShell 5+），其他系统命令可自行替换 |
| Node.js | 18+，演示环境使用 Node 24（已验证） |
| Go | 1.25+ |
| 钱包 | MetaMask 浏览器扩展 |
| 端口 | 8545（本地链）、8080（后端与页面）、5173（仅前端开发模式） |

### 1. 安装依赖

```powershell
npm install
```

### 2. 启动本地链、部署合约、写入演示数据并构建前端

```powershell
npm run demo
```

该命令会启动 Hardhat 本地链并保持运行，随后依次执行合约部署、演示数据写入和前端构建。**此终端不要关闭**。

脚本启动前会检查 8545：如果已有旧的 Hardhat 节点在运行，会立即报错退出，避免连到旧链并重复部署。先结束旧节点再重试。

### 3. 启动后端

另开一个 PowerShell 窗口：

```powershell
cd backend
if (-not (Test-Path .env)) { Copy-Item .env.example .env }
go run ./cmd/server
```

> 推荐在 `backend/` 目录下启动。相对路径会以 `backend/` 为基准解析，启动日志会打印 `.env`、数据库、`dist` 与 `deployment.json` 实际使用的路径，可据此确认是否找对文件。

### 4. 打开系统

浏览器访问：

```text
http://127.0.0.1:8080
```

本机演示只支持 `127.0.0.1` 或 `localhost`。用局域网 IP（如 `http://192.168.x.x:8080`）打开时属于非安全上下文，浏览器不提供 `crypto.subtle`，无法计算文件哈希，页面顶部会显示红色提示。

### 5. 配置 MetaMask

| 配置项 | 值 |
|---|---|
| 网络名称 | Hardhat Local |
| RPC URL | `http://127.0.0.1:8545` |
| Chain ID | `31337` |
| 货币符号 | ETH |

`npx hardhat node` 启动时会打印 20 个测试账户及其私钥。导入第 1 个账户作为教师，第 2–4 个账户作为学生即可。本地链重启后如遇 nonce 异常，在 MetaMask 的“设置 → 高级 → 清除活动标签数据/重置账户”中重置。

更完整的部署、使用与演示步骤见 [部署使用与演示指南](docs/10-部署使用与演示.md)。

## 常用命令

| 命令 | 说明 |
|---|---|
| `npm run demo` | 启动本地链、部署合约、写入演示数据、构建前端 |
| `npm run chain` | 仅启动 Hardhat 本地链 |
| `npm run compile` | 编译合约 |
| `npm run deploy:local` | 部署合约到本地链并生成 `src/deployment.json` |
| `npm run seed:local` | 写入演示作业与提交 |
| `npm run build` | 构建前端到 `dist/` |
| `npm run dev` | 前端开发模式（5173，`/api` 代理到 8080） |
| `npm test` / `npx hardhat test` | 运行合约测试 |
| `cd backend; go run ./cmd/server` | 启动后端 |
| `cd backend; go test ./...` | 运行后端测试 |
| `cd backend; go vet ./...` | 后端静态检查 |

## 后端配置

复制 `backend/.env.example` 为 `backend/.env` 后按需修改。常用变量：

| 变量 | 默认值 | 说明 |
|---|---|---|
| `HTTP_PORT` | `8080` | 后端与页面端口 |
| `DATABASE_URL` | `./data/chainproof.db` | SQLite 文件路径 |
| `CHAIN_RPC_URL` | `http://127.0.0.1:8545` | 链 RPC |
| `CHAIN_ID` | `31337` | 链 ID |
| `CONTRACT_ADDRESS` | 空 | 为空时读取 `src/deployment.json` |
| `CONTRACT_ABI_PATH` | `../src/deployment.json` | 合约地址与 ABI |
| `JWT_SECRET` | 开发默认值 | 部署前必须改成随机长字符串 |
| `JWT_EXPIRY` | `2h` | JWT 有效期 |
| `UPLOAD_DIR` | `./data/uploads` | 文件归档目录 |
| `MAX_UPLOAD_MB` | `50` | 单文件大小上限 |
| `CORS_ORIGINS` | `http://127.0.0.1:5173` | 前端开发模式跨域来源 |
| `INDEXER_ENABLED` | `true` | 是否启动链上事件索引器 |
| `INDEXER_INTERVAL` | `3s` | 轮询间隔 |
| `WEB_ENABLED` | `true` | 是否由 Go 托管 `dist/` |
| `WEB_DIR` | `../dist` | 前端构建产物目录 |
| `REDIS_ADDR` | 空 | 配置后启用 Redis 共享限流 |
| `BOOTSTRAP_TEACHER_ADDRESS` | Hardhat #0 | 启动时写入教师账户 |
| `BOOTSTRAP_STUDENT_ADDRESSES` | Hardhat #1–#3 | 启动时写入学生账户 |

`backend/.env` 已被 `.gitignore` 忽略，**不要提交真实密钥或运行数据**。

## 测试与验收

```powershell
# 合约测试
npx hardhat test

# 后端测试与静态检查
cd backend
go test ./...
go vet ./...

# 前端生产构建
cd ..
npm run build
```

当前结果：合约 19 个测试全部通过，Go 后端测试全部通过，前端生产构建通过。链上集成测试仅在设置 `CHAIN_RPC_URL` 时运行，未设置时自动跳过。

## OpenAPI

后端启动后可直接导入以下地址到 Postman/Insomnia：

```text
http://127.0.0.1:8080/api/v1/openapi.yaml
```

规范源文件位于 [backend/internal/handler/openapi.yaml](backend/internal/handler/openapi.yaml)，覆盖 45 个路径、48 个 Schema。

## 项目文档

| 编号 | 文档 | 内容 |
|---|---|---|
| 00 | [文档索引](docs/00-文档索引.md) | 项目定位、术语、阅读顺序 |
| 01 | [需求规格说明书](docs/01-需求规格说明书.md) | 背景、角色、用例、验收标准 |
| 02 | [系统设计说明书](docs/02-系统设计说明书.md) | 架构、模块、链上/链下边界 |
| 03 | [智能合约设计说明](docs/03-智能合约设计说明.md) | 数据结构、EIP-712、Merkle、安全分析 |
| 04 | [接口与数据库文档](docs/04-接口与数据库文档.md) | REST API、错误码、数据表、索引器 |
| 05 | [测试计划与报告](docs/05-测试计划与报告.md) | 合约/后端/E2E/安全测试结果 |
| 06 | [开发与部署手册](docs/06-开发与部署手册.md) | 环境、Remix、Hardhat、Go、排错 |
| 07 | [用户手册](docs/07-用户手册.md) | 学生、教师、验证者操作步骤 |
| 08 | [AI 开发记录](docs/08-AI开发记录.md) | 工具、提示词、人工修改、验证结果 |
| 09 | [课程实验报告草稿](docs/09-课程实验报告草稿.md) | 实验报告正文草稿 |
| 10 | [部署使用与演示指南](docs/10-部署使用与演示.md) | 从零部署、使用、演示脚本与验收 |
| 答辩 | [答辩材料](docs/defense/README.md) | 系统介绍提纲、演示截图清单、答辩问答 |

## 安全与边界

- 钱包私钥只保存在用户本地，后端不持有私钥，也不代发交易；
- `backend/.env`、`backend/data/`、数据库与上传文件不进入版本库；
- 生产部署必须更换 `JWT_SECRET`，使用 HTTPS 反向代理，并限制 RPC 与数据库端口的访问；
- 本地 Hardhat 链数据在内存中，重启即清空；后端索引器会自动重建链下索引；
- 链上时间不是绝对物理时间，正式场景应使用联盟链、多节点或对接 TSA/司法存证链；
- 文本相似度只作为人工核查线索，不自动认定抄袭；
- 当前仓库的数据库层使用 SQLite，适合课程演示与单实例部署；多实例生产部署需要先补充 PostgreSQL 驱动与迁移方案。

## 课程信息

- 课程：区块链技术与应用 / 区块链创新创业 2
- 项目类型：综合型实验
- 用途：课程学习、实验演示与答辩，不构成法律意义上的存证服务
