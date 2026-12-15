# ChainProof AI 交接文档

## 当前接手点

- 第 1–4 轮已验收。工作树为 `ChainProof-handover`，分支为 `feature/handover-protocol-v1`。从 `chainproof-handover-r4` 接手，第 4 轮回退用 `chainproof-handover-r3`。
- 主工作树原有 `src/deployment.json` 本地更改，保留该工作树与部署配置。
- 接手前先读 [AI 修正方案](ChainProof-AI修正方案.md)、[AI 任务完成记录](AI任务完成记录.md) 和 [原有工作区交接](AI工作区交接.md)。面向团队的口径见 [修订说明与答辩手册](ChainProof-修订说明与答辩手册.md)。
- 在每轮结束后记录检查点、运行命令、已知限制与下一轮入口。正式验收失败时，从最近已验收提交建立独立回退环境复测，保留失败差异后修正并重跑。
- GitHub 推送与 WorkBuddy 同提交快照将在整体验收通过后完成。

## 复现与下一轮

从本轮验收标签检出后，必要时先运行 `npm ci`。在项目根目录运行 `npm test`、`npm run build`。在 `backend` 目录运行 `go test -count=1 ./...`、`go test -count=1 -cover ./internal/handover` 和 `go vet ./...`。需要回退复测时，从回退标签新建独立工作树，运行同类回归；本轮新增协议包仅在第 1 轮验收版本中存在。

协议代码在 [JavaScript 模块](../../src/lib/handover.mjs) 和 [Go 协议包](../../backend/internal/handover/protocol.go)，两边共用 [测试向量](../../test/fixtures/handover-v1.json)。JSON 中 `chainId`、`versionNo` 使用无前导零的正十进制字符串，缺失签收使用 `null`。签名核验还需由调用层执行受信的机构角色匹配、父凭证关系、部署标识与链上登记检查。

启动 `npm run chain -- --hostname 127.0.0.1 --port 18545`，另开终端运行 `npm run deploy:handover`。新链地址可用 `HANDOVER_RPC_URL` 指定。部署清单默认位于 `handover-deployments/handoverLocal.json`，可以通过 `HANDOVER_DEPLOYMENT_FILE` 指定路径。管理员与锚定地址可显式配置，Hardhat 本地缺省使用前两个测试账户。合约已验收套用同一组 Merkle 向量、锚定权限、追加登记事件、重复编号以及角色轮换。

第 3 轮已完成科研交接页面、后端存储和登记确认。采用一个作品、两个版本、一个冻结批次的课程范围。`backend/.env.example` 列出新增交付链和角色配置。运行 `node scripts/test-handover-flow.mjs` 可在临时环境复核，脚本会结束自身启动的节点和服务。

第 4 轮已通过独立核验与 Hardhat 整体验收。`npm run dev:verifier` 单独启动核验器。部署清单加预配置 `sender`、`receiver` 后作为可信输入，需独立于下载凭证取得。`node scripts/verify-handover.mjs 原件.pdf 凭证.json 可信配置.json RPC地址 [父版凭证.json]` 的退出码为 0（通过）、1（不匹配）、2（无法核验）。`node scripts/test-handover-flow.mjs` 含关闭主站后的真实链核验。第 5 轮做 Besu 四节点联调和整体验收后的交付。
