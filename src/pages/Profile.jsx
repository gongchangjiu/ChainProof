import { useEffect, useState } from "react";
import Icon from "../components/Icon";
import { Badge, EmptyState, Field, Spinner, StatCard } from "../components/ui";
import {
  fetchMyProfile,
  fetchStudentStats,
  getCachedApiUser,
  updateMyProfile
} from "../lib/api";
import { formatDateTime } from "../lib/format";

const EMPTY_FORM = {
  name: "",
  studentNo: "",
  email: "",
  department: ""
};

function roleLabel(role) {
  if (role === "teacher") return "项目负责人";
  if (role === "admin") return "管理员";
  return "研究者";
}

export default function Profile({ wallet, roles, notify }) {
  const [profile, setProfile] = useState(null);
  const [stats, setStats] = useState(null);
  const [form, setForm] = useState(EMPTY_FORM);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [refreshTick, setRefreshTick] = useState(0);

  useEffect(() => {
    let cancelled = false;

    async function load() {
      if (!wallet) {
        setProfile(null);
        setStats(null);
        return;
      }

      setLoading(true);
      setError("");
      try {
        const cachedUser = getCachedApiUser(wallet);
        let user;
        let statsData = null;

        if (cachedUser?.id) {
          const [profileResult, statsResult] = await Promise.all([
            fetchMyProfile(wallet),
            fetchStudentStats(wallet, cachedUser.id).catch(() => null)
          ]);
          user = profileResult;
          statsData = statsResult;
        } else {
          user = await fetchMyProfile(wallet);
          if (!cancelled && user?.id) {
            statsData = await fetchStudentStats(wallet, user.id).catch(() => null);
          }
        }

        if (cancelled) return;
        setProfile(user);
        setForm({
          name: user?.name || "",
          studentNo: user?.studentNo || "",
          email: user?.email || "",
          department: user?.department || ""
        });
        setStats(statsData);
      } catch (loadError) {
        if (!cancelled) setError(loadError?.message || "读取个人资料失败");
      } finally {
        if (!cancelled) setLoading(false);
      }
    }

    load();
    return () => {
      cancelled = true;
    };
  }, [wallet, refreshTick]);

  function setField(key, value) {
    setForm((current) => ({ ...current, [key]: value }));
  }

  async function handleSubmit(event) {
    event.preventDefault();
    if (!wallet) {
      notify("请先连接钱包", "error");
      return;
    }

    setSaving(true);
    try {
      const payload = {
        email: form.email.trim(),
        department: form.department.trim()
      };
      if (roles?.teacher) {
        payload.name = form.name.trim();
        payload.studentNo = form.studentNo.trim();
      }
      const updated = await updateMyProfile(wallet, payload);
      setProfile(updated);
      setForm({
        name: updated?.name || "",
        studentNo: updated?.studentNo || "",
        email: updated?.email || "",
        department: updated?.department || ""
      });
      notify("个人资料已保存", "success");
    } catch (saveError) {
      notify(saveError?.message || "保存个人资料失败", "error");
    } finally {
      setSaving(false);
    }
  }

  if (!wallet) {
    return (
      <div className="card">
        <EmptyState
          icon="users"
          title="连接钱包后查看个人资料"
          description="个人资料保存在链下数据库；链上仍然只使用钱包地址、哈希和区块时间。"
        />
      </div>
    );
  }

  return (
    <div className="page-stack">
      <div className="card">
        <div className="card-head">
          <div>
            <h2>个人资料</h2>
            <p>姓名、成员编号、邮箱与院系只保存在后端，不上链；链上身份仍以钱包地址为准。</p>
          </div>
          <Badge tone={roles?.teacher ? "success" : "info"}>
            {roles?.teacher ? "项目负责人权限" : "研究者/访客"}
          </Badge>
        </div>

        {loading ? (
          <div className="inline-loading">
            <Spinner /> 正在读取个人资料…
          </div>
        ) : error ? (
          <div className="alert alert-error">
            <div>
              <strong>读取失败</strong>
              <p>{error}</p>
            </div>
            <button
              type="button"
              className="btn btn-ghost"
              onClick={() => setRefreshTick((tick) => tick + 1)}
            >
              重试
            </button>
          </div>
        ) : (
          <>
            <div className="profile-meta">
              <div>
                <span className="muted small">钱包地址</span>
                <code className="mono wrap">{wallet.account}</code>
              </div>
              <div>
                <span className="muted small">后端角色</span>
                <div>
                  <Badge tone={profile?.role === "teacher" || profile?.role === "admin" ? "success" : "info"}>
                    {roleLabel(profile?.role)}
                  </Badge>
                  {profile?.chainAuthorized ? (
                    <Badge tone="success">链上研究者角色</Badge>
                  ) : (
                    <Badge tone="neutral">未获链上研究者角色</Badge>
                  )}
                </div>
              </div>
              <div>
                <span className="muted small">创建时间</span>
                <span>{formatDateTime(profile?.createdAt)}</span>
              </div>
            </div>

            <form className="form-stack" onSubmit={handleSubmit}>
              <Field
                label="姓名"
                hint={roles?.teacher ? "项目负责人可自行维护" : "由项目负责人通过名单维护，研究者不能自行修改"}
              >
                <input
                  className="input"
                  value={form.name}
                  onChange={(event) => setField("name", event.target.value)}
                  placeholder="例如 张三"
                  disabled={saving || !roles?.teacher}
                />
              </Field>
              <Field
                label="成员编号"
                hint={roles?.teacher ? "项目负责人可自行维护" : "由项目负责人通过名单维护"}
              >
                <input
                  className="input"
                  value={form.studentNo}
                  onChange={(event) => setField("studentNo", event.target.value)}
                  placeholder="例如 2026001"
                  disabled={saving || !roles?.teacher}
                />
              </Field>
              <Field label="邮箱">
                <input
                  className="input"
                  value={form.email}
                  onChange={(event) => setField("email", event.target.value)}
                  placeholder="例如 student@example.com"
                  disabled={saving}
                />
              </Field>
              <Field label="院系 / 单位">
                <input
                  className="input"
                  value={form.department}
                  onChange={(event) => setField("department", event.target.value)}
                  placeholder="例如 计算机学院"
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
                      <Icon name="check" size={16} />
                      保存资料
                    </>
                  )}
                </button>
                <button
                  type="button"
                  className="btn btn-ghost"
                  onClick={() =>
                    setForm({
                      name: profile?.name || "",
                      studentNo: profile?.studentNo || "",
                      email: profile?.email || "",
                      department: profile?.department || ""
                    })
                  }
                  disabled={saving}
                >
                  重置
                </button>
              </div>
            </form>
          </>
        )}
      </div>

      {stats ? (
        <section className="stats-grid">
          <StatCard label="我的留证" value={stats.submissions ?? 0} icon="shield" tone="indigo" />
          <StatCard label="逾期提交" value={stats.late ?? 0} icon="clock" tone="amber" />
          <StatCard label="重复哈希" value={stats.duplicate ?? 0} icon="alert" tone="rose" />
        </section>
      ) : null}

      <div className="alert alert-info">
        <div>
          <strong>隐私说明</strong>
          <p>后端只保存你填写的联系资料；文件原文与姓名不会写入区块链。链上记录不可删除，可删除的只有链下资料与归档文件。</p>
        </div>
      </div>
    </div>
  );
}
