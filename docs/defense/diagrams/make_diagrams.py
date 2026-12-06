"""生成 ChainProof 课程报告所需的示意图。

运行方式：
    python docs/defense/diagrams/make_diagrams.py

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
MUTED = "#4B5563"
LIGHT = "#6B7280"
BLUE = "#2F6FB2"
BLUE_FILL = "#EAF2FB"
GREEN = "#2E8B57"
GREEN_FILL = "#EAF6EF"
ORANGE = "#D97706"
ORANGE_FILL = "#FFF4E5"
GRAY_FILL = "#F3F4F6"
GRAY_EDGE = "#9CA3AF"
DARK = "#1F3A5F"


def canvas(title):
    fig, ax = plt.subplots(figsize=(10, 6.2), dpi=220)
    fig.patch.set_facecolor("white")
    ax.set_xlim(0, 100)
    ax.set_ylim(0, 100)
    ax.axis("off")
    ax.text(50, 97.5, title, ha="center", va="center", fontproperties=FONT_CN_B,
            fontsize=15, color=DARK)
    ax.plot([34, 66], [94.2, 94.2], color=BLUE, lw=2, solid_capstyle="round")
    return fig, ax


def box(ax, x, y, w, h, title, lines=None, fc=BLUE_FILL, ec=BLUE, lw=1.2,
        title_size=11, body_size=9, align="center", pad_top=3.5, line_gap=1.55):
    patch = FancyBboxPatch(
        (x, y), w, h,
        boxstyle="round,pad=0.25,rounding_size=1.0",
        linewidth=lw, edgecolor=ec, facecolor=fc,
    )
    ax.add_patch(patch)
    if lines:
        ax.text(x + w / 2, y + h - pad_top, title, ha="center", va="top",
                fontproperties=FONT_CN_B, fontsize=title_size, color=TEXT)
        body = "\n".join(lines)
        if align == "left":
            ax.text(x + 1.5, y + h - pad_top - 4.0, body, ha="left", va="top",
                    fontproperties=FONT_CN, fontsize=body_size, color=MUTED,
                    linespacing=line_gap)
        else:
            ax.text(x + w / 2, y + h - pad_top - 4.0, body, ha="center", va="top",
                    fontproperties=FONT_CN, fontsize=body_size, color=MUTED,
                    linespacing=line_gap)
    else:
        ax.text(x + w / 2, y + h / 2, title, ha="center", va="center",
                fontproperties=FONT_CN_B, fontsize=title_size, color=TEXT)


def arrow(ax, p1, p2, label=None, color=MUTED, lw=1.5, style="-|>",
          rad=0.0, dashed=False, label_offset=(0, 1.8), fontsize=8.5,
          label_ha="center", label_x=None):
    linestyle = (0, (4, 3)) if dashed else "-"
    patch = FancyArrowPatch(
        p1, p2, arrowstyle=style, mutation_scale=12, linewidth=lw,
        color=color, linestyle=linestyle,
        connectionstyle=f"arc3,rad={rad}", shrinkA=2, shrinkB=2,
    )
    ax.add_patch(patch)
    if label:
        if label_x is None:
            mx = (p1[0] + p2[0]) / 2
        else:
            mx = label_x
        my = (p1[1] + p2[1]) / 2 + label_offset[1]
        ax.text(mx, my, label, ha=label_ha, va="center",
                fontproperties=FONT_CN, fontsize=fontsize, color=color,
                bbox=dict(boxstyle="round,pad=0.25", fc="white", ec="none", alpha=0.92))


def layer_tag(ax, x, y, h, text, color):
    patch = FancyBboxPatch(
        (x, y), 6.5, h,
        boxstyle="round,pad=0.2,rounding_size=0.8",
        linewidth=0, facecolor=color, alpha=0.12,
    )
    ax.add_patch(patch)
    ax.text(x + 3.25, y + h / 2, text, ha="center", va="center", rotation=90,
            fontproperties=FONT_CN_B, fontsize=10, color=color)


def fig1_architecture():
    fig, ax = canvas("ChainProof 系统总体架构")

    # 用户层
    layer_tag(ax, 2, 78, 14, "用户层", BLUE)
    users = [
        (12, "学生", ["提交 / 验证 / 申诉"]),
        (39, "教师", ["建作业 / 授权 / 批次"]),
        (66, "第三方", ["按哈希独立验证"]),
    ]
    for x, title, lines in users:
        box(ax, x, 79, 22, 12, title, lines, title_size=11, body_size=8.5)

    # 接入层
    layer_tag(ax, 2, 60, 13, "接入层", GREEN)
    box(ax, 12, 61, 37, 11, "React 18 + Vite", ["页面 / 本地 SHA-256 / 表单"], GREEN_FILL, GREEN)
    box(ax, 55, 61, 33, 11, "MetaMask", ["EIP-712 签名 / 交易确认"], GREEN_FILL, GREEN)
    arrow(ax, (43, 79), (43, 72), "使用", fontsize=8.5)
    arrow(ax, (70, 79), (70, 72), "签名", fontsize=8.5)
    arrow(ax, (49, 66.5), (55, 66.5), "签名请求 / 结果", style="<|-|>", fontsize=8)

    # 链上
    layer_tag(ax, 2, 39, 15, "链上", ORANGE)
    box(ax, 12, 39, 76, 15, "SubmissionRegistry 合约", [
        "Assignment：作业登记    Submission：存证记录    Batch：Merkle 根",
        "AccessControl：管理员 / 教师 / 学生    EIP-712 验签 / nonce / deadline",
    ], ORANGE_FILL, ORANGE, title_size=11, body_size=8.5)
    arrow(ax, (70, 61), (70, 54), "签名交易", color=ORANGE, lw=1.8, fontsize=8.5)

    # 链下
    layer_tag(ax, 2, 12, 22, "链下", BLUE)
    box(ax, 12, 12, 50, 22, "Go 后端（Gin + GORM）", [
        "用户 / 文件归档 / 链上事件索引",
        "Merkle 清单 / 查重 / 统计 / 审计",
        "JWT / 角色对账 / 限流 / 申诉通知",
    ], BLUE_FILL, BLUE, title_size=11, body_size=8.5)
    box(ax, 68, 12, 20, 22, "SQLite", [
        "users / courses",
        "assignments",
        "submissions",
        "batches / manifests",
        "audit / appeals",
    ], GRAY_FILL, GRAY_EDGE, title_size=11, body_size=8.5)

    arrow(ax, (50, 39), (50, 34), "事件订阅 / 索引", color=ORANGE, lw=1.8, fontsize=8.5)
    arrow(ax, (62, 23), (68, 23), "读写", style="<|-|>", fontsize=8.5)
    # React -> Go 的 REST 调用绕开链上盒子与左侧层标签
    ax.plot([12, 9.5], [61, 61], color=GREEN, lw=1.8)
    ax.plot([9.5, 9.5], [61, 34], color=GREEN, lw=1.8)
    arrow(ax, (9.5, 34), (12, 34), None, color=GREEN, lw=1.8)
    ax.text(10.4, 47.5, "REST API", rotation=90, ha="center", va="center",
            fontproperties=FONT_CN, fontsize=7.5, color=GREEN,
            bbox=dict(boxstyle="round,pad=0.2", fc="white", ec="none", alpha=0.92))

    ax.text(50, 5.5,
            "链上只存哈希、地址、作业编号、时间与状态；文件原文、姓名、学号、邮箱留在链下。",
            ha="center", va="center", fontproperties=FONT_CN, fontsize=8.5, color=LIGHT)
    fig.savefig(os.path.join(BASE, "fig1-architecture.png"), dpi=220,
                bbox_inches="tight", facecolor="white")
    fig.savefig(os.path.join(BASE, "fig1-architecture.svg"), bbox_inches="tight",
                facecolor="white")
    plt.close(fig)


def fig2_contract_structure():
    fig, ax = canvas("合约数据结构与索引关系")

    box(ax, 4, 54, 26, 34, "Assignment", [
        "chainAssignmentId",
        "title / course",
        "deadline",
        "creator",
        "active / status",
    ], BLUE_FILL, BLUE, align="left", title_size=11, body_size=9)
    box(ax, 37, 54, 26, 34, "Submission", [
        "chainSubmissionId",
        "assignmentId",
        "submitter",
        "fileHash / fileName / uri",
        "blockTime",
        "late / duplicate",
    ], GREEN_FILL, GREEN, align="left", title_size=11, body_size=9)
    box(ax, 70, 54, 26, 34, "Batch", [
        "chainBatchId",
        "root",
        "count",
        "blockTime",
        "anchor",
    ], ORANGE_FILL, ORANGE, align="left", title_size=11, body_size=9)

    arrow(ax, (30, 71), (37, 71), "1:N", fontsize=8)
    arrow(ax, (63, 71), (70, 71), "批次", dashed=True, fontsize=8)

    box(ax, 4, 16, 26, 22, "submissionIdsByAssignment", [
        "mapping(uint256 => uint256[])",
        "assignmentId → submissionIds",
        "用于按作业查询",
    ], GRAY_FILL, GRAY_EDGE, title_size=9.5, body_size=8.5)
    box(ax, 37, 16, 26, 22, "firstSubmissionIdByHash", [
        "mapping(bytes32 => uint256)",
        "fileHash → 首次 submissionId",
        "用于重复检测与优先权",
    ], GRAY_FILL, GRAY_EDGE, title_size=9.5, body_size=8.5)
    box(ax, 70, 16, 26, 22, "AccessControl（合约级）", [
        "DEFAULT_ADMIN_ROLE",
        "TEACHER_ROLE",
        "STUDENT_ROLE",
    ], GRAY_FILL, GRAY_EDGE, title_size=9.5, body_size=8.5)

    arrow(ax, (17, 54), (17, 38), "作业索引", dashed=True, fontsize=8)
    arrow(ax, (50, 54), (50, 38), "哈希索引", dashed=True, fontsize=8)

    ax.text(50, 7.5,
            "1:N assignmentId：一个作业包含多条提交；Batch.root 对应一批提交的 Merkle 根（proof 链下保存）。\n"
            "AccessControl 为合约级角色权限；链上不存文件原文与个人信息。",
            ha="center", va="center", fontproperties=FONT_CN, fontsize=8.2,
            color=LIGHT, linespacing=1.6)
    fig.savefig(os.path.join(BASE, "fig2-contract-structure.png"), dpi=220,
                bbox_inches="tight", facecolor="white")
    fig.savefig(os.path.join(BASE, "fig2-contract-structure.svg"), bbox_inches="tight",
                facecolor="white")
    plt.close(fig)


def self_loop(ax, x, y, label, direction=1, color=MUTED):
    start = (x, y + 1.8)
    end = (x, y - 1.8)
    rad = -1.25 if direction > 0 else 1.25
    patch = FancyArrowPatch(
        start, end, arrowstyle="-|>", mutation_scale=11, linewidth=1.4,
        color=color, connectionstyle=f"arc3,rad={rad}", shrinkA=1, shrinkB=1,
    )
    ax.add_patch(patch)
    tx = x + 4.5 * direction
    ax.text(tx, y, label, ha="center" if direction > 0 else "center", va="center",
            fontproperties=FONT_CN, fontsize=8.3, color=color,
            bbox=dict(boxstyle="round,pad=0.25", fc="white", ec="none", alpha=0.92))


def fig3_submit_sequence():
    fig, ax = canvas("提交存证时序")

    participants = [
        (2, 16, "学生浏览器"),
        (20, 13, "MetaMask"),
        (35, 20, "SubmissionRegistry"),
        (57, 13, "Go 索引器"),
        (72, 11, "SQLite"),
        (85, 13, "第三方验证者"),
    ]
    centers = []
    for x, w, name in participants:
        box(ax, x, 84, w, 8, name, None, title_size=9.5)
        centers.append(x + w / 2)
        ax.plot([x + w / 2, x + w / 2], [84, 12], color="#CBD5E1", lw=1.1,
                linestyle=(0, (4, 4)), zorder=0)

    def msg(y, i, j, label, dashed=False, color=MUTED, lw=1.4):
        arrow(ax, (centers[i], y), (centers[j], y), label, color=color,
              lw=lw, dashed=dashed, label_offset=(0, 1.5), fontsize=8.2)

    self_loop(ax, centers[0], 80, "① 本地计算 SHA-256")
    msg(75, 0, 2, "② 查询哈希是否已存在")
    msg(70, 2, 0, "首次记录 / 不存在", dashed=True)
    msg(65, 0, 1, "③ EIP-712 签名请求")
    msg(60, 1, 0, "signature", dashed=True)
    msg(55, 0, 2, "④ submit(...)")
    box(ax, 33, 47.5, 24, 5.5, "⑤ 验签 / nonce / 重复 / 逾期", None,
        ORANGE_FILL, ORANGE, title_size=8.2)
    msg(43, 2, 3, "⑥ Submitted 事件", color=ORANGE, lw=1.8)
    msg(37, 3, 4, "⑦ upsert 提交索引", color=GREEN, lw=1.8)
    msg(30, 5, 2, "⑧ 按哈希查询")
    msg(25, 2, 5, "首次提交者 + 区块时间", dashed=True)

    ax.text(50, 14.5,
            "签名覆盖 assignmentId、fileHash、fileName、uri、nonce、deadline；文件原文不上链。",
            ha="center", va="center", fontproperties=FONT_CN, fontsize=8.3, color=LIGHT)
    ax.text(50, 9,
            "后端只做索引与查询，链上记录是时间与顺序的最终事实来源。",
            ha="center", va="center", fontproperties=FONT_CN, fontsize=8.3, color=LIGHT)

    fig.savefig(os.path.join(BASE, "fig3-submit-sequence.png"), dpi=220,
                bbox_inches="tight", facecolor="white")
    fig.savefig(os.path.join(BASE, "fig3-submit-sequence.svg"), bbox_inches="tight",
                facecolor="white")
    plt.close(fig)


def fig4_merkle_batch():
    fig, ax = canvas("Merkle 批次与 Proof")

    leaves = [
        (4, "L1", "提交 #1", "H1 = Leaf(1)"),
        (27, "L2", "提交 #2", "H2 = Leaf(2)"),
        (52, "L3", "提交 #3", "H3 = Leaf(3)"),
        (75, "L4", "提交 #4", "H4 = Leaf(4)"),
    ]
    for x, title, line1, line2 in leaves:
        fill = ORANGE_FILL if title == "L2" else BLUE_FILL
        edge = ORANGE if title == "L2" else BLUE
        box(ax, x, 22, 18, 15, title, [line1, line2], fill, edge,
            title_size=10.5, body_size=8)

    box(ax, 15, 49, 19, 10, "H12 = H(L1 || L2)", None, GRAY_FILL, GRAY_EDGE, title_size=9.5)
    box(ax, 66, 49, 19, 10, "H34 = H(L3 || L4)", None, GRAY_FILL, GRAY_EDGE, title_size=9.5)
    box(ax, 39, 70, 22, 10, "Root = H(H12 || H34)", None, GREEN_FILL, GREEN, title_size=10)

    # 普通连线
    for p1, p2 in [
        ((13, 37), (19, 49)),
        ((61, 37), (70, 49)),
        ((84, 37), (81, 49)),
        ((71.5, 59), (56, 70)),
    ]:
        arrow(ax, p1, p2, style="-", color=LIGHT, lw=1.2)

    # L2 的 proof 路径
    arrow(ax, (36, 37), (30, 49), style="-", color=ORANGE, lw=3.0)
    arrow(ax, (24.5, 59), (44, 70), style="-", color=ORANGE, lw=3.0)

    box(ax, 68, 82, 28, 10, "链上 Batch",
        ["root = Root    count = 4"], ORANGE_FILL, ORANGE, title_size=10, body_size=8)
    arrow(ax, (61, 75), (68, 87), "只写 Root", color=ORANGE, lw=1.8, fontsize=8.5)

    box(ax, 62, 6, 34, 15, "L2 的 proof",
        ["[L1, H34]", "Verify(L2, proof) == Root"], ORANGE_FILL, ORANGE,
        title_size=9.5, body_size=8)

    ax.text(4, 10.5,
            "Leaf = keccak256(keccak256(abi.encode(\n"
            "  submissionId, assignmentId, fileHash, submitter, timestamp)))",
            ha="left", va="center", fontproperties=FONT_CN, fontsize=7.6, color=MUTED,
            linespacing=1.5)
    ax.text(50, 4,
            "每条记录保留 proof；任意第三方可验证某条记录属于该批次。",
            ha="center", va="center", fontproperties=FONT_CN, fontsize=8.3, color=LIGHT)

    fig.savefig(os.path.join(BASE, "fig4-merkle-batch.png"), dpi=220,
                bbox_inches="tight", facecolor="white")
    fig.savefig(os.path.join(BASE, "fig4-merkle-batch.svg"), bbox_inches="tight",
                facecolor="white")
    plt.close(fig)


def main():
    os.makedirs(BASE, exist_ok=True)
    fig1_architecture()
    fig2_contract_structure()
    fig3_submit_sequence()
    fig4_merkle_batch()
    print("generated:", BASE)


if __name__ == "__main__":
    main()
