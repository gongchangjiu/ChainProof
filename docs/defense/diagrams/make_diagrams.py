"""生成 ChainProof 答辩与课程报告所需的 4 组双路径示意图。

运行方式：
    python -X utf8 docs/defense/diagrams/make_diagrams.py

输出：
    docs/defense/diagrams/fig1-architecture.png / .svg
    docs/defense/diagrams/fig2-contract-structure.png / .svg
    docs/defense/diagrams/fig3-submit-sequence.png / .svg
    docs/defense/diagrams/fig4-merkle-batch.png / .svg
"""

import os

import matplotlib

matplotlib.use("Agg")
import matplotlib.pyplot as plt
from matplotlib.font_manager import FontProperties
from matplotlib.patches import FancyArrowPatch, FancyBboxPatch

BASE = os.path.dirname(os.path.abspath(__file__))
FONT_CN = FontProperties(fname=r"C:\Windows\Fonts\msyh.ttc")
FONT_CN_B = FontProperties(fname=r"C:\Windows\Fonts\msyhbd.ttc")

TEXT = "#111827"
MUTED = "#374151"
LIGHT = "#6B7280"
DARK = "#1E3A5F"

BLUE = "#2563EB"
BLUE_FILL = "#EFF6FF"
TEAL = "#0F766E"
TEAL_FILL = "#F0FDFA"
GREEN = "#15803D"
GREEN_FILL = "#F0FDF4"
ORANGE = "#D97706"
ORANGE_FILL = "#FFFBEB"
PURPLE = "#6D28D9"
PURPLE_FILL = "#F5F3FF"
RED = "#B91C1C"
RED_FILL = "#FEF2F2"
GRAY_FILL = "#F8FAFC"
GRAY_EDGE = "#94A3B8"
BORDER_SUBTLE = "#CBD5E1"


def canvas(title, subtitle=None, figsize=(12.2, 7.6)):
    fig, ax = plt.subplots(figsize=figsize, dpi=220)
    fig.patch.set_facecolor("white")
    ax.set_xlim(0, 100)
    ax.set_ylim(0, 100)
    ax.axis("off")
    if subtitle:
        ax.text(50, 97.6, title, ha="center", va="center",
                fontproperties=FONT_CN_B, fontsize=15, color=DARK)
        ax.text(50, 94.3, subtitle, ha="center", va="center",
                fontproperties=FONT_CN, fontsize=8.8, color=LIGHT)
        ax.plot([30, 70], [92.1, 92.1], color=BLUE, lw=1.8, solid_capstyle="round")
    else:
        ax.text(50, 97.2, title, ha="center", va="center",
                fontproperties=FONT_CN_B, fontsize=15, color=DARK)
        ax.plot([32, 68], [94.0, 94.0], color=BLUE, lw=1.8, solid_capstyle="round")
    return fig, ax


def box(ax, x, y, w, h, title, lines=None, fc=BLUE_FILL, ec=BLUE, lw=1.2,
        title_size=10.2, body_size=8.2, align="center", pad_top=2.2,
        body_gap=3.6, line_gap=1.42, title_color=TEXT, body_color=MUTED,
        zorder=2, radius=0.9, dashed=False):
    ls = (0, (4, 3)) if dashed else "-"
    patch = FancyBboxPatch(
        (x, y), w, h,
        boxstyle=f"round,pad=0.22,rounding_size={radius}",
        linewidth=lw, edgecolor=ec, facecolor=fc, linestyle=ls, zorder=zorder,
    )
    ax.add_patch(patch)
    if lines:
        ax.text(x + w / 2, y + h - pad_top, title, ha="center", va="top",
                fontproperties=FONT_CN_B, fontsize=title_size, color=title_color,
                zorder=zorder + 1)
        body = "\n".join(lines)
        if align == "left":
            ax.text(x + 1.3, y + h - pad_top - body_gap, body, ha="left", va="top",
                    fontproperties=FONT_CN, fontsize=body_size, color=body_color,
                    linespacing=line_gap, zorder=zorder + 1)
        else:
            ax.text(x + w / 2, y + h - pad_top - body_gap, body, ha="center", va="top",
                    fontproperties=FONT_CN, fontsize=body_size, color=body_color,
                    linespacing=line_gap, zorder=zorder + 1)
    elif title:
        ax.text(x + w / 2, y + h / 2, title, ha="center", va="center",
                fontproperties=FONT_CN_B, fontsize=title_size, color=title_color,
                zorder=zorder + 1)


def panel(ax, x, y, w, h, header, fc="#FAFCFF", ec=BORDER_SUBTLE, header_color=DARK,
          lw=1.1, dashed=False):
    ls = (0, (5, 3)) if dashed else "-"
    patch = FancyBboxPatch(
        (x, y), w, h,
        boxstyle="round,pad=0.2,rounding_size=1.2",
        linewidth=lw, edgecolor=ec, facecolor=fc, linestyle=ls, zorder=0.5,
    )
    ax.add_patch(patch)
    if header:
        ax.text(x + 1.4, y + h - 1.4, header, ha="left", va="top",
                fontproperties=FONT_CN_B, fontsize=9.6, color=header_color, zorder=1.5)


def arrow(ax, p1, p2, label=None, color=MUTED, lw=1.4, style="-|>",
          rad=0.0, dashed=False, label_offset=(0, 1.4), fontsize=7.9,
          label_ha="center", label_pos=0.5, zorder=4):
    linestyle = (0, (4, 3)) if dashed else "-"
    patch = FancyArrowPatch(
        p1, p2, arrowstyle=style, mutation_scale=11, linewidth=lw,
        color=color, linestyle=linestyle,
        connectionstyle=f"arc3,rad={rad}", shrinkA=1.5, shrinkB=1.5, zorder=zorder,
    )
    ax.add_patch(patch)
    if label:
        mx = p1[0] + (p2[0] - p1[0]) * label_pos + label_offset[0]
        my = p1[1] + (p2[1] - p1[1]) * label_pos + label_offset[1]
        ax.text(mx, my, label, ha=label_ha, va="center",
                fontproperties=FONT_CN, fontsize=fontsize, color=color, zorder=zorder + 1,
                bbox=dict(boxstyle="round,pad=0.2", fc="white", ec="none", alpha=0.92))


def layer_tag(ax, x, y, h, text, color):
    patch = FancyBboxPatch(
        (x, y), 4.8, h,
        boxstyle="round,pad=0.18,rounding_size=0.7",
        linewidth=0, facecolor=color, alpha=0.13, zorder=1,
    )
    ax.add_patch(patch)
    ax.text(x + 2.4, y + h / 2, text, ha="center", va="center", rotation=90,
            fontproperties=FONT_CN_B, fontsize=9.2, color=color, zorder=2)


def save(fig, stem):
    fig.savefig(os.path.join(BASE, f"{stem}.png"), dpi=220,
                bbox_inches="tight", facecolor="white")
    fig.savefig(os.path.join(BASE, f"{stem}.svg"), bbox_inches="tight",
                facecolor="white")
    plt.close(fig)


# ---------------------------------------------------------------------------
# 图 1：系统总体架构图（双路径 + 独立核验器 + SQLite WAL 读写分离 + 定时轮询扫链）
# ---------------------------------------------------------------------------
def fig1_architecture():
    fig, ax = canvas(
        "ChainProof 系统总体架构（双路径留证与版本交接）",
        "统一科研工作台（18080） · 本地链/可选 Besu QBFT（18545） · 脱离后端独立核验（5174 / CLI）",
        figsize=(12.6, 8.2),
    )

    # 1. 用户层
    layer_tag(ax, 1.5, 80.5, 9.6, "角色层", BLUE)
    roles = [
        (8.0, 19.5, "研究者", ["成果提交 / 留证核验 / 异议申诉"]),
        (29.0, 20.5, "项目负责人", ["建项目与任务 / 授权 / 单方批次"]),
        (51.0, 23.5, "交付方 · 接收方 · 锚定员", ["v1/v2 交付 / 复算签收 / 同批锚定"]),
        (76.0, 22.0, "独立核验者（第三方）", ["原件 + JSON 凭证 + 可信配置核验"]),
    ]
    for x, w, title, lines in roles:
        ec = TEAL if "独立" in title else (PURPLE if "交付" in title else BLUE)
        fc = TEAL_FILL if "独立" in title else (PURPLE_FILL if "交付" in title else BLUE_FILL)
        box(ax, x, 80.5, w, 9.6, title, lines, fc=fc, ec=ec,
            title_size=9.5, body_size=7.6, pad_top=1.6, body_gap=3.5)

    # 2. 接入与核验层
    layer_tag(ax, 1.5, 63.0, 13.4, "接入层", GREEN)
    box(ax, 8.0, 63.0, 42.5, 13.4, "统一科研工作台（React 18 + Vite 5 + ethers v6）", [
        "侧栏 4 分组 14 页；13 页 React.lazy 懒加载 + vendor-react/ethers 分包",
        "stripDeploymentAbiPlugin 剔除前端 ABI；浏览器本地 SHA-256 摘要",
        "由 Go 后端静态托管（默认 http://127.0.0.1:18080）",
    ], fc=GREEN_FILL, ec=GREEN, title_size=9.4, body_size=7.4, pad_top=1.5, body_gap=3.2, line_gap=1.35)

    box(ax, 52.5, 63.0, 20.5, 13.4, "MetaMask 钱包", [
        "EIP-712 结构化签名",
        "单方提交 / 交付 / 签收",
        "交易广播与切链拦截",
        "（后端永不持有私钥）",
    ], fc=GREEN_FILL, ec=GREEN, title_size=9.4, body_size=7.4, pad_top=1.5, body_gap=3.1, line_gap=1.28)

    box(ax, 76.0, 63.0, 22.0, 13.4, "独立核验器（原生 .mjs）", [
        "静态核验页（5174）+ Node CLI",
        "退出码 0 通过 / 1 不匹配 / 2 不可用",
        "WebCrypto 硬件 SHA-256 + RPC 去重",
        "零依赖 Go 后端与业务数据库",
    ], fc=TEAL_FILL, ec=TEAL, lw=1.6, title_size=9.4, body_size=7.4, pad_top=1.5, body_gap=3.1, line_gap=1.28)

    # 角色 -> 接入连线
    arrow(ax, (17.8, 80.5), (17.8, 76.4), "工作台交互", color=BLUE, fontsize=7.3, label_offset=(0, 0.0))
    arrow(ax, (39.2, 80.5), (39.2, 76.4), "管理与批次", color=BLUE, fontsize=7.3, label_offset=(0, 0.0))
    arrow(ax, (62.8, 80.5), (62.8, 76.4), "钱包签名", color=PURPLE, fontsize=7.3, label_offset=(0, 0.0))
    arrow(ax, (87.0, 80.5), (87.0, 76.4), "脱离平台复核", color=TEAL, fontsize=7.3, label_offset=(0, 0.0))
    arrow(ax, (50.5, 69.7), (52.5, 69.7), None, style="<|-|>", color=GREEN, lw=1.4)

    # 3. 链上层
    layer_tag(ax, 1.5, 38.2, 17.6, "链上层", ORANGE)
    panel(ax, 8.0, 38.2, 90.0, 17.6,
          "EVM 区块链网络：本地 Hardhat 节点（18545 / ChainID 31337） · 可选 Besu 25.6.0 QBFT 四进程联盟链实验（13371）",
          fc="#FFFDF7", ec=ORANGE, header_color="#92400E", lw=1.3)

    box(ax, 9.8, 39.8, 41.5, 11.8, "SubmissionRegistry（Solidity 0.8.24 · Cancun）", [
        "单方成果留证：Assignment / Submission / Batch",
        "AccessControl（管理员/项目负责人/研究者）· EIP-712 验签防重放",
        "hashRecorded / firstSubmissionIdByHash 首次哈希优先权登记",
    ], fc=ORANGE_FILL, ec=ORANGE, title_size=9.1, body_size=7.3, pad_top=1.3, body_gap=3.1, line_gap=1.30)

    box(ax, 53.5, 39.8, 42.7, 11.8, "PublicationRegistry（Solidity 0.8.24 · Berlin）", [
        "多方版本交接：append-only Batch{root, count, anchor}",
        "DEFAULT_ADMIN_ROLE 与 ANCHOR_ROLE 强制分权",
        "anchorBatch / getBatch / verifyBatchProof + BatchAnchored 事件",
    ], fc=PURPLE_FILL, ec=PURPLE, title_size=9.1, body_size=7.3, pad_top=1.3, body_gap=3.1, line_gap=1.30)

    # 接入 -> 链上连线
    arrow(ax, (62.8, 63.0), (62.8, 55.8), "签名交易 / 批次锚定", color=ORANGE, lw=1.6,
          fontsize=7.4, label_offset=(-4.0, 0.0))
    arrow(ax, (33.0, 63.0), (33.0, 55.8), "只读查询", color=GREEN, lw=1.2, dashed=True,
          fontsize=7.4, label_offset=(0, 0.0))
    # 独立核验器直连只读 RPC
    arrow(ax, (87.0, 63.0), (87.0, 55.8), "只读 RPC 直连\n（不经业务后端）", color=TEAL, lw=2.0,
          fontsize=7.4, label_offset=(0, 0.0))

    # 4. 链下业务与存储层
    layer_tag(ax, 1.5, 7.6, 24.4, "链下层", DARK)

    box(ax, 8.0, 7.6, 54.0, 24.4, "Go 1.25 业务后端（Gin + GORM，默认 :18080，可选 Redis 限流）", [
        "• 单方留证 API（45 路径）+ 版本交接 API（/api/v1/handover/* 9 路径，共 54 路径 OpenAPI）",
        "• 链上同步：定时轮询合并扫链（3s 轮询 FilterLogs，按块分片 + 重置重建）+ 链读缓存",
        "• 交接服务：草稿 PDF/版本承诺管理、AnchorConfirmer 长连接确认、JSON 凭证导出",
        "• 性能与治理：流式文件上传、Gzip 与静态 ETag 缓存、异步批量审计、角色对账、5-gram 查重",
        "• 定位边界：便利索引与治理层，非链上事实源；停服不影响独立核验器复核已锚定凭证",
    ], fc=BLUE_FILL, ec=DARK, align="left", title_size=9.3, body_size=7.4,
        pad_top=1.6, body_gap=3.5, line_gap=1.46)

    box(ax, 66.5, 7.6, 31.5, 24.4, "SQLite（WAL 读写分离 OpenPair）", [
        "写连接 1 + 只读连接池 4 + 复合索引",
        "──────────────────────────",
        "单方域：users / courses / assignments",
        "  submissions / files / batches",
        "  batch_manifests / batch_manifest_entries",
        "交接域：handover_versions / handover_batches",
        "治理与同步：appeals / notifications",
        "  audit_logs / similarity_reports / sync_states",
    ], fc=GRAY_FILL, ec=GRAY_EDGE, align="left", title_size=9.2, body_size=7.3,
        pad_top=1.6, body_gap=3.4, line_gap=1.28)

    # 链上 <-> 链下连线（定时轮询合并扫链 3s）
    arrow(ax, (31.0, 32.0), (31.0, 38.2), "定时轮询合并扫链（3s FilterLogs）",
          style="<|-|>", color=ORANGE, lw=1.6, fontsize=7.5, label_offset=(0, 0.0))
    arrow(ax, (56.0, 32.0), (56.0, 38.2), "AnchorConfirmer 回执核验",
          style="<|-|>", color=PURPLE, lw=1.4, dashed=True, fontsize=7.4, label_offset=(4.0, 0.0))
    arrow(ax, (62.0, 19.8), (66.5, 19.8), "1 写\n4 读", style="<|-|>",
          color=DARK, lw=1.5, fontsize=7.4, label_offset=(0, 0.0))

    # 前端 -> Go 后端 REST API 绕行左侧通道
    ax.plot([8.0, 6.8], [67.5, 67.5], color=GREEN, lw=1.7, zorder=4)
    ax.plot([6.8, 6.8], [67.5, 21.5], color=GREEN, lw=1.7, zorder=4)
    arrow(ax, (6.8, 21.5), (8.0, 21.5), None, color=GREEN, lw=1.7)
    ax.text(6.8, 47.0, "REST API / JWT / 文件流", rotation=90, ha="center", va="center",
            fontproperties=FONT_CN, fontsize=7.4, color=GREEN, zorder=5,
            bbox=dict(boxstyle="round,pad=0.18", fc="white", ec="none", alpha=0.95))

    ax.text(50, 3.2,
            "隐私与信任边界：文件原文与链下个人资料不上链；链上仅记录摘要、地址、版本承诺、Merkle 根与区块时间；独立核验不依赖业务后端。",
            ha="center", va="center", fontproperties=FONT_CN, fontsize=8.3, color=LIGHT)

    save(fig, "fig1-architecture")


# ---------------------------------------------------------------------------
# 图 2：双合约数据结构与权限索引关系（严格对齐 Solidity 源码字段名）
# ---------------------------------------------------------------------------
def fig2_contract_structure():
    fig, ax = canvas(
        "双合约数据结构、映射索引与权限模型",
        "严格对齐 contracts/SubmissionRegistry.sol（Cancun）与 contracts/PublicationRegistry.sol（Berlin）源码字段",
        figsize=(12.6, 8.2),
    )

    # 上半大框：SubmissionRegistry
    panel(ax, 2.0, 39.0, 96.0, 51.5,
          "合约 1：SubmissionRegistry（单方成果留证 · Solidity 0.8.24 / Cancun · AccessControl + EIP712(\"ChainProof\",\"1\")）",
          fc="#F8FBFF", ec=BLUE, header_color=DARK, lw=1.4)

    # 3 个结构体
    box(ax, 4.0, 61.5, 27.5, 23.8, "struct Assignment", [
        "uint256 id",
        "string  title",
        "string  course",
        "uint64  deadline",
        "uint64  createdAt",
        "address creator",
        "bool    active",
    ], fc=BLUE_FILL, ec=BLUE, align="left", title_size=9.8, body_size=8.0,
        pad_top=1.5, body_gap=3.4, line_gap=1.34)

    box(ax, 36.0, 61.5, 31.0, 23.8, "struct Submission", [
        "uint256 id             uint256 assignmentId",
        "address submitter      bytes32 fileHash",
        "string  fileName       string  uri",
        "uint64  timestamp",
        "bool    late           bool    duplicate",
        "────────────────────────────────",
        "事件：Submitted / DuplicateDetected",
    ], fc=GREEN_FILL, ec=GREEN, align="left", title_size=9.8, body_size=7.8,
        pad_top=1.5, body_gap=3.4, line_gap=1.38)

    box(ax, 71.5, 61.5, 24.5, 23.8, "struct Batch", [
        "uint256 id",
        "bytes32 root",
        "uint32  count",
        "uint64  timestamp",
        "address anchor",
        "────────────────────",
        "事件：BatchAnchored",
    ], fc=ORANGE_FILL, ec=ORANGE, align="left", title_size=9.8, body_size=8.0,
        pad_top=1.5, body_gap=3.4, line_gap=1.34)

    arrow(ax, (31.5, 73.4), (36.0, 73.4), "1:N", color=BLUE, fontsize=8.0, label_offset=(0, 1.5))
    arrow(ax, (67.0, 73.4), (71.5, 73.4), "聚合", color=ORANGE, dashed=True, fontsize=8.0, label_offset=(0, 1.5))

    # SubmissionRegistry 的映射与角色
    box(ax, 4.0, 41.2, 27.5, 16.0, "任务与提交存储", [
        "_assignments: uint256 => Assignment",
        "_submissions: Submission[]",
        "_submissionIdsByAssignment:",
        "  mapping(uint256 => uint256[])",
    ], fc=GRAY_FILL, ec=GRAY_EDGE, align="left", title_size=9.0, body_size=7.6,
        pad_top=1.4, body_gap=3.3, line_gap=1.32)

    box(ax, 36.0, 41.2, 31.0, 16.0, "去重优先权与防重放映射", [
        "hashRecorded: bytes32 => bool",
        "firstSubmissionIdByHash: bytes32 => uint256",
        "nonces: address => uint256（EIP-712 防重放）",
        "assignmentCount / duplicateCount",
    ], fc=GRAY_FILL, ec=GRAY_EDGE, align="left", title_size=9.0, body_size=7.6,
        pad_top=1.4, body_gap=3.3, line_gap=1.32)

    box(ax, 71.5, 41.2, 24.5, 16.0, "AccessControl 角色", [
        "DEFAULT_ADMIN_ROLE（部署者）",
        "TEACHER_ROLE（项目负责人）",
        "STUDENT_ROLE（已授权研究者）",
        "verifyBatchProof(id, leaf, proof)",
    ], fc=GRAY_FILL, ec=GRAY_EDGE, align="left", title_size=9.0, body_size=7.5,
        pad_top=1.4, body_gap=3.3, line_gap=1.32)

    arrow(ax, (17.8, 61.5), (17.8, 57.2), None, color=BLUE, dashed=True, lw=1.2)
    arrow(ax, (51.5, 61.5), (51.5, 57.2), None, color=GREEN, dashed=True, lw=1.2)
    arrow(ax, (83.8, 61.5), (83.8, 57.2), None, color=ORANGE, dashed=True, lw=1.2)

    # 下半大框：PublicationRegistry
    panel(ax, 2.0, 8.2, 96.0, 27.6,
          "合约 2：PublicationRegistry（多方版本交接 · Solidity 0.8.24 / Berlin · append-only 批次登记）",
          fc="#FAF8FF", ec=PURPLE, header_color="#4C1D95", lw=1.4)

    box(ax, 4.0, 10.6, 25.5, 19.6, "struct Batch & 存储", [
        "struct Batch {",
        "  bytes32 root;",
        "  uint32  count;",
        "  address anchor;",
        "}",
        "_batches: uint256 => Batch",
    ], fc=PURPLE_FILL, ec=PURPLE, align="left", title_size=9.4, body_size=7.9,
        pad_top=1.5, body_gap=3.4, line_gap=1.32)

    box(ax, 33.5, 10.6, 30.0, 19.6, "角色分离与不可覆盖约束", [
        "DEFAULT_ADMIN_ROLE（登记管理员）",
        "ANCHOR_ROLE = keccak256(\"ANCHOR_ROLE\")",
        "构造约束：admin != 0 && anchor != 0",
        "          && admin != anchor",
        "错误：InvalidRoleAccounts / InvalidBatch",
        "      BatchAlreadyExists(batchId)",
    ], fc=TEAL_FILL, ec=TEAL, align="left", title_size=9.4, body_size=7.6,
        pad_top=1.5, body_gap=3.4, line_gap=1.32)

    box(ax, 66.5, 10.6, 29.8, 19.6, "核心方法与事件", [
        "anchorBatch(batchId, root, count)",
        "  仅 ANCHOR_ROLE；同 batchId 禁止覆写",
        "getBatch(batchId) -> Batch",
        "verifyBatchProof(batchId, leaf, proof)",
        "  MerkleProof.verifyCalldata",
        "event BatchAnchored(id, root, count, anchor)",
    ], fc=ORANGE_FILL, ec=ORANGE, align="left", title_size=9.4, body_size=7.4,
        pad_top=1.5, body_gap=3.4, line_gap=1.32)

    arrow(ax, (29.5, 20.4), (33.5, 20.4), "权限控制", style="<|-|>", color=TEAL, fontsize=7.6, label_offset=(0, 1.8))
    arrow(ax, (63.5, 20.4), (66.5, 20.4), "读写", style="<|-|>", color=PURPLE, fontsize=7.6, label_offset=(0, 1.8))

    ax.text(50, 3.6,
            "双合约域物理隔离：单方留证与版本交接各自部署、分权管理、互不替代；EIP-712 交付/签收签名由交接协议层与独立核验器按域绑定复核。",
            ha="center", va="center", fontproperties=FONT_CN, fontsize=8.3, color=LIGHT)

    save(fig, "fig2-contract-structure")


# ---------------------------------------------------------------------------
# 图 3：双路径核心业务时序图（上区：单方留证；下区：多方版本交接 + 停后端独立核验）
# ---------------------------------------------------------------------------
def fig3_submit_sequence():
    fig, ax = canvas(
        "ChainProof 双路径核心业务时序",
        "上区：单方成果留证主线（SubmissionRegistry）  |  下区：多方版本交接与脱离后端独立核验（PublicationRegistry）",
        figsize=(12.8, 9.2),
    )

    # ==================== 上半区：单方成果留证 ====================
    panel(ax, 1.5, 55.8, 97.0, 35.0,
          "路径 A：单方成果留证（研究者本地摘要 → EIP-712 签名 → 合约登记 → 3s 定时扫链索引）",
          fc="#F8FBFF", ec=BLUE, header_color=DARK, lw=1.2)

    top_parts = [
        (4.0, 17.5, "研究者浏览器"),
        (26.5, 14.5, "MetaMask"),
        (46.0, 21.5, "SubmissionRegistry"),
        (73.0, 23.0, "Go 后端（3s 轮询 + SQLite）"),
    ]
    tc = []
    for x, w, name in top_parts:
        box(ax, x, 80.5, w, 5.2, name, None, fc=BLUE_FILL, ec=BLUE, title_size=8.8)
        cx = x + w / 2
        tc.append(cx)
        ax.plot([cx, cx], [80.5, 57.2], color="#CBD5E1", lw=1.1, linestyle=(0, (4, 4)), zorder=0.8)

    def tmsg(y, i, j, label, dashed=False, color=MUTED, lw=1.35, offset=1.2, style="-|>"):
        arrow(ax, (tc[i], y), (tc[j], y), label, color=color, lw=lw, dashed=dashed,
              label_offset=(0, offset), fontsize=7.5, style=style)

    box(ax, 4.5, 74.6, 16.5, 3.6, "① 本地计算 SHA-256", None, fc=GREEN_FILL, ec=GREEN, title_size=7.8)
    tmsg(71.5, 0, 2, "② 查 firstSubmissionIdByHash（首次/重复）", color=BLUE)
    tmsg(67.2, 0, 1, "③ EIP-712 签名（含 nonce + deadline）", color=GREEN)
    tmsg(63.0, 1, 2, "④ submit(...) 验签 / 写记录 / 标 late·duplicate / 发 Submitted", color=ORANGE, lw=1.6)
    tmsg(58.6, 3, 2, "⑤ 3s 定时轮询 FilterLogs 合并扫链并写入 SQLite WAL", style="<|-|>", color=DARK, lw=1.4)

    # ==================== 下半区：多方版本交接与独立核验 ====================
    panel(ax, 1.5, 6.2, 97.0, 47.6,
          "路径 B：多方版本交接与脱离业务后端独立核验（交付 v1/v2 → 复算签收 v2 → 同批锚定 → 停后端直连核验）",
          fc="#FAF8FF", ec=PURPLE, header_color="#4C1D95", lw=1.2)

    bot_parts = [
        (3.2, 12.5, "交付方 (#2)"),
        (17.8, 12.5, "接收方 (#3)"),
        (32.4, 12.5, "锚定员 (#1)"),
        (47.0, 14.5, "Go 交接工作区"),
        (63.6, 15.8, "PublicationRegistry"),
        (81.5, 15.2, "独立核验器(5174/CLI)"),
    ]
    bc = []
    for x, w, name in bot_parts:
        fc = TEAL_FILL if "核验" in name else (ORANGE_FILL if "Registry" in name else PURPLE_FILL)
        ec = TEAL if "核验" in name else (ORANGE if "Registry" in name else PURPLE)
        box(ax, x, 43.4, w, 5.2, name, None, fc=fc, ec=ec, title_size=8.4)
        cx = x + w / 2
        bc.append(cx)
        ax.plot([cx, cx], [43.4, 8.0], color="#CBD5E1", lw=1.1, linestyle=(0, (4, 4)), zorder=0.8)

    def bmsg(y, i, j, label, dashed=False, color=MUTED, lw=1.35, offset=1.2, style="-|>"):
        arrow(ax, (bc[i], y), (bc[j], y), label, color=color, lw=lw, dashed=dashed,
              label_offset=(0, offset), fontsize=7.4, style=style)

    bmsg(39.8, 0, 3, "① 上传 v1、v2 PDF 并签 EIP-712 Delivery（v2 绑定 parentCommitment = v1.commitment）",
         color=PURPLE, lw=1.5)
    bmsg(34.8, 1, 3, "② 下载 v2 原件并本地复算 SHA-256 核对一致，签 EIP-712 Receipt 签收 v2",
         style="<|-|>", color=BLUE, lw=1.5)
    bmsg(29.8, 2, 3, "③ 准备两叶同批（v1 + v2），构建 Merkle Root", color=DARK, lw=1.4)
    bmsg(25.0, 2, 4, "④ anchorBatch(batchId, root, 2) 上链登记 → BatchAnchored", color=ORANGE, lw=1.7)
    bmsg(20.4, 3, 4, "⑤ AnchorConfirmer 确认回执并生成可携 JSON 凭证（v1 / v2）",
         style="<|-|>", color=PURPLE, dashed=True, lw=1.35)

    # 停业务后端强调带
    box(ax, 46.8, 14.0, 15.0, 3.8, "【停止 Go 业务后端】", None,
        fc=RED_FILL, ec=RED, lw=1.3, title_size=7.9, title_color=RED)

    bmsg(15.9, 5, 4, "⑥ 原件 + 凭证 + 可信配置直连只读 RPC", color=TEAL, lw=1.9, offset=1.3)
    box(ax, 66.0, 8.2, 30.8, 4.2, "⑦ 逐项复算摘要/双签/父版同批证明/链上日志 → 0/1/2", None,
        fc=TEAL_FILL, ec=TEAL, lw=1.3, title_size=7.5, title_color=TEAL)

    ax.text(50, 2.5,
            "两条路径共享钱包与本地 RPC，但合约域、签名结构与凭证严格隔离；已锚定凭证在业务后端停服后仍可独立核验。",
            ha="center", va="center", fontproperties=FONT_CN, fontsize=8.3, color=LIGHT)

    save(fig, "fig3-submit-sequence")


# ---------------------------------------------------------------------------
# 图 4：双路径 Merkle 批次与排序对证明示意图
# ---------------------------------------------------------------------------
def fig4_merkle_batch():
    fig, ax = canvas(
        "双路径 Merkle 批次结构与排序对证明（OZ MerkleProof 兼容）",
        "统一内部节点公式：H_pair(a, b) = keccak256(min(a, b) || max(a, b))（字典序/数值升序，奇数层复制末叶）",
        figsize=(12.8, 8.2),
    )

    # ==================== 左半区：单方批次（4 叶） ====================
    panel(ax, 1.8, 10.5, 53.5, 79.5,
          "一、单方成果批次（SubmissionRegistry · 示例 4 叶）",
          fc="#F8FBFF", ec=BLUE, header_color=DARK, lw=1.3)

    # 顶层 Root 与链上 Batch
    box(ax, 16.5, 74.5, 24.0, 8.5, "Root = H_pair(H12, H34)",
        ["链上 Batch{id, root, count=4, timestamp, anchor}"],
        fc=GREEN_FILL, ec=GREEN, lw=1.4, title_size=9.0, body_size=7.2, pad_top=1.3, body_gap=3.3)

    # 中间层
    box(ax, 6.2, 56.5, 19.0, 8.2, "H12 = H_pair(L1, L2)",
        ["排序对哈希"], fc=ORANGE_FILL, ec=ORANGE, lw=1.5, title_size=8.6, body_size=7.2, pad_top=1.3, body_gap=3.2)
    box(ax, 31.8, 56.5, 19.0, 8.2, "H34 = H_pair(L3, L4)",
        ["兄弟节点（入 Proof）"], fc=GRAY_FILL, ec=GRAY_EDGE, title_size=8.6, body_size=7.2, pad_top=1.3, body_gap=3.2)

    # 4 个叶子
    leaves_left = [
        (3.6, "L1", "提交 #1", "兄弟节点", GRAY_FILL, GRAY_EDGE),
        (16.4, "L2", "提交 #2", "待验证叶", ORANGE_FILL, ORANGE),
        (29.2, "L3", "提交 #3", "普通叶子", BLUE_FILL, BLUE),
        (42.0, "L4", "提交 #4", "普通叶子", BLUE_FILL, BLUE),
    ]
    for x, t, s1, s2, fc, ec in leaves_left:
        box(ax, x, 35.5, 11.4, 11.2, t, [s1, s2], fc=fc, ec=ec,
            lw=1.8 if t == "L2" else 1.1, title_size=9.5, body_size=7.3, pad_top=1.3, body_gap=3.2)

    # 连线（普通 + L2 高亮路径）
    arrow(ax, (9.3, 46.7), (13.0, 56.5), style="-", color=LIGHT, lw=1.3)
    arrow(ax, (34.9, 46.7), (38.5, 56.5), style="-", color=LIGHT, lw=1.3)
    arrow(ax, (47.7, 46.7), (44.0, 56.5), style="-", color=LIGHT, lw=1.3)
    arrow(ax, (41.3, 64.7), (33.5, 74.5), style="-", color=LIGHT, lw=1.3)

    # L2 橙色验证路径
    arrow(ax, (22.1, 46.7), (18.5, 56.5), style="-", color=ORANGE, lw=2.8)
    arrow(ax, (15.7, 64.7), (23.5, 74.5), style="-", color=ORANGE, lw=2.8)

    # 单方叶子公式与 L2 Proof 说明
    box(ax, 3.6, 13.0, 49.8, 17.5, "单方叶子公式与 Proof 校验", [
        "Leaf = keccak256(keccak256(abi.encode(",
        "         id, assignmentId, fileHash, submitter, timestamp)))",
        "L2 的 Proof = [L1, H34]（长度 = ceil(log2(count)) = 2）",
        "验证：H_pair(H_pair(L2, L1), H34) == 链上 Batch.root",
    ], fc="#FFFDF7", ec=ORANGE, align="left", title_size=8.8, body_size=7.4,
        pad_top=1.4, body_gap=3.3, line_gap=1.35)

    # ==================== 右半区：版本交接两叶同批 ====================
    panel(ax, 57.5, 10.5, 40.7, 79.5,
          "二、版本交接两叶同批（PublicationRegistry）",
          fc="#FAF8FF", ec=PURPLE, header_color="#4C1D95", lw=1.3)

    # 顶层 Root
    box(ax, 61.5, 72.5, 32.8, 10.5, "Root = H_pair(Leaf_v1, Leaf_v2)", [
        "PublicationRegistry.Batch{root, count=2, anchor}",
        "v1 与 v2 同批登记，禁止跨批拼凑父版",
    ], fc=TEAL_FILL, ec=TEAL, lw=1.5, title_size=9.0, body_size=7.3, pad_top=1.4, body_gap=3.4)

    # v1 与 v2 两个叶子
    box(ax, 59.0, 42.5, 16.4, 18.0, "Leaf_v1（交付冻结）", [
        "v1 仅交付方签名",
        "hasReceipt = false",
        "parent = 0x00...00",
        "─────────────",
        "proof(v1) = [Leaf_v2]",
    ], fc=BLUE_FILL, ec=BLUE, lw=1.5, title_size=8.4, body_size=7.2, pad_top=1.4, body_gap=3.3, line_gap=1.32)

    box(ax, 80.4, 42.5, 16.4, 18.0, "Leaf_v2（交付+签收）", [
        "交付方 + 接收方双签",
        "hasReceipt = true",
        "parent = commit_v1",
        "─────────────",
        "proof(v2) = [Leaf_v1]",
    ], fc=PURPLE_FILL, ec=PURPLE, lw=1.8, title_size=8.4, body_size=7.2, pad_top=1.4, body_gap=3.3, line_gap=1.32)

    # 叶子到根的连线
    arrow(ax, (67.2, 60.5), (73.5, 72.5), None, style="-", color=TEAL, lw=2.4)
    arrow(ax, (88.6, 60.5), (82.5, 72.5), None, style="-", color=PURPLE, lw=2.4)

    # 父承诺引用箭头（v2 -> v1）
    arrow(ax, (80.4, 51.5), (75.4, 51.5), "父承诺", color=RED, lw=1.6, dashed=True,
          fontsize=7.3, label_offset=(0, 2.7))

    # 交接叶子公式与互证说明
    box(ax, 59.5, 13.0, 36.9, 24.5, "交接叶子公式与同批互证约束", [
        "versionCommitment = keccak256(abi.encode(",
        "  deliveryDigest, senderSigHash,",
        "  hasReceipt, receiverSigHash))",
        "Leaf = keccak256(versionCommitment)",
        "──────────────────────────────────",
        "独立核验强制校验：v1 与 v2 同 batchId、同 root，",
        "且 proof(v1)[0] == Leaf_v2、proof(v2)[0] == Leaf_v1。",
    ], fc="#F5F3FF", ec=PURPLE, align="left", title_size=8.6, body_size=7.25,
        pad_top=1.4, body_gap=3.3, line_gap=1.34)

    ax.text(50, 4.2,
            "链上仅存储批次 Merkle Root 与条目数，显著降低批量存证成本；排序对哈希确保前端、Go 后端、独立核验器与合约 MerkleProof 计算完全一致。",
            ha="center", va="center", fontproperties=FONT_CN, fontsize=8.3, color=LIGHT)

    save(fig, "fig4-merkle-batch")


def main():
    os.makedirs(BASE, exist_ok=True)
    fig1_architecture()
    fig2_contract_structure()
    fig3_submit_sequence()
    fig4_merkle_batch()
    print("generated:", BASE)


if __name__ == "__main__":
    main()
