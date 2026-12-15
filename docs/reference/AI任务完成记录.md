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

最终 GitHub 提交与 WorkBuddy 同版本存档待全部轮次验收通过后记录。每轮的接手信息见 [AI 交接文档](AI交接文档.md)。
