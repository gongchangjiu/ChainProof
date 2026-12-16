import { useEffect, useState } from "react";
import Icon from "../components/Icon";
import { Badge, EmptyState, Spinner } from "../components/ui";
import { fetchAuditLogs } from "../lib/api";

const ACTION_OPTIONS = [
  { value: "", label: "全部动作" },
  { value: "auth.login", label: "钱包登录" },
  { value: "batch.confirm", label: "批次确认" },
  { value: "submission.confirm", label: "提交关联" },
  { value: "file.upload", label: "文件上传" },
  { value: "report.export", label: "报表导出" },
  { value: "similarity.compare", label: "内容比对" },
  { value: "user.update_role", label: "角色变更" },
  { value: "user.update_wallet", label: "钱包变更" },
  { value: "user.update_profile", label: "个人资料更新" },
  { value: "user.update_student_profile", label: "研究者资料更新" },
  { value: "assignment.create", label: "成果任务创建" },
  { value: "assignment.update", label: "成果任务更新" },
  { value: "course.create", label: "研究项目创建" },
  { value: "course.update", label: "研究项目更新" },
  { value: "course.delete", label: "研究项目删除" },
  { value: "file.delete", label: "文件删除" },
  { value: "appeal.create", label: "申诉提交" },
  { value: "appeal.resolve", label: "申诉处理" }
];

function actionTone(action) {
  if (action.startsWith("auth.")) return "info";
  if (action.startsWith("user.")) return "warning";
  if (action.startsWith("file.")) return "success";
  if (action.startsWith("batch.")) return "info";
  return "neutral";
}

function formatLogTime(value) {
  if (!value) return "—";
  return new Date(value).toLocaleString("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false
  });
}

export default function AuditLogs({ wallet, roles }) {
  const [logs, setLogs] = useState([]);
  const [page, setPage] = useState(1);
  const [pageSize] = useState(20);
  const [total, setTotal] = useState(0);
  const [action, setAction] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [refreshTick, setRefreshTick] = useState(0);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      if (!wallet || !roles?.teacher) {
        setLogs([]);
        setTotal(0);
        return;
      }

      setLoading(true);
      setError("");
      try {
        const data = await fetchAuditLogs(wallet, { page, pageSize, action });
        if (cancelled) return;
        setLogs(Array.isArray(data?.items) ? data.items : []);
        setTotal(Number(data?.total) || 0);
      } catch (loadError) {
        if (cancelled) return;
        setError(loadError?.message || "读取审计日志失败");
      } finally {
        if (!cancelled) setLoading(false);
      }
    }

    load();
    return () => {
      cancelled = true;
    };
  }, [wallet, roles?.teacher, page, pageSize, action, refreshTick]);

  const totalPages = Math.max(1, Math.ceil(total / pageSize));

  if (!wallet) {
    return (
      <div className="card">
        <EmptyState
          icon="lock"
          title="需要连接项目负责人钱包"
          description="审计日志需要后端登录。连接项目负责人钱包后会自动签名登录。"
        />
      </div>
    );
  }

  if (!roles?.teacher) {
    return (
      <div className="card">
        <EmptyState
          icon="lock"
          title="当前账户不是项目负责人"
          description="审计日志仅对项目负责人和管理员开放。"
        />
      </div>
    );
  }

  return (
    <div className="page-stack">
      <div className="card">
        <div className="records-toolbar">
          <select
            className="input select"
            value={action}
            onChange={(event) => {
              setAction(event.target.value);
              setPage(1);
            }}
          >
            {ACTION_OPTIONS.map((item) => (
              <option key={item.value || "all"} value={item.value}>
                {item.label}
              </option>
            ))}
          </select>

          <button
            type="button"
            className="btn btn-ghost"
            onClick={() => setRefreshTick((tick) => tick + 1)}
            disabled={loading}
          >
            <Icon name="refresh" size={16} />
            刷新
          </button>

          <button
            type="button"
            className="btn btn-ghost"
            onClick={() => {
              setPage(1);
              setAction("");
              setRefreshTick((tick) => tick + 1);
            }}
          >
            重置筛选
          </button>
        </div>

        <div className="records-summary">
          <span>
            共 <strong>{total}</strong> 条审计记录，当前第 {page}/{totalPages} 页
          </span>
          <span className="mono muted">后端 audit_logs</span>
        </div>

        {loading ? (
          <div className="inline-loading">
            <Spinner /> 正在读取审计日志…
          </div>
        ) : error ? (
          <div className="alert alert-error">
            <div>
              <strong>读取失败</strong>
              <p>{error}</p>
            </div>
          </div>
        ) : logs.length === 0 ? (
          <EmptyState
            icon="list"
            title="暂无审计记录"
            description="登录、授权、批次、上传、导出等操作会写入审计日志。"
          />
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>时间</th>
                  <th>动作</th>
                  <th>对象</th>
                  <th>操作者</th>
                  <th>IP</th>
                  <th>详情</th>
                </tr>
              </thead>
              <tbody>
                {logs.map((item) => (
                  <tr key={item.id}>
                    <td>{formatLogTime(item.createdAt)}</td>
                    <td>
                      <Badge tone={actionTone(item.action || "")}>{item.action || "—"}</Badge>
                    </td>
                    <td className="mono">
                      {item.targetType || "—"}
                      {item.targetId ? ` #${item.targetId}` : ""}
                    </td>
                    <td className="mono">{item.actorId || "—"}</td>
                    <td className="mono muted">{item.ip || "—"}</td>
                    <td>
                      <code className="mono small wrap">{item.detail || "—"}</code>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}

        <div className="button-row audit-pagination">
          <button
            type="button"
            className="btn btn-ghost sm"
            onClick={() => setPage((current) => Math.max(1, current - 1))}
            disabled={loading || page <= 1}
          >
            上一页
          </button>
          <button
            type="button"
            className="btn btn-ghost sm"
            onClick={() => setPage((current) => Math.min(totalPages, current + 1))}
            disabled={loading || page >= totalPages}
          >
            下一页
          </button>
        </div>
      </div>
    </div>
  );
}
