import { useEffect, useState } from "react";
import Icon from "../components/Icon";
import { Badge, EmptyState, Field, Spinner } from "../components/ui";
import {
  createCourseOnServer,
  deleteCourseOnServer,
  fetchCourses,
  updateCourseOnServer
} from "../lib/api";

function formatCourseTime(value) {
  if (!value) return "—";
  return new Date(value).toLocaleDateString("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit"
  });
}

export default function Courses({ wallet, roles, notify }) {
  const [courses, setCourses] = useState([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [code, setCode] = useState("");
  const [name, setName] = useState("");
  const [term, setTerm] = useState("");
  const [editingId, setEditingId] = useState(null);
  const [saving, setSaving] = useState(false);
  const [deletingId, setDeletingId] = useState(null);
  const [refreshTick, setRefreshTick] = useState(0);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      if (!wallet) {
        setCourses([]);
        return;
      }

      setLoading(true);
      setError("");
      try {
        const data = await fetchCourses(wallet);
        if (!cancelled) setCourses(Array.isArray(data) ? data : []);
      } catch (loadError) {
        if (!cancelled) setError(loadError?.message || "读取课程失败");
      } finally {
        if (!cancelled) setLoading(false);
      }
    }

    load();
    return () => {
      cancelled = true;
    };
  }, [wallet, refreshTick]);

  function resetForm() {
    setCode("");
    setName("");
    setTerm("");
    setEditingId(null);
  }

  async function handleSubmit(event) {
    event.preventDefault();
    if (!roles?.teacher) {
      notify("只有教师可以维护课程", "error");
      return;
    }
    if (!code.trim() || !name.trim()) {
      notify("课程代码和名称不能为空", "error");
      return;
    }

    setSaving(true);
    try {
      if (editingId) {
        await updateCourseOnServer(wallet, editingId, {
          code: code.trim(),
          name: name.trim(),
          term: term.trim()
        });
        notify("课程已更新", "success");
      } else {
        await createCourseOnServer(wallet, {
          code: code.trim(),
          name: name.trim(),
          term: term.trim()
        });
        notify("课程已创建", "success");
      }
      resetForm();
      setRefreshTick((tick) => tick + 1);
    } catch (saveError) {
      notify(saveError?.message || "保存课程失败", "error");
    } finally {
      setSaving(false);
    }
  }

  function startEdit(course) {
    setEditingId(course.id);
    setCode(course.code || "");
    setName(course.name || "");
    setTerm(course.term || "");
    window.scrollTo({ top: 0, behavior: "smooth" });
  }

  async function handleDelete(course) {
    if (!window.confirm(`确定删除课程“${course.name}”吗？课程下还有作业时会被拒绝。`)) {
      return;
    }

    setDeletingId(course.id);
    try {
      await deleteCourseOnServer(wallet, course.id);
      notify("课程已删除", "success");
      if (editingId === course.id) resetForm();
      setRefreshTick((tick) => tick + 1);
    } catch (deleteError) {
      notify(deleteError?.message || "删除课程失败", "error");
    } finally {
      setDeletingId(null);
    }
  }

  if (!wallet) {
    return (
      <div className="card">
        <EmptyState
          icon="book"
          title="连接钱包后查看课程"
          description="课程列表需要后端登录。教师可以创建、编辑和删除课程，学生只能查看。"
        />
      </div>
    );
  }

  return (
    <div className="page-stack">
      {roles?.teacher ? (
        <div className="card">
          <div className="card-head">
            <div>
              <h2>{editingId ? "编辑课程" : "创建课程"}</h2>
              <p>课程代码唯一；已被作业引用的课程不能删除</p>
            </div>
            <Badge tone="success">教师权限</Badge>
          </div>

          <form className="form-stack" onSubmit={handleSubmit}>
            <Field label="课程代码">
              <input
                className="input"
                value={code}
                onChange={(event) => setCode(event.target.value)}
                placeholder="例如 BC2026"
                disabled={saving}
              />
            </Field>
            <Field label="课程名称">
              <input
                className="input"
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder="例如 区块链技术与应用"
                disabled={saving}
              />
            </Field>
            <Field label="学期（可选）">
              <input
                className="input"
                value={term}
                onChange={(event) => setTerm(event.target.value)}
                placeholder="例如 2026 秋"
                disabled={saving}
              />
            </Field>

            <div className="button-row">
              <button type="submit" className="btn btn-primary" disabled={saving}>
                {saving ? (
                  <>
                    <Spinner /> 正在保存…
                  </>
                ) : (
                  <>
                    <Icon name={editingId ? "check" : "plus"} size={16} />
                    {editingId ? "保存修改" : "创建课程"}
                  </>
                )}
              </button>
              {editingId ? (
                <button type="button" className="btn btn-ghost" onClick={resetForm} disabled={saving}>
                  取消编辑
                </button>
              ) : null}
            </div>
          </form>
        </div>
      ) : (
        <div className="alert alert-info">
          <div>
            <strong>学生只读视图</strong>
            <p>课程由教师创建和维护；学生可以在作业中选择对应课程。</p>
          </div>
        </div>
      )}

      <div className="card">
        <div className="records-summary">
          <span>
            共 <strong>{courses.length}</strong> 门课程
          </span>
          <span className="mono muted">后端 courses</span>
        </div>

        {loading ? (
          <div className="inline-loading">
            <Spinner /> 正在读取课程…
          </div>
        ) : error ? (
          <div className="alert alert-error">
            <div>
              <strong>读取失败</strong>
              <p>{error}</p>
            </div>
          </div>
        ) : courses.length === 0 ? (
          <EmptyState
            icon="book"
            title="还没有课程"
            description={
              roles?.teacher
                ? "在上方表单创建第一门课程。"
                : "教师创建课程后会显示在这里。"
            }
          />
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>代码</th>
                  <th>课程名称</th>
                  <th>学期</th>
                  <th>创建者</th>
                  <th>创建时间</th>
                  {roles?.teacher ? <th /> : null}
                </tr>
              </thead>
              <tbody>
                {courses.map((course) => (
                  <tr key={course.id}>
                    <td className="mono">{course.code}</td>
                    <td>{course.name}</td>
                    <td>{course.term || "—"}</td>
                    <td className="mono">{course.teacherId || "—"}</td>
                    <td>{formatCourseTime(course.createdAt)}</td>
                    {roles?.teacher ? (
                      <td>
                        <div className="button-row">
                          <button
                            type="button"
                            className="btn btn-ghost sm"
                            onClick={() => startEdit(course)}
                            disabled={saving || deletingId === course.id}
                          >
                            编辑
                          </button>
                          <button
                            type="button"
                            className="btn btn-ghost sm danger-text"
                            onClick={() => handleDelete(course)}
                            disabled={saving || deletingId === course.id}
                          >
                            {deletingId === course.id ? <Spinner /> : <Icon name="trash" size={14} />}
                            删除
                          </button>
                        </div>
                      </td>
                    ) : null}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
