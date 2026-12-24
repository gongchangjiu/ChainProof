# ChainProof AI 工作区交接

> **历史归档说明（2026-12-24 更新）**
> 本文记录的是最初 v1.19 单方作业存证仓库的历史接手点。此前在同级 `ChainProof-handover` 完成的统一科研工作台、版本交接协议与全栈性能优化均已合并回主仓库 `ChainProof` 的 `master` 分支（`master@fbd8222`）。最新启动、术语、验证与工程交接入口请以 [当前 README](../../README.md)、[AI交接文档](AI交接文档.md)、[科研交接手测与答辩演示](科研交接手测与答辩演示.md) 和 [AI任务完成记录](AI任务完成记录.md) 为准。本文以下内容仅保留作原始单方模块与旧存档追溯，不再作为当前启动说明。

> 更新时间：2026-12-07  
> 用途：切换到新 AI 工作区后，先读这份文件，避免重复排查和误改。

## 1. 目录与用途

| 目录 | 用途 |
|---|---|
| `D:\大学工作学习生活\课程学习\大三上\区块链技术\实验\创新创业实验\区块链创新作业\二\ChainProof` | **主工作区 / GitHub 仓库**，日常开发、启动演示、提交代码 |
| `D:\大学工作学习生活\课程学习\大三上\区块链技术\实验\创新创业实验\区块链创新作业\二\WorkBuddy\ChainProof-v1.18-20261206` | **本地存档**，包含 `.env`、`backend/data` 等不发布内容与个人备份 |
| `ChainProof\docs\reference` | 课程报告 .doc 与本交接文档；原始模板和预览 PDF 已不在仓库 |

GitHub：

- 远程：`https://github.com/gongchangjiu/ChainProof.git`
- 分支：`master`
- 当前提交：见 `git log -1`；2026-12-07 完成多轮演示可靠性修复

## 2. 当前状态

- 项目版本：v1.19
- 合约：`SubmissionRegistry.sol`，Hardhat 19 个测试全部通过
- Go 后端：`go test ./...`、`go vet ./...` 通过（新增收据回读、日期时区边界用例）
- 前端：`npm run build` 通过
- 文档：`docs/00`–`docs/10`，答辩材料在 `docs/defense`
- 演示可靠性：8545 占用 fail fast、配置路径兜底、Node 24 兼容、局域网访问提示
- 权限与状态：角色与钱包地址绑定，切号先降权；统计/审计/批次请求按角色收口
- 时间与数据：种子不再偏移链上时钟；导出与批次时间范围按 UTC 归一化
- 课程报告：已插入图 1–图 5；图 5 当前是工作台总览截图（含 MetaMask 报错），需替换；仓库内暂无 PDF
- `scripts/start-demo.js` 已修复 Node 24 下 `npm run demo` 的 libuv 断言，**不要回退这个修复**

## 3. 启动演示

依赖：Node.js（当前 v24 可用）、Go 1.25+、MetaMask。

```powershell
cd 'D:\大学工作学习生活\课程学习\大三上\区块链技术\实验\创新创业实验\区块链创新作业\二\ChainProof'

# 首次或 node_modules 缺失时
npm install

# 启动本地链、部署合约、写入演示数据、构建前端；终端保持运行
npm run demo
```

另开终端或 GoLand：

```powershell
cd backend
# 如果 backend\.env 不存在，从 WorkBuddy 存档复制
if (-not (Test-Path .env)) { Copy-Item 'D:\...\WorkBuddy\ChainProof-v1.18-20261206\backend\.env' .env }
go run ./cmd/server
```

浏览器访问 `http://127.0.0.1:18080`。

### GoLand 运行配置

已将旧 `.idea` 复制到 `ChainProof\backend\.idea`。在 GoLand 直接打开 **`ChainProof\backend`** 即可复用已有的 `backend` 和 `chain` 运行配置。

如果配置丢失，再按以下重建：

- 类型：Go Application
- Package：`chainproof/backend/cmd/server`
- Working directory：`ChainProof\backend`
- 不要直接点 `main.go` 左侧绿色三角，否则工作目录可能变成 `backend/cmd/server`，找不到 `.env` 和 `../dist`

## 4. 关键文件

| 文件 | 说明 |
|---|---|
| `scripts/start-demo.js` | 一键演示启动脚本，已修复 Node 24 兼容问题 |
| `backend/.env.example` | 后端配置模板；真实 `.env` 只在本地存档 |
| `src/deployment.json` | 部署脚本生成的合约地址与 ABI |
| `docs/defense/diagrams/` | 图 1–图 4 的 PNG/SVG 与生成脚本 |
| `docs/10-部署使用与演示.md` | 完整启动、演示与排错 |
| `docs/defense/答辩问答.md` | 答辩问题准备 |

## 5. 不要做

- 不要把 `backend/.env`、`backend/data/` 提交到 GitHub
- 不要把 WorkBuddy 存档当作开发目录；它只是本地快照，开发请使用 `ChainProof`
- 课程报告已随仓库发布；若仓库为公开仓库，请确认报告中的姓名、学号等个人信息是否适合公开，后续新增文档不要再写入新的个人信息
- 不要同时运行 GoLand 的 `chain` 配置和 `npm run demo`，8545 会冲突
- 不要在链重启后直接使用旧 MetaMask nonce；需要重置账户
- 不要删除 `scripts/start-demo.js` 中的 `runNpmScript` 修复

## 6. 剩余任务

1. 替换图 5：用 S-02 提交成功回执 + S-03 验证通过页面拼图，避免 MetaMask 报错画面；根目录与 `docs/reference` 两份 .doc 需保持一致。
2. 如课程要求提交 PDF，换图后重新导出；当前仓库内没有 PDF。
3. 如果继续修改代码或文档，完成后同步：
   - GitHub：`git add .; git commit; git push`
   - WorkBuddy：新建一个带日期的存档目录，保留旧存档
4. 可选后续：服务端正式 PDF、合约查询分页、批次 manifestHash 上链、Playwright/CI、真实 Redis 联调。

## 7. 给新 AI 的第一句话

```text
先读 ChainProof/docs/reference/AI工作区交接.md、README.md 和 docs/00-文档索引.md。
不要提交 backend/.env、backend/data。
启动方式：在 ChainProof 根目录 npm run demo，然后在 GoLand 用 backend 配置启动 Go 服务。
scripts/start-demo.js 的 Node 24 修复不要回退。
```
