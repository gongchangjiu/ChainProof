# ChainProof AI 交接文档

## 当前接手点

- **当前基线（2026-12-24）**：主仓库目录名 `ChainProof`，主分支 `master@fbd8222`（已合并 `feature/handover-protocol-v1` 与 `perf/plan-a-optimization`）。单方成果留证与科研版本交接统一在同一个 React 工作台呈现，用户可见文案为研究项目/成果任务/成果提交/研究者/项目负责人，内部 API、数据库与旧接口名保持兼容。
- **启动与端口**：根目录 `.run/` 共 **5** 个 GoLand 运行配置——一键总控 **Handover 0 - All**（`npm run demo:handover`）与分步 1–4（`Chain`、`Prepare`、`Backend`、`Verifier`）。默认 RPC `18545`、统一工作台 `18080`、独立核验页 `5174`（按需以 `--with-verifier` 或 `npm run demo:handover:all` 开启）。一键总控在启动本地链并执行 Prepare 的同时后台并行编译 Go 后端到临时目录，Prepare 在两套合约均落盘后再构建前端。注意 `.run/Handover 3 - Backend.run.xml` 绑定模块名为 `ChainProof-handover`（见 [KI-54](../known-issues.md)），一键 `Handover 0 - All` 不受目录名影响。
- **已知问题台账**：已建立并持续维护 [docs/known-issues.md](../known-issues.md)（合入性能分支后已核销多项，本次并随 `openapi.yaml` 补齐核销 `KI-53`）；新接手处理缺陷前先查看该台账的优先索引与阻塞分级。
- **文档入口**：
  - 当前操作与验收：[README](../../README.md)、[科研交接手测与答辩演示](科研交接手测与答辩演示.md)、[11-验收测试指南](../11-验收测试指南.md)、[12-需求与功能追溯矩阵](../12-需求与功能追溯矩阵.md)
  - 演进与测试证据：[AI任务完成记录](AI任务完成记录.md)、[05-测试计划与报告](../05-测试计划与报告.md)（最新自动回归见第 15 节）
  - 答辩口径：[答辩问答](../defense/答辩问答.md)、[系统介绍与答辩提纲](../defense/系统介绍与答辩提纲.md)
  - 历史归档（仅追溯，不再作为当前启动或进度依据）：[ChainProof-AI修正方案](ChainProof-AI修正方案.md)、[AI工作区交接](AI工作区交接.md)、[ChainProof-修订说明与答辩手册](ChainProof-修订说明与答辩手册.md)
- **维护约定**：每轮改动后在 [AI任务完成记录](AI任务完成记录.md) 追加真实命令、结果与边界；修复已知问题合入 `master` 后按规则核销 [docs/known-issues.md](../known-issues.md) 对应条目，不要回退编号。

## 复现与下一轮

检出 `master@fbd8222` 后，必要时在仓库根目录执行 `npm ci`。以下为 2026-12-24 实跑通过的自动回归基线：

- 根目录合约/协议/脚本/性能测试：
  - `npm test`（41/41）
  - `npm run test:demo-stack`（8/8）
  - `npm run test:prepare-demo`（7/7）
  - `node --test scripts/frontend-perf.test.mjs`（6/6）
  - `node --test scripts/test-handover-qbft-timeout.mjs`（2/2）
- 前端与独立核验页生产构建：
  - `npm run build`（208 模块、0 告警）
  - `npm run build:verifier`（153 模块）
- 后端静态检查、测试与性能基准（工作目录 `backend`）：
  - `go vet ./...`（通过）
  - `go test -count=1 ./...`（9 个测试包，114 run / 113 pass / 1 skip；5 项 Go 性能基准通过）
- 临时环境端到端流程：`node scripts/test-handover-flow.mjs`（自启临时 Hardhat/Go/SQLite，结束自行清理进程，含停主站后的真实 Hardhat 独立核验）。

在 GoLand 打开整个 `ChainProof` 根目录可直接运行 `.run/` 中的 **Handover 0 - All**（推荐）或分步配置 **Handover 1 - Chain** → **Handover 2 - Prepare** → **Handover 3 - Backend** → **Handover 4 - Verifier**。`demo:handover:prepare` 会幂等复用同一链上已部署的 `PublicationRegistry` 与 `SubmissionRegistry`，并在两套合约都落盘后再构建统一前端、写入本地 `backend/.env`（保留既有非空 `DATABASE_URL` 与 `JWT_SECRET`）。新链地址可用 `HANDOVER_RPC_URL` 指定；部署清单默认位于 `handover-deployments/handoverLocal.json`，可通过 `HANDOVER_DEPLOYMENT_FILE` 指定路径。管理员与锚定地址可显式配置，Hardhat 本地缺省使用前两个测试账户。

协议代码在 [JavaScript 模块](../../src/lib/handover.mjs) 和 [Go 协议包](../../backend/internal/handover/protocol.go)，两边共用 [测试向量](../../test/fixtures/handover-v1.json)。JSON 中 `chainId`、`versionNo` 使用无前导零的正十进制字符串，缺失签收使用 `null`。签名核验还需由调用层执行受信的机构角色匹配、父凭证关系、部署标识与链上登记检查。

`npm run dev:verifier` 单独启动独立核验页（默认 `http://127.0.0.1:5174`）。部署清单加预配置 `sender`、`receiver` 后作为可信输入（默认演示见 Prepare 生成的 `handover-deployments/trust-demo.json`），需独立于下载凭证取得。`node scripts/verify-handover.mjs 原件.pdf 凭证.json 可信配置.json RPC地址 [父版凭证.json]` 的退出码为 0（通过）、1（不匹配）、2（无法核验）。设置本机 Besu 25.6.0（`BESU_HOME`）与 Java 21（`JAVA_HOME`，若系统默认 `java` 已是 Java 21 可省略）路径后运行 `npm run test:handover:besu`，可重跑四节点共识、跨节点核验和单节点故障恢复验收；当前仓库不含 `.deps/handover-besu` 便携包。

团队手测从 [科研交接手测与答辩演示](科研交接手测与答辩演示.md) 和 [11-验收测试指南](../11-验收测试指南.md) 开始。优先核对浏览器 MetaMask 切链、切号、两个版本的签名、草稿替换、交易恢复与凭证下载。课程实现限定为每个部署和参与方配置一项成果、两版、一个业务批次。Besu 运行在同一台机器上的不同进程，真实跨机构部署需由各机构分别持有节点、密钥、可访问的 RPC 与留存副本。

启用交接的部署必须配置至少 32 字节的随机 `JWT_SECRET`，更新密钥后重新登录。v2 的合格父版须与它同批，并互相出现在彼此的 Merkle 证明中。原有同批凭证仍可核验。Besu 超时配置为 `HANDOVER_BESU_STARTUP_TIMEOUT_MS`（默认 90000）和 `HANDOVER_BESU_RECOVERY_TIMEOUT_MS`（默认 120000）。
