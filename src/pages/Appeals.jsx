import { useEffect, useMemo, useState } from "react";
import Icon from "../components/Icon";
import { Badge, EmptyState, Field, Modal, Spinner } from "../components/ui";
import {
  createAppeal,
  fetchAppeals,
  fetchNotifications,
  markAllNotificationsRead,
  markNotificationRead,
  resolveAppeal
} from "../lib/api";

function formatTime(value) {
  if (!value) return "—";
  return new Date(value).toLocaleString("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false
  });
}

function statusMeta(status) {
  if (status === "accepted") return { tone: "success", label: "已受理" };
  if (status === "rejected") return { tone: "danger", label: "已驳回" };
  return { tone: "warning", label: "待处理" };
}

export default function Appeals({ wallet, roles, submissions, notify }) {
  const [appeals, setAppeals] = useState([]);
  const [notifications, setNotifications] = useState([]);
  const [unread, setUnread] = useState(0);
  const [selectedSubmission, setSelectedSubmission] = useState("");
  const [reason, setReason] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [refreshTick, setRefreshTick] = useState(0);
  const [resolving, setResolving] = useState(null);
  const [resolution, setResolution] = useState("");
  const [savingResolve, setSavingResolve] = useState(false);

  const ownSubmissions = useMemo(() => {
    if (!wallet?.account) return [];
    const account = wallet.account.toLowerCase();
    return submissions
      .filter((item) => String(item.submitter || "").toLowerCase() === account)
      .slice()
      .sort((a, b) => b.id - a.id);
  }, [submissions, wallet?.account]);

  useEffect(() => {
    if (!wallet) {
      setAppeals([]);
      setNotifications([]);
      setUnread(0);
      return undefined;
    }

    let cancelled = false;

    async function load() {
      setLoading(true);
      setError("");
      try {
        const [appealData, notificationData] = await Promise.all([
          fetchAppeals(wallet, { page: 1, pageSize: 50 }),
          fetchNotifications(wallet, { page: 1, pageSize: 20 })
        ]);
        if (cancelled) return;
        setAppeals(Array.isArray(appealData?.items) ? appealData.items : []);
        setNotifications(
          Array.isArray(notificationData?.items) ? notificationData.items : []
        );
        setUnread(Number(notificationData?.unread) || 0);
      } catch (loadError) {
        if (!cancelled) setError(loadError?.message || "读取申诉与通知失败");
      } finally {
        if (!cancelled) setLoading(false);
      }
    }

    load();
    return () => {
      cancelled = true;
    };
  }, [wallet, refreshTick]);

  async function handleCreateAppeal(event) {
    event.preventDefault();
    if (!selectedSubmission) {
      notify("请选择要申诉的提交记录", "error");
      return;
    }
    if (reason.trim().length < 4) {
      notify("申诉理由至少 4 个字", "error");
      return;
    }

    setSubmitting(true);
    try {
      await createAppeal(wallet, {
        chainSubmissionId: Number(selectedSubmission),
        reason: reason.trim()
      });
      setReason("");
      setSelectedSubmission("");
      notify("申诉已提交，等待项目负责人处理", "success");
      setRefreshTick((tick) => tick + 1);
    } catch (submitError) {
      notify(submitError?.message || "提交申诉失败", "error");
    } finally {
      setSubmitting(false);
    }
  }

  async function handleResolve(status) {
    if (!resolving) return;
    setSavingResolve(true);
    try {
      await resolveAppeal(wallet, resolving.id, {
        status,
        resolution: resolution.trim()
      });
      notify(status === "accepted" ? "申诉已受理" : "申诉已驳回", "success");
      setResolving(null);
      setResolution("");
      setRefreshTick((tick) => tick + 1);
    } catch (resolveError) {
      notify(resolveError?.message || "处理申诉失败", "error");
    } finally {
      setSavingResolve(false);
    }
  }

  async function handleMarkRead(item) {
    try {
      await markNotificationRead(wallet, item.id);
      setRefreshTick((tick) => tick + 1);
    } catch (markError) {
      notify(markError?.message || "标记已读失败", "error");
    }
  }

  async function handleMarkAllRead() {
    try {
      await markAllNotificationsRead(wallet);
      notify("全部通知已标记为已读", "success");
      setRefreshTick((tick) => tick + 1);
    } catch (markError) {
      notify(markError?.message || "标记已读失败", "error");
    }
  }

  if (!wallet) {
    return (
      <div className="card">
        <EmptyState
          icon="alert"
          title="连接钱包后查看申诉与通知"
          description="申诉与处理结果保存在链下数据库；链上留证记录保持只读。"
        />
      </div>
    );
  }

  return (
    <div className="page-stack">
      <div className="card">
        <div className="card-head">
          <div>
            <h2>通知</h2>
            <p>申诉处理结果会以通知形式发送给申诉人。</p>
          </div>
          <div className="badge-row">
            {unread > 0 ? <Badge tone="warning">{unread} 条未读</Badge> : <Badge tone="neutral">无未读</Badge>}
            <button
              type="button"
              className="btn btn-ghost sm"
              onClick={handleMarkAllRead}
              disabled={unread === 0}
            >
              全部已读
            </button>
            <button
              type="button"
              className="btn btn-ghost sm"
              onClick={() => setRefreshTick((tick) => tick + 1)}
            >
              <Icon name="refresh" size={14} />
              刷新
            </button>
          </div>
        </div>

        {loading ? (
          <div className="inline-loading">
            <Spinner /> 正在读取通知…
          </div>
        ) : error ? (
          <div className="alert alert-error">
            <div>
              <strong>读取失败</strong>
              <p>{error}</p>
            </div>
          </div>
        ) : notifications.length === 0 ? (
          <EmptyState
            icon="list"
            title="暂无通知"
            description="申诉被受理或驳回后，这里会出现处理结果。"
          />
        ) : (
          <div className="notification-list">
            {notifications.map((item) => (
              <div className={`notification-row ${item.readAt ? "" : "unread"}`} key={item.id}>
                <div>
                  <strong>{item.title || "通知"}</strong>
                  <p>{item.body || "—"}</p>
                  <span className="muted small">{formatTime(item.createdAt)}</span>
                </div>
                {item.readAt ? (
                  <Badge tone="neutral">已读</Badge>
                ) : (
                  <button
                    type="button"
                    className="btn btn-ghost sm"
                    onClick={() => handleMarkRead(item)}
                  >
                    标记已读
                  </button>
                )}
              </div>
            ))}
          </div>
        )}
      </div>

      {!roles?.teacher ? (
        <div className="card">
          <div className="card-head">
            <div>
              <h2>发起申诉</h2>
              <p>如果认为重复标记、逾期判定或记录归属有误，可向项目负责人说明理由。</p>
            </div>
          </div>

          {ownSubmissions.length === 0 ? (
            <EmptyState
              icon="file"
              title="还没有可申诉的记录"
              description="提交留证后，可以在这里选择自己的记录并填写申诉理由。"
            />
          ) : (
            <form className="form-stack" onSubmit={handleCreateAppeal}>
              <Field label="选择提交记录">
                <select
                  className="input select"
                  value={selectedSubmission}
                  onChange={(event) => setSelectedSubmission(event.target.value)}
                  disabled={submitting}
                >
                  <option value="">请选择记录</option>
                  {ownSubmissions.map((item) => (
                    <option key={item.id} value={item.id}>
                      #{item.id} · {item.fileName || "未命名文件"}
                    </option>
                  ))}
                </select>
              </Field>
              <Field label="申诉理由" hint="至少 4 个字；请说明希望项目负责人核查的具体问题">
                <textarea
                  className="input textarea"
                  rows={4}
                  value={reason}
                  onChange={(event) => setReason(event.target.value)}
                  placeholder="例如：该文件为同一作者的早期版本，被误判为重复提交"
                  disabled={submitting}
                />
              </Field>
              <div className="button-row">
                <button type="submit" className="btn btn-primary" disabled={submitting}>
                  {submitting ? (
                    <>
                      <Spinner /> 提交中…
                    </>
                  ) : (
                    <>
                      <Icon name="alert" size={16} />
                      提交申诉
                    </>
                  )}
                </button>
              </div>
            </form>
          )}
        </div>
      ) : null}

      <div className="card">
        <div className="card-head">
          <div>
            <h2>{roles?.teacher ? "申诉处理" : "我的申诉"}</h2>
            <p>{roles?.teacher ? "处理研究者提交的申诉；处理结果会生成通知。" : "查看已提交申诉的处理状态。"}</p>
          </div>
          <span className="muted small">共 {appeals.length} 条</span>
        </div>

        {appeals.length === 0 ? (
          <EmptyState
            icon="alert"
            title={roles?.teacher ? "暂无待处理申诉" : "还没有提交过申诉"}
            description={roles?.teacher ? "研究者提交申诉后会显示在这里。" : "在上方选择记录并填写理由后提交。"}
          />
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>时间</th>
                  <th>提交记录</th>
                  <th>理由</th>
                  <th>状态</th>
                  <th>处理结果</th>
                  {roles?.teacher ? <th /> : null}
                </tr>
              </thead>
              <tbody>
                {appeals.map((item) => {
                  const meta = statusMeta(item.status);
                  return (
                    <tr key={item.id}>
                      <td>{formatTime(item.createdAt)}</td>
                      <td className="mono">
                        {item.chainSubmissionId ? `#${item.chainSubmissionId}` : `#${item.submissionId}`}
                        <div className="muted small">{item.fileName || "—"}</div>
                      </td>
                      <td>{item.reason}</td>
                      <td>
                        <Badge tone={meta.tone}>{meta.label}</Badge>
                      </td>
                      <td>{item.resolution || "—"}</td>
                      {roles?.teacher ? (
                        <td>
                          {item.status === "pending" ? (
                            <button
                              type="button"
                              className="btn btn-soft sm"
                              onClick={() => {
                                setResolving(item);
                                setResolution("");
                              }}
                            >
                              处理
                            </button>
                          ) : (
                            "—"
                          )}
                        </td>
                      ) : null}
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <Modal
        open={Boolean(resolving)}
        title={resolving ? `处理申诉 #${resolving.id}` : "处理申诉"}
        onClose={() => {
          if (!savingResolve) setResolving(null);
        }}
      >
        <div className="form-stack">
          <p className="muted small">{resolving?.reason}</p>
          <Field label="处理说明（可选）">
            <textarea
              className="input textarea"
              rows={4}
              value={resolution}
              onChange={(event) => setResolution(event.target.value)}
              placeholder="例如：已核对草稿历史，撤销重复标记"
              disabled={savingResolve}
            />
          </Field>
          <div className="button-row modal-actions">
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => handleResolve("accepted")}
              disabled={savingResolve}
            >
              {savingResolve ? <Spinner /> : null}
              受理申诉
            </button>
            <button
              type="button"
              className="btn btn-ghost"
              onClick={() => handleResolve("rejected")}
              disabled={savingResolve}
            >
              驳回申诉
            </button>
            <button
              type="button"
              className="btn btn-ghost"
              onClick={() => setResolving(null)}
              disabled={savingResolve}
            >
              取消
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
