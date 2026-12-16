# ChainProof AI 交接文档

## 当前接手点

- **当前统一工作台修订**：工作区从 `chainproof-handover-r6` 继续，用户可见文案改为科研项目/成果任务/成果提交/研究者/项目负责人；单方留证与版本交接由同一 React 入口展示，内部 API、数据库与旧接口名保持兼容。启动以根目录 `.run/` 的四个 GoLand 配置为准，默认 18545 同时承载两个登记合约并由 Go 后端托管统一页面。以 [README](../../README.md) 和 [手测与答辩演示](科研交接手测与答辩演示.md) 为当前操作口径；下面保留 r6 协议验收边界。
- 第 1–5 轮和第 6 轮审查修复均已通过。工作树为 `ChainProof-handover`，分支为 `feature/handover-protocol-v1`。从 `chainproof-handover-r6` 接手，第 6 轮的基线为 `chainproof-handover-r5`。处理私有材料时应使用修复版。
- 主工作树原有 `src/deployment.json` 本地更改，保留该工作树与部署配置。
- 接手前先读 [AI 修正方案](ChainProof-AI修正方案.md)、[AI 任务完成记录](AI任务完成记录.md) 和 [原有工作区交接](AI工作区交接.md)。面向团队的口径见 [修订说明与答辩手册](ChainProof-修订说明与答辩手册.md)。
- 在每轮结束后记录检查点、运行命令、已知限制与下一轮入口。正式验收失败时，从最近已验收提交建立独立回退环境复测，保留失败差异后修正并重跑。
- 交付目标为 `gongchangjiu/ChainProof` 的独立功能分支和 `chainproof-handover-r6` 标签。WorkBuddy 导出同一提交。发布核对结果随快照内《归档说明》记录。

## 复现与下一轮

从本轮验收标签检出后，必要时先运行 `npm ci`。在项目根目录运行 `npm test`、`npm run build`、`npm run build:verifier` 和 `node --test scripts/test-handover-qbft-timeout.mjs`。在 `backend` 目录运行 `go test -count=1 ./...` 和 `go vet ./...`。需要回退复测时，从回退标签新建独立工作树，运行同类回归。在 GoLand 打开整个根目录可直接运行 `.run/` 中的 Chain、Prepare、Backend、Verifier 四个配置；Prepare 幂等部署两套本地演示合约并写本地 `.env`，不再要求用户先开外部终端。新增/修改依赖后仍需重新安装 npm 包。

协议代码在 [JavaScript 模块](../../src/lib/handover.mjs) 和 [Go 协议包](../../backend/internal/handover/protocol.go)，两边共用 [测试向量](../../test/fixtures/handover-v1.json)。JSON 中 `chainId`、`versionNo` 使用无前导零的正十进制字符串，缺失签收使用 `null`。签名核验还需由调用层执行受信的机构角色匹配、父凭证关系、部署标识与链上登记检查。

旧的手动启动等价于 `npm run chain -- --hostname 127.0.0.1 --port 18545` 后另开终端 `npm run deploy:handover`，但当前推荐直接使用 GoLand **Handover 1 - Chain** → **Handover 2 - Prepare** → **Handover 3 - Backend**。`demo:handover:prepare` 会复用同一链上已部署的两个合约并构建统一前端。新链地址可用 `HANDOVER_RPC_URL` 指定。部署清单默认位于 `handover-deployments/handoverLocal.json`，可以通过 `HANDOVER_DEPLOYMENT_FILE` 指定路径。管理员与锚定地址可显式配置，Hardhat 本地缺省使用前两个测试账户。合约已验收套用同一组 Merkle 向量、锚定权限、追加登记事件、重复编号以及角色轮换。

第 3 轮已完成科研交接页面、后端存储和登记确认。采用一项成果、两个版本、一个冻结批次的课程范围。`backend/.env.example` 列出新增登记网络和角色配置。运行 `node scripts/test-handover-flow.mjs` 可在临时环境复核，脚本会结束自身启动的节点和服务。

`npm run dev:verifier` 单独启动核验器。部署清单加预配置 `sender`、`receiver` 后作为可信输入，需独立于下载凭证取得。`node scripts/verify-handover.mjs 原件.pdf 凭证.json 可信配置.json RPC地址 [父版凭证.json]` 的退出码为 0（通过）、1（不匹配）、2（无法核验）。`node scripts/test-handover-flow.mjs` 含关闭主站后的真实 Hardhat 核验。设置 Java 21 与 Besu 25.6.0 路径后运行 `npm run test:handover:besu`，实际重跑四节点、跨节点核验和单节点故障验收。

团队手测从 [科研交接手测与答辩演示](科研交接手测与答辩演示.md) 开始。优先核对浏览器 MetaMask 切链、切号、两个版本的签名和凭证下载。课程实现限定为每个部署和参与方配置一项成果、两版、一个业务批次。Besu 运行在同一台机器上的不同进程，真实跨机构部署需由各机构分别持有节点、密钥、可访问的 RPC 与留存副本。

启用交接的部署必须配置至少 32 字节的随机 `JWT_SECRET`，更新密钥后重新登录。v2 的合格父版须与它同批，并互相出现在彼此的 Merkle 证明中。原有同批凭证仍可核验。草稿替换和交易恢复的页面操作见手测文档。Besu 超时配置为 `HANDOVER_BESU_STARTUP_TIMEOUT_MS`（默认 90000）和 `HANDOVER_BESU_RECOVERY_TIMEOUT_MS`（默认 120000）。
