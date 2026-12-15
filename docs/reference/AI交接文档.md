# ChainProof AI 交接文档

## 当前接手点

- 第 1 轮已验收。工作树为 `ChainProof-handover`，分支为 `feature/handover-protocol-v1`。从 `chainproof-handover-r1` 接手，回退用 `chainproof-handover-r0`（`35e3e25cbae982021f5770f8b1a51dd9dd1c83d7`）。`ChainProof-handover-baseline` 是本轮用来复测旧基线的独立工作树。
- 主工作树原有 `src/deployment.json` 本地更改，保留该工作树与部署配置。
- 接手前先读 [AI 修正方案](ChainProof-AI修正方案.md)、[AI 任务完成记录](AI任务完成记录.md) 和 [原有工作区交接](AI工作区交接.md)。面向团队的口径见 [修订说明与答辩手册](ChainProof-修订说明与答辩手册.md)。
- 在每轮结束后记录检查点、运行命令、已知限制与下一轮入口。正式验收失败时，从最近已验收提交建立独立回退环境复测，保留失败差异后修正并重跑。
- GitHub 推送与 WorkBuddy 同提交快照将在整体验收通过后完成。

## 复现与下一轮

从本轮验收标签检出后，必要时先运行 `npm ci`。在项目根目录运行 `npm test`、`npm run build`。在 `backend` 目录运行 `go test -count=1 ./...`、`go test -count=1 -cover ./internal/handover` 和 `go vet ./...`。需要回退复测时，从回退标签新建独立工作树，运行同类回归；本轮新增协议包仅在第 1 轮验收版本中存在。

协议代码在 [JavaScript 模块](../../src/lib/handover.mjs) 和 [Go 协议包](../../backend/internal/handover/protocol.go)，两边共用 [测试向量](../../test/fixtures/handover-v1.json)。JSON 中 `chainId`、`versionNo` 使用无前导零的正十进制字符串，缺失签收使用 `null`。签名核验还需由调用层执行受信的机构角色匹配、父凭证关系、部署标识与链上登记检查。

第 2 轮从同一组向量新增 `PublicationRegistry`、独立部署配置和合约测试。验收排序对 Merkle 路径、登记权限、批次编号唯一、追加登记事件与旧合约回归。交付与签收的界面和数据库接入、完整凭证导出与 RPC 验证、Besu 四节点联调分别在后续轮次实施。
