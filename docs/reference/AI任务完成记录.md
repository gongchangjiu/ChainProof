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

最终 GitHub 提交与 WorkBuddy 同版本存档待全部轮次验收通过后记录。每轮的接手信息见 [AI 交接文档](AI交接文档.md)。
