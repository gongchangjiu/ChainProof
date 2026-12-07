import { useEffect, useMemo, useState } from "react";
import Icon from "../components/Icon";
import { Badge, EmptyState, Field, Spinner, StatCard } from "../components/ui";
import {
  exportReportCsv,
  fetchAssignmentStats,
  fetchAssignmentsOnServer,
  fetchStatsOverview,
  fetchStudentStats,
  fetchStudents
} from "../lib/api";

function toIsoStart(dateValue) {
  if (!dateValue) return "";
  const date = new Date(`${dateValue}T00:00:00`);
  return Number.isNaN(date.getTime()) ? "" : date.toISOString();
}

function toIsoEnd(dateValue) {
  if (!dateValue) return "";
  const date = new Date(`${dateValue}T23:59:59.999`);
  return Number.isNaN(date.getTime()) ? "" : date.toISOString();
}

function studentLabel(item) {
  if (item.name && item.studentNo) return `${item.name}（${item.studentNo}）`;
  if (item.name) return item.name;
  if (item.studentNo) return item.studentNo;
  return item.walletAddress;
}

export default function Stats({ wallet, roles, notify }) {
  const [overview, setOverview] = useState(null);
  const [serverAssignments, setServerAssignments] = useState([]);
  const [students, setStudents] = useState([]);
  const [assignmentId, setAssignmentId] = useState("");
  const [studentId, setStudentId] = useState("");
  const [assignmentStats, setAssignmentStats] = useState(null);
  const [studentStats, setStudentStats] = useState(null);
  const [fromDate, setFromDate] = useState("");
  const [toDate, setToDate] = useState("");
  const [loading, setLoading] = useState(false);
  const [detailLoading, setDetailLoading] = useState("");
  const [exporting, setExporting] = useState(false);
  const [error, setError] = useState("");
  const [refreshTick, setRefreshTick] = useState(0);

  useEffect(() => {
    if (!wallet || !roles?.teacher) return undefined;
    let cancelled = false;

    async function load() {
      setLoading(true);
      setError("");
      try {
        const [overviewData, assignmentList, studentPage] = await Promise.all([
          fetchStatsOverview(wallet),
          fetchAssignmentsOnServer(wallet),
          fetchStudents(wallet)
        ]);
        if (cancelled) return;
        setOverview(overviewData);
        setServerAssignments(Array.isArray(assignmentList) ? assignmentList : []);
        setStudents(Array.isArray(studentPage?.items) ? studentPage.items : []);
      } catch (loadError) {
        if (!cancelled) setError(loadError?.message || "读取统计失败");
      } finally {
        if (!cancelled) setLoading(false);
      }
    }

    load();
    return () => {
      cancelled = true;
    };
  }, [wallet, roles?.teacher, refreshTick]);

  useEffect(() => {
    if (!wallet || !roles?.teacher || !assignmentId) {
      setAssignmentStats(null);
      return undefined;
    }
    let cancelled = false;

    async function loadAssignmentStats() {
      setDetailLoading("assignment");
      try {
        const data = await fetchAssignmentStats(wallet, assignmentId);
        if (!cancelled) setAssignmentStats(data);
      } catch (loadError) {
        if (!cancelled) {
          setAssignmentStats(null);
          notify(loadError?.message || "读取作业统计失败", "error");
        }
      } finally {
        if (!cancelled) setDetailLoading("");
      }
    }

    loadAssignmentStats();
    return () => {
      cancelled = true;
    };
  }, [wallet, roles?.teacher, assignmentId, notify]);

  useEffect(() => {
    if (!wallet || !roles?.teacher || !studentId) {
      setStudentStats(null);
      return undefined;
    }
    let cancelled = false;

    async function loadStudentStats() {
      setDetailLoading("student");
      try {
        const data = await fetchStudentStats(wallet, studentId);
        if (!cancelled) setStudentStats(data);
      } catch (loadError) {
        if (!cancelled) {
          setStudentStats(null);
          notify(loadError?.message || "读取学生统计失败", "error");
        }
      } finally {
        if (!cancelled) setDetailLoading("");
      }
    }

    loadStudentStats();
    return () => {
      cancelled = true;
    };
  }, [wallet, roles?.teacher, studentId, notify]);

  const selectedAssignment = useMemo(
    () => serverAssignments.find((item) => String(item.id) === String(assignmentId)),
    [serverAssignments, assignmentId]
  );

  async function handleExport() {
    if (!wallet) {
      notify("请先连接教师钱包", "error");
      return;
    }

    setExporting(true);
    try {
      const { blob, filename } = await exportReportCsv(wallet, {
        chainAssignmentId: selectedAssignment?.chainAssignmentId || "",
        from: toIsoStart(fromDate),
        to: toIsoEnd(toDate)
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

  if (!wallet) {
    return (
      <div className="card">
        <EmptyState
          icon="chart"
          title="连接教师钱包后查看统计"
          description="统计接口需要后端登录；学生可在“个人资料”查看自己的存证数。"
        />
      </div>
    );
  }

  if (!roles?.teacher) {
    return (
      <div className="card">
        <EmptyState
          icon="chart"
          title="统计报表仅对教师开放"
          description="学生可以在个人资料页查看自己的提交、逾期与重复统计。"
        />
      </div>
    );
  }

  return (
    <div className="page-stack">
      <div className="card">
        <div className="card-head">
          <div>
            <h2>统计总览</h2>
            <p>数据来自后端索引表；链上统计来自合约 <code>getStats</code>。</p>
          </div>
          <div className="badge-row">
            <Badge tone="success">教师权限</Badge>
            <button
              type="button"
              className="btn btn-ghost sm"
              onClick={() => setRefreshTick((tick) => tick + 1)}
              disabled={loading}
            >
              {loading ? <Spinner size={14} /> : <Icon name="refresh" size={14} />}
              刷新
            </button>
          </div>
        </div>

        {error ? (
          <div className="alert alert-error">
            <div>
              <strong>读取失败</strong>
              <p>{error}</p>
            </div>
          </div>
        ) : null}

        <section className="stats-grid">
          <StatCard
            label="后端作业数"
            value={overview?.assignments ?? "—"}
            hint="assignments 表"
            icon="book"
            tone="indigo"
          />
          <StatCard
            label="后端存证数"
            value={overview?.submissions ?? "—"}
            hint="submissions 表"
            icon="shield"
            tone="emerald"
          />
          <StatCard
            label="批次数"
            value={overview?.batches ?? "—"}
            hint="batches 表"
            icon="layers"
            tone="cyan"
          />
          <StatCard
            label="重复哈希"
            value={overview?.duplicates ?? "—"}
            hint={
              overview?.chain
                ? `链上 ${overview.chain.submissions ?? 0} 条 / ${overview.chain.batches ?? 0} 批次`
                : "链上统计不可用"
            }
            icon="alert"
            tone="rose"
          />
        </section>
      </div>

      <div className="stats-split">
        <div className="card">
          <div className="card-head">
            <div>
              <h2>按作业统计</h2>
              <p>选择后端已索引的作业，查看提交、逾期与重复。</p>
            </div>
          </div>

          {serverAssignments.length === 0 ? (
            <EmptyState
              icon="book"
              title="暂无已索引作业"
              description="启动后端并等待索引器同步链上作业后，这里会出现可选作业。"
            />
          ) : (
            <>
              <Field label="选择作业">
                <select
                  className="input select"
                  value={assignmentId}
                  onChange={(event) => setAssignmentId(event.target.value)}
                >
                  <option value="">请选择作业</option>
                  {serverAssignments.map((item) => (
                    <option key={item.id} value={item.id}>
                      #{item.chainAssignmentId} · {item.title}
                    </option>
                  ))}
                </select>
              </Field>

              {detailLoading === "assignment" ? (
                <div className="inline-loading">
                  <Spinner /> 正在读取作业统计…
                </div>
              ) : assignmentStats ? (
                <div className="stats-mini">
                  <div>
                    <span>提交</span>
                    <strong>{assignmentStats.submissions ?? 0}</strong>
                  </div>
                  <div>
                    <span>逾期</span>
                    <strong>{assignmentStats.late ?? 0}</strong>
                  </div>
                  <div>
                    <span>重复</span>
                    <strong>{assignmentStats.duplicate ?? 0}</strong>
                  </div>
                </div>
              ) : assignmentId ? (
                <p className="muted small">该作业暂无统计或无提交记录。</p>
              ) : null}
            </>
          )}
        </div>

        <div className="card">
          <div className="card-head">
            <div>
              <h2>按学生统计</h2>
              <p>学生数据来自后端用户表；可查看任意学生的提交情况。</p>
            </div>
          </div>

          {students.length === 0 ? (
            <EmptyState
              icon="users"
              title="暂无学生资料"
              description="学生登录或教师同步名单后，这里会出现可选学生。"
            />
          ) : (
            <>
              <Field label="选择学生">
                <select
                  className="input select"
                  value={studentId}
                  onChange={(event) => setStudentId(event.target.value)}
                >
                  <option value="">请选择学生</option>
                  {students.map((item) => (
                    <option key={item.id} value={item.id}>
                      {studentLabel(item)}
                    </option>
                  ))}
                </select>
              </Field>

              {detailLoading === "student" ? (
                <div className="inline-loading">
                  <Spinner /> 正在读取学生统计…
                </div>
              ) : studentStats ? (
                <>
                  <p className="mono muted small">{studentStats.user?.walletAddress}</p>
                  <div className="stats-mini">
                    <div>
                      <span>提交</span>
                      <strong>{studentStats.submissions ?? 0}</strong>
                    </div>
                    <div>
                      <span>逾期</span>
                      <strong>{studentStats.late ?? 0}</strong>
                    </div>
                    <div>
                      <span>重复</span>
                      <strong>{studentStats.duplicate ?? 0}</strong>
                    </div>
                  </div>
                </>
              ) : studentId ? (
                <p className="muted small">该学生暂无统计或提交记录。</p>
              ) : null}
            </>
          )}
        </div>
      </div>

      <div className="card">
        <div className="card-head">
          <div>
            <h2>导出报表</h2>
            <p>按作业与时间范围导出提交 CSV；时间范围以区块时间为准。</p>
          </div>
        </div>

        <div className="stats-toolbar">
          <Field label="作业筛选" hint="不选则导出全部作业">
            <select
              className="input select"
              value={assignmentId}
              onChange={(event) => setAssignmentId(event.target.value)}
            >
              <option value="">全部作业</option>
              {serverAssignments.map((item) => (
                <option key={item.id} value={item.id}>
                  #{item.chainAssignmentId} · {item.title}
                </option>
              ))}
            </select>
          </Field>
          <Field label="开始日期">
            <input
              type="date"
              className="input"
              value={fromDate}
              onChange={(event) => setFromDate(event.target.value)}
            />
          </Field>
          <Field label="结束日期">
            <input
              type="date"
              className="input"
              value={toDate}
              onChange={(event) => setToDate(event.target.value)}
            />
          </Field>
          <button
            type="button"
            className="btn btn-primary"
            onClick={handleExport}
            disabled={exporting}
          >
            {exporting ? (
              <>
                <Spinner /> 导出中…
              </>
            ) : (
              <>
                <Icon name="download" size={16} />
                导出 CSV
              </>
            )}
          </button>
        </div>
      </div>
    </div>
  );
}
