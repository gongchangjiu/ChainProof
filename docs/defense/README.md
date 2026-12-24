# 答辩与系统介绍材料

> 同步基线：`master@fbd8222`（2026-12-24，已合并科研交接协议与全栈性能优化分支）  
> 当前定位：面向科研协作的**成果留证与版本交接平台**（单方留证 `SubmissionRegistry.sol` + 多方版本交接 `PublicationRegistry.sol` + 脱离业务后端的独立核验器 + 可选四进程 Besu 25.6.0 QBFT 实验）

本目录集中存放 ChainProof 的答辩提纲、常见问答、演示截图清单和 4 组双路径架构/协议示意图，用于课程答辩、项目汇报与报告插图同步。

## 一、目录文件与关联文档

| 文件 / 目录 | 用途与定位 |
|---|---|
| [系统介绍与答辩提纲](系统介绍与答辩提纲.md) | 10–15 分钟汇报的 14 页结构、双路径讲法、性能优化亮点、实跑测试数据与边界口径 |
| [演示截图清单](演示截图清单.md) | 报告图 1–图 5 与双路径演示截图步骤（`18545/18080/5174` 端口、账户分工、核验反例） |
| [答辩问答](答辩问答.md) | 高频追问与诚实回答模板（含双路径设计、独立核验、性能优化与已知问题边界） |
| [diagrams/](diagrams/) | 图 1–图 4 的最新 PNG/SVG 示意图及生成脚本 [make_diagrams.py](diagrams/make_diagrams.py) |
| [科研交接手测与答辩演示](../reference/科研交接手测与答辩演示.md) | 一键/分步启动、v1/v2 交接签收、停后端独立核验与可选 Besu QBFT 实操路线 |
| [10-部署使用与演示](../10-部署使用与演示.md) | 统一环境部署、端口说明与演示排错 |
| [11-验收测试指南](../11-验收测试指南.md) | 当前人工验收基线（v3.3，保留 23 项含真实 MetaMask 弹窗与恢复残留） |
| [12-需求与功能追溯矩阵](../12-需求与功能追溯矩阵.md) | R01–R22 需求追溯、角色/证据边界与页面反查 |
| [13-P0-06 独立验收实测记录](../13-P0-06独立验收实测记录.md) | 停业务后端后独立核验通过与原件篡改拒绝的隔离实测报告 |
| [P0-06 独立核验证据](../evidence/P0-06/) | 业务后端停止时的独立核验页截图（v1 通过 / 原件改写不匹配）与逐项 JSON 结果 |
| [2026-12-21 代理代测证据](../evidence/2026-12-21-agent-acceptance/) | 18 例 CLI 退出码矩阵、端口冲突保护、重复 Prepare 幂等与换链失效归档日志 |
| [已知问题清单](../known-issues.md) | 现行未修复问题活台账（答辩中用于诚实界定安全与工程边界） |

## 二、使用建议

1. 先读 [系统介绍与答辩提纲](系统介绍与答辩提纲.md) 确定汇报主线与时间分配；
2. 按 [演示截图清单](演示截图清单.md) 或 [科研交接手测与答辩演示](../reference/科研交接手测与答辩演示.md) 启动本地栈（`npm run demo:handover:all` 或 GoLand `Handover 0 - All` + `Handover 4 - Verifier`）并补齐界面截图；
3. 答辩前用 [答辩问答](答辩问答.md) 对照 [已知问题清单](../known-issues.md) 做一次口径自测，确保不把自动化测试说成人工已全部点按，也不夸大原创或司法效力。

## 三、课程报告与 Word 主本说明

仓库中的 Word 文档已完成去重，**旧路径 `docs/reference/区块链技术与应用实验：区块链创新创业2.doc` 及仓库根目录重复副本已清理**，目前仅在 `docs/` 下保留单一最新主本：

| 文件 | 当前状态与说明 |
|---|---|
| [商业计划书-链证ChainProof.docx](../商业计划书-链证ChainProof.docx) | `docs/` 下唯一保留的商业计划书 Word 主本 |
| [区块链技术与应用实验：区块链创新创业2.doc](../区块链技术与应用实验：区块链创新创业2.doc) | `docs/` 下唯一保留的课程实验报告 Word 主本（正文与图 1–图 5 为早期课程提交稿；提交前请用 `diagrams/` 最新图 1–图 4 替换旧图，并将图 5 替换为单方提交/核验或交接独立核验清晰截图） |

> 原始空白模板与预览 PDF 不随仓库保存；更新 Word 后按课程要求重新导出 PDF 即可。

## 四、示意图与本地截图存放建议

`diagrams/` 下 4 组示意图已按 `master@fbd8222` 重新生成（均含高分辨率 PNG 与可编辑 SVG），无需手绘：

- `diagrams/fig1-architecture.{png,svg}` — 双路径系统总体架构（含 `PublicationRegistry`、独立核验直连 RPC、3s 轮询合并扫链、SQLite WAL 读写分离与可选 Besu QBFT）
- `diagrams/fig2-contract-structure.{png,svg}` — `SubmissionRegistry` + `PublicationRegistry` 双合约结构体、映射与权限模型（严格对齐 Solidity 源码字段）
- `diagrams/fig3-submit-sequence.{png,svg}` — 双路径核心业务时序（单方留证主线 + 多方交接/同批锚定/停后端独立核验主线）
- `diagrams/fig4-merkle-batch.{png,svg}` — 双路径 Merkle 批次与排序对证明（OZ `MerkleProof` 兼容 + v1/v2 两叶同批互证）

现场演示截图建议保存在本地 `docs/defense/screenshots/`（**切勿提交含真实姓名、学号、邮箱或私钥的原图**，统一使用 Hardhat 本地测试账户 `#0`–`#3`）：

```text
docs/defense/screenshots/
├─ 01-dashboard.png               # 统一工作台总览（4 分组 14 页侧栏）
├─ 02-submit-success.png          # 单方成果提交回执
├─ 03-verify-pass.png             # 留证核验通过（原件）
├─ 04-verify-modified.png         # 留证核验失败（改 1 字节）
├─ 05-batch-anchor-proof.png      # 单方批次锚定与 N/N Merkle Proof 核验
├─ 06-handover-v1-v2.png          # 版本交接 v1 交付冻结 + v2 复算签收与同批锚定
├─ 07-verifier-backend-off.png    # 停止 Go 后端后，独立核验页（5174）核验通过与篡改拒绝
├─ 08-records-receipt.png         # 留证档案 JSON 收据 / 打印预览
├─ 09-stats-audit.png             # 统计报表 / 审计日志
└─ 10-appeals-similarity.png      # 异议申诉 / 内容比对
```

> 停业务后端独立核验的隔离实测截图已直接归档在 [docs/evidence/P0-06/](../evidence/P0-06/)，可直接作为答辩备选素材或现场演示参照。
