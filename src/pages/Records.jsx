import { useDeferredValue, useEffect, useMemo, useRef, useState } from "react";
import Icon from "../components/Icon";
import { Badge, CopyButton, EmptyState, Modal, Spinner } from "../components/ui";
import { exportReportCsv, fetchReceiptForChainSubmission } from "../lib/api";
import { CHAIN_NAME, CONTRACT_ADDRESS, EXPECTED_CHAIN_ID } from "../lib/chain";
import { formatDateTime, formatTime, safeExternalUrl, shortAddress, shortHash } from "../lib/format";

function assignmentTitleFromMap(assignmentMap, id) {
  const found = assignmentMap.get(Number(id));
  return found ? found.title : `成果任务 #${id}`;
}

function statusOf(item) {
  if (item.duplicate) return { tone: "danger", label: "重复哈希" };
  if (item.late) return { tone: "warning", label: "逾期" };
  return { tone: "success", label: "已留证" };
}

function escapeHtml(value) {
  return String(value ?? "").replace(/[&<>"']/g, (character) => {
    switch (character) {
      case "&":
        return "&amp;";
      case "<":
        return "&lt;";
      case ">":
        return "&gt;";
      case '"':
        return "&quot;";
      default:
        return "&#39;";
    }
  });
}

function printEvidence(item, assignmentMap) {
  const assignment = assignmentMap.get(Number(item.assignmentId));
  const title = assignment?.title || `成果任务 #${item.assignmentId}`;
  const course = assignment?.course || "—";
  const externalUrl = safeExternalUrl(item.uri);
  const generatedAt = formatDateTime(new Date(), { withSeconds: true });

  const html = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<title>ChainProof 证据包 #${escapeHtml(item.id)}</title>
<style>
  body { font-family: "Microsoft YaHei", "PingFang SC", Arial, sans-serif; color: #0f172a; margin: 36px; line-height: 1.6; }
  h1 { font-size: 22px; margin: 0 0 4px; }
  .sub { color: #64748b; font-size: 12px; margin-bottom: 22px; }
  .badge { display: inline-block; padding: 3px 8px; border-radius: 999px; background: #eef2ff; color: #4338ca; font-size: 11px; margin-right: 6px; }
  table { width: 100%; border-collapse: collapse; margin: 16px 0; }
  th, td { border: 1px solid #e2e8f0; padding: 8px 10px; vertical-align: top; text-align: left; font-size: 12.5px; }
  th { width: 130px; background: #f8fafc; color: #475569; font-weight: 600; }
  code { font-family: Consolas, monospace; word-break: break-all; }
  h2 { font-size: 15px; margin-top: 24px; }
  ol { padding-left: 20px; font-size: 12.5px; }
  .note { margin-top: 26px; padding: 12px 14px; border-radius: 8px; background: #fffbeb; border: 1px solid #fde68a; color: #92400e; font-size: 12px; }
  .foot { margin-top: 30px; border-top: 1px solid #e2e8f0; padding-top: 10px; color: #94a3b8; font-size: 11px; }
  @media print { body { margin: 18mm; } .no-print { display: none; } }
</style>
</head>
<body>
  <h1>链证 ChainProof · 留证证据包</h1>
  <div class="sub">生成时间：${escapeHtml(generatedAt)}</div>

  <span class="badge">链上记录 #${escapeHtml(item.id)}</span>
  <span class="badge">${escapeHtml(CHAIN_NAME)} · chainId ${EXPECTED_CHAIN_ID}</span>
  <span class="badge">${item.duplicate ? "重复哈希" : "首次留证"}</span>
  ${item.late ? '<span class="badge">逾期提交</span>' : ""}

  <table>
    <tr><th>链上记录编号</th><td>#${escapeHtml(item.id)}</td></tr>
    <tr><th>成果任务</th><td>${escapeHtml(title)}</td></tr>
    <tr><th>研究项目</th><td>${escapeHtml(course)}</td></tr>
    <tr><th>文件名</th><td>${escapeHtml(item.fileName || "未命名文件")}</td></tr>
    <tr><th>SHA-256</th><td><code>${escapeHtml(item.fileHash)}</code></td></tr>
    <tr><th>提交者</th><td><code>${escapeHtml(item.submitter)}</code></td></tr>
    <tr><th>区块时间</th><td>${escapeHtml(formatTime(item.timestamp))}</td></tr>
    <tr><th>状态</th><td>${item.duplicate ? "重复哈希" : "首次留证"}；${item.late ? "逾期提交" : "未逾期"}</td></tr>
    <tr><th>外部链接</th><td>${externalUrl ? `<code>${escapeHtml(externalUrl)}</code>` : "—"}</td></tr>
    <tr><th>留证合约</th><td><code>${escapeHtml(CONTRACT_ADDRESS)}</code></td></tr>
  </table>

  <h2>验证方法</h2>
  <ol>
    <li>打开链证 ChainProof 的“留证核验”页面。</li>
    <li>上传原始文件；系统会在浏览器本地重新计算 SHA-256。</li>
    <li>将计算结果与上方 SHA-256 比对，并确认链上记录编号、提交者与区块时间。</li>
    <li>任何第三方都可以独立执行以上步骤，无需平台数据库权限。</li>
  </ol>

  <div class="note">
    本证据包说明：文件内容与链上哈希一致，且该哈希在所述区块时间已存在、由对应地址提交。
    它不证明提交者一定是原创作者，也不替代内容比对、学术审查或司法鉴定。
  </div>

  <div class="foot">由链证 ChainProof 生成 · ${escapeHtml(CHAIN_NAME)} · 合约 ${escapeHtml(CONTRACT_ADDRESS)}</div>
  <script>window.onload = function () { window.print(); };</script>
</body>
</html>`;

  const win = window.open("", "_blank", "width=920,height=760");
  if (!win) return false;
  win.document.open();
  win.document.write(html);
  win.document.close();
  return true;
}

export default function Records({ submissions, assignments, wallet, roles, notify }) {
  const [query, setQuery] = useState("");
  const deferredQuery = useDeferredValue(query);
  const [assignmentFilter, setAssignmentFilter] = useState("all");
  const [statusFilter, setStatusFilter] = useState("all");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);
  const [selected, setSelected] = useState(null);
  const [exporting, setExporting] = useState(false);
  const [jsonBusy, setJsonBusy] = useState(false);

  const assignmentMap = useMemo(
    () => new Map(assignments.map((item) => [Number(item.id), item])),
    [assignments]
  );
  const filterKey = `${deferredQuery}|${assignmentFilter}|${statusFilter}|${pageSize}|${wallet?.account || ""}`;
  const prevFilterKeyRef = useRef(filterKey);

  async function handleExport() {
    if (!wallet) {
      notify("请先连接项目负责人钱包", "error");
      return;
    }

    setExporting(true);
    try {
      const { blob, filename } = await exportReportCsv(wallet, {
        chainAssignmentId: assignmentFilter === "all" ? "" : assignmentFilter
      });
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = filename;
      link.click();
      URL.revokeObjectURL(url);
      notify("CSV 已导出", "success");
    } catch (exportError) {
      notify(exportError?.message || "导出失败", "error");
    } finally {
      setExporting(false);
    }
  }

  function handlePrint(item) {
    if (!printEvidence(item, assignmentMap)) {
      notify("浏览器拦截了新窗口，请允许弹窗后重试", "error");
    }
  }

  async function handleDownloadJson(item) {
    if (!wallet) {
      notify("请先连接钱包", "error");
      return;
    }

    setJsonBusy(true);
    try {
      let source = "backend";
      let merkleUnavailableReason = "";
      let receipt;
      try {
        receipt = await fetchReceiptForChainSubmission(wallet, item.id);
      } catch (error) {
        if (error?.status === 403) {
          notify("无权导出他人的留证收据", "error");
          return;
        }
        source = "chain";
        merkleUnavailableReason =
          error?.status === 404 ? "index-pending" : "backend-unavailable";
        receipt = {
          submission: item,
          assignment: assignmentMap.get(Number(item.assignmentId)) || null,
          merkle: null,
          hasMerkle: false,
          merkleUnavailableReason,
          issuedAt: new Date().toISOString()
        };
      }

      const payload = {
        version: 1,
        exportedAt: new Date().toISOString(),
        chainId: EXPECTED_CHAIN_ID,
        contractAddress: CONTRACT_ADDRESS,
        source,
        receipt
      };
      const blob = new Blob([JSON.stringify(payload, null, 2)], {
        type: "application/json"
      });
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = `chainproof-evidence-${item.id}.json`;
      link.click();
      URL.revokeObjectURL(url);

      if (source === "backend") {
        notify("JSON 证据包已下载", "success");
      } else if (merkleUnavailableReason === "index-pending") {
        notify("索引尚未同步，已用链上数据生成本地收据（不含 Merkle）", "warning");
      } else {
        notify("后端不可用，已用链上数据生成本地收据（不含 Merkle）", "warning");
      }
    } catch (error) {
      notify(error?.message || "导出 JSON 失败", "error");
    } finally {
      setJsonBusy(false);
    }
  }

  const filtered = useMemo(() => {
    const keyword = deferredQuery.trim().toLowerCase();

    return submissions
      .filter((item) => {
        if (assignmentFilter !== "all" && String(item.assignmentId) !== assignmentFilter) {
          return false;
        }
        if (statusFilter === "duplicate" && !item.duplicate) return false;
        if (statusFilter === "late" && !item.late) return false;
        if (statusFilter === "normal" && (item.duplicate || item.late)) return false;
        if (!keyword) return true;

        return (
          item.fileName.toLowerCase().includes(keyword) ||
          item.fileHash.toLowerCase().includes(keyword) ||
          item.submitter.toLowerCase().includes(keyword) ||
          assignmentTitleFromMap(assignmentMap, item.assignmentId).toLowerCase().includes(keyword)
        );
      })
      .sort((a, b) => b.id - a.id);
  }, [submissions, assignmentMap, deferredQuery, assignmentFilter, statusFilter]);

  const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize));
  const safePage = prevFilterKeyRef.current !== filterKey ? 1 : Math.min(page, totalPages);
  useEffect(() => {
    if (prevFilterKeyRef.current !== filterKey) {
      prevFilterKeyRef.current = filterKey;
      if (page !== 1) setPage(1);
      return;
    }
    if (page > totalPages) setPage(totalPages);
  }, [filterKey, page, totalPages]);

  const pagedRows = useMemo(() => {
    const start = (safePage - 1) * pageSize;
    return filtered.slice(start, start + pageSize);
  }, [filtered, safePage, pageSize]);
  const rangeStart = filtered.length === 0 ? 0 : (safePage - 1) * pageSize + 1;
  const rangeEnd = filtered.length === 0 ? 0 : Math.min(safePage * pageSize, filtered.length);

  return (
    <div className="page-stack">
      <div className="card">
        <div className="records-toolbar">
          <div className="search-box">
            <Icon name="search" size={17} />
            <input
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder="搜索文件名、哈希、提交者或成果任务"
            />
          </div>

          <select
            className="input select"
            value={assignmentFilter}
            onChange={(event) => setAssignmentFilter(event.target.value)}
          >
            <option value="all">全部成果任务</option>
            {assignments.map((item) => (
              <option key={item.id} value={item.id}>
                #{item.id} {item.title}
              </option>
            ))}
          </select>

          <select
            className="input select"
            value={statusFilter}
            onChange={(event) => setStatusFilter(event.target.value)}
          >
            <option value="all">全部状态</option>
            <option value="normal">正常留证</option>
            <option value="duplicate">重复哈希</option>
            <option value="late">逾期提交</option>
          </select>

          {roles?.teacher ? (
            <button
              type="button"
              className="btn btn-ghost"
              onClick={handleExport}
              disabled={exporting}
              title="导出当前成果任务筛选下的 CSV"
            >
              {exporting ? <Spinner /> : <Icon name="download" size={16} />}
              导出 CSV
            </button>
          ) : null}
        </div>

        <div className="records-summary">
          <span>
            共 <strong>{submissions.length}</strong> 条记录，筛选匹配{" "}
            <strong>{filtered.length}</strong> 条
            {filtered.length > 0 ? (
              <>
                （当前第 <strong>{rangeStart}–{rangeEnd}</strong> 条）
              </>
            ) : null}
          </span>
          <span className="mono muted">链上数据 · 按记录编号倒序</span>
        </div>

        {filtered.length === 0 ? (
          <EmptyState
            icon="list"
            title="没有匹配的记录"
            description={
              submissions.length === 0
                ? "还没有任何留证记录。先提交文件，或运行 npm run seed:local 写入演示数据。"
                : "调整搜索关键词或筛选条件后再试。"
            }
          />
        ) : (
          <div className="table-wrap">
            <table className="data-table records-table">
              <thead>
                <tr>
                  <th>记录</th>
                  <th>文件</th>
                  <th>成果任务</th>
                  <th>提交者</th>
                  <th>区块时间</th>
                  <th>状态</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {pagedRows.map((item) => {
                  const status = statusOf(item);
                  return (
                    <tr key={item.id} className="clickable" onClick={() => setSelected(item)}>
                      <td className="mono">#{item.id}</td>
                      <td>
                        <div className="file-cell">
                          <span className="file-icon">
                            <Icon name="file" size={15} />
                          </span>
                          <div>
                            <div className="file-name">{item.fileName || "未命名文件"}</div>
                            <div className="mono muted small">{shortHash(item.fileHash)}</div>
                          </div>
                        </div>
                      </td>
                      <td>{assignmentTitleFromMap(assignmentMap, item.assignmentId)}</td>
                      <td className="mono">{shortAddress(item.submitter)}</td>
                      <td>{formatTime(item.timestamp)}</td>
                      <td>
                        <Badge tone={status.tone}>{status.label}</Badge>
                      </td>
                      <td>
                        <button type="button" className="link-btn" onClick={() => setSelected(item)}>
                          详情
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}

        {filtered.length > 0 ? (
          <div className="pagination">
            <span className="muted small">
              第 {safePage} / {totalPages} 页 · 每页
            </span>
            <select
              className="input select"
              style={{ width: "auto", minWidth: 88, padding: "4px 8px" }}
              value={pageSize}
              onChange={(event) => setPageSize(Number(event.target.value))}
              aria-label="每页显示条数"
            >
              <option value={25}>25 条</option>
              <option value={50}>50 条</option>
            </select>
            <div className="button-row">
              <button
                type="button"
                className="btn btn-ghost sm"
                disabled={safePage <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
              >
                上一页
              </button>
              <button
                type="button"
                className="btn btn-ghost sm"
                disabled={safePage >= totalPages}
                onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
              >
                下一页
              </button>
            </div>
          </div>
        ) : null}
      </div>

      <Modal
        open={Boolean(selected)}
        title={`留证记录 #${selected?.id || ""}`}
        onClose={() => setSelected(null)}
      >
        {selected ? (
          <div className="modal-detail">
            <div className="detail-grid">
              <div>
                <span>所属成果任务</span>
                <strong>{assignmentTitleFromMap(assignmentMap, selected.assignmentId)}</strong>
              </div>
              <div>
                <span>提交者</span>
                <strong className="mono">{selected.submitter}</strong>
              </div>
              <div>
                <span>区块时间</span>
                <strong>{formatTime(selected.timestamp)}</strong>
              </div>
              <div>
                <span>状态</span>
                <div className="badge-row">
                  {selected.duplicate ? <Badge tone="danger">重复哈希</Badge> : <Badge tone="success">首次留证</Badge>}
                  {selected.late ? <Badge tone="warning">逾期</Badge> : null}
                </div>
              </div>
              <div className="span-2">
                <span>文件名</span>
                <strong>{selected.fileName || "—"}</strong>
              </div>
              <div className="span-2">
                <span>文件哈希</span>
                <div className="inline-value">
                  <code className="mono wrap">{selected.fileHash}</code>
                  <CopyButton text={selected.fileHash} />
                </div>
              </div>
              {selected.uri ? (
                <div className="span-2">
                  <span>外部链接</span>
                  {safeExternalUrl(selected.uri) ? (
                    <a
                      href={safeExternalUrl(selected.uri)}
                      target="_blank"
                      rel="noreferrer"
                      className="text-link"
                    >
                      {selected.uri}
                      <Icon name="external" size={13} />
                    </a>
                  ) : (
                    <span className="muted small">链接协议不受支持，已禁用</span>
                  )}
                </div>
              ) : null}
            </div>
            <p className="modal-note">
              <Icon name="shield" size={14} />
              该记录由合约读取。验证文件时请重新计算 SHA-256，与上方哈希比对。
            </p>
            <div className="button-row modal-actions">
              <button
                type="button"
                className="btn btn-primary sm"
                onClick={() => handlePrint(selected)}
              >
                <Icon name="download" size={14} />
                打印 / 导出 PDF 证据包
              </button>
              <button
                type="button"
                className="btn btn-ghost sm"
                onClick={() => handleDownloadJson(selected)}
                disabled={jsonBusy}
              >
                {jsonBusy ? <Spinner size={14} /> : <Icon name="file" size={14} />}
                下载 JSON 收据
              </button>
            </div>
          </div>
        ) : null}
      </Modal>
    </div>
  );
}
