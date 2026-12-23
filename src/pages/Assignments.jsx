import { useEffect, useMemo, useState } from "react";
import Icon from "../components/Icon";
import { Badge, EmptyState, Field, Modal, Spinner } from "../components/ui";
import {
  fetchAssignmentsOnServer,
  fetchCourses,
  fetchStudents,
  getApiToken,
  saveStudentProfile,
  updateAssignmentMeta
} from "../lib/api";
import { CHAIN_NAME, DEPLOYMENT, EXPECTED_CHAIN_ID } from "../lib/chain";
import {
  estimateChainNow,
  formatTime,
  isDeadlinePassed,
  safeExternalUrl,
  shortAddress,
  toUnixSeconds
} from "../lib/format";

const ROSTER_KEY = "chainproof_student_roster_v1";

function isValidAddress(value) {
  return /^0x[0-9a-fA-F]{40}$/.test((value || "").trim());
}

function loadRoster() {
  try {
    const raw = localStorage.getItem(ROSTER_KEY);
    const list = raw ? JSON.parse(raw) : [];
    if (!Array.isArray(list)) return [];
    const deduped = new Map();
    for (const item of list) {
      if (item && isValidAddress(item.address)) {
        deduped.set(item.address.toLowerCase(), item);
      }
    }
    return Array.from(deduped.values());
  } catch {
    return [];
  }
}

function saveRoster(list) {
  try {
    localStorage.setItem(ROSTER_KEY, JSON.stringify(list));
    return true;
  } catch {
    return false;
  }
}

function mergeBackendRoster(local, remote) {
  const merged = new Map(
    local.filter((item) => isValidAddress(item.address)).map((item) => [item.address.toLowerCase(), item])
  );

  for (const user of remote) {
    if (!isValidAddress(user.walletAddress)) continue;
    const key = user.walletAddress.toLowerCase();
    const existing = merged.get(key);
    merged.set(key, {
      ...existing,
      address: user.walletAddress,
      name: user.name || existing?.name || "",
      note: user.note || existing?.note || "",
      backendId: user.id
    });
  }

  return Array.from(merged.values());
}

function parseRosterLines(text) {
  const entries = new Map();

  for (const rawLine of text.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;

    const parts = line.split(/[,，\t]+/).map((part) => part.trim()).filter(Boolean);
    if (!parts.length) continue;

    const address = parts[0];
    const name = parts[1] || "";
    const note = parts.slice(2).join(" ");

    if (!isValidAddress(address)) {
      entries.set(`invalid-${entries.size}`, { address, name, note, valid: false });
      continue;
    }

    const key = address.toLowerCase();
    const existing = entries.get(key);
    entries.set(key, {
      address,
      name: name || existing?.name || "",
      note: note || existing?.note || "",
      valid: true
    });
  }

  return Array.from(entries.values());
}

export default function Assignments({
  contract,
  readContract,
  assignments,
  submissions,
  chainNow,
  wallet,
  roles,
  notify,
  onRefresh,
  onGoSubmit
}) {
  const [title, setTitle] = useState("");
  const [course, setCourse] = useState("");
  const [deadline, setDeadline] = useState("");
  const [creating, setCreating] = useState(false);
  const [rosterText, setRosterText] = useState("");
  const [roster, setRoster] = useState(() => loadRoster());
  const [rosterStatus, setRosterStatus] = useState({});
  const [granting, setGranting] = useState(false);
  const [syncingRoster, setSyncingRoster] = useState(false);
  const [loadingRoster, setLoadingRoster] = useState(false);
  const [serverAssignments, setServerAssignments] = useState([]);
  const [courses, setCourses] = useState([]);
  const [metaOpen, setMetaOpen] = useState(false);
  const [metaTarget, setMetaTarget] = useState(null);
  const [metaLocal, setMetaLocal] = useState(null);
  const [metaForm, setMetaForm] = useState({ description: "", metadataUri: "", courseId: "" });
  const [metaLoading, setMetaLoading] = useState(false);
  const [metaSaving, setMetaSaving] = useState(false);
  const [metaError, setMetaError] = useState("");
  const [batchProgress, setBatchProgress] = useState(null);
  const [revokingAddress, setRevokingAddress] = useState("");
  const [error, setError] = useState("");

  const parsedEntries = useMemo(() => parseRosterLines(rosterText), [rosterText]);
  const validEntries = useMemo(() => parsedEntries.filter((item) => item.valid), [parsedEntries]);
  const invalidCount = parsedEntries.length - validEntries.length;

  function ensureExpectedChain() {
    if (!wallet || wallet.chainId !== EXPECTED_CHAIN_ID) {
      notify(`请先切换到 ${CHAIN_NAME}`, "error");
      return false;
    }
    return true;
  }

  const submissionCounts = useMemo(() => {
    const map = new Map();
    for (const item of submissions) {
      map.set(item.assignmentId, (map.get(item.assignmentId) || 0) + 1);
    }
    return map;
  }, [submissions]);

  async function handleCreate(event) {
    event.preventDefault();
    setError("");

    if (!contract) {
      notify("请先连接钱包", "error");
      return;
    }
    if (!roles.teacher) {
      notify("只有项目负责人可以创建成果任务", "error");
      return;
    }
    if (!ensureExpectedChain()) return;
    if (!title.trim() || !course.trim()) {
      setError("请填写成果任务名称和项目名称");
      return;
    }

    const deadlineTs = deadline ? toUnixSeconds(deadline) : 0;
    if (deadline && !deadlineTs) {
      setError("截止时间格式不正确");
      return;
    }
    if (deadlineTs) {
      let latestTimestamp = chainNow;
      try {
        const latestBlock = await readContract?.runner?.getBlock("latest");
        latestTimestamp = Number(latestBlock?.timestamp) || latestTimestamp;
      } catch {
        // 读不到最新区块时退回最近一次刷新的链上时间
      }
      if (deadlineTs <= estimateChainNow(latestTimestamp)) {
        setError("截止时间必须晚于链上当前时间");
        return;
      }
    }

    setCreating(true);
    try {
      const tx = await contract.createAssignment(title.trim(), course.trim(), deadlineTs);
      await tx.wait();
      notify("成果任务已创建", "success");
      setTitle("");
      setCourse("");
      setDeadline("");
      onRefresh();
    } catch (createError) {
      const message =
        createError?.shortMessage || createError?.reason || createError?.message || "创建失败";
      setError(message);
      notify(message, "error");
    } finally {
      setCreating(false);
    }
  }

  async function toggleActive(assignment) {
    if (!contract || !roles.teacher) {
      notify("只有项目负责人可以修改成果任务状态", "error");
      return;
    }
    if (!ensureExpectedChain()) return;
    try {
      const tx = await contract.setAssignmentActive(assignment.id, !assignment.active);
      await tx.wait();
      notify(assignment.active ? "成果任务已关闭" : "成果任务已重新开放", "success");
      onRefresh();
    } catch (toggleError) {
      notify(toggleError?.shortMessage || "操作失败", "error");
    }
  }

  useEffect(() => {
    let cancelled = false;

    async function loadStatuses() {
      if (!readContract || roster.length === 0) {
        if (!cancelled) setRosterStatus({});
        return;
      }

      try {
        const studentRole = DEPLOYMENT.studentRole || (await readContract.STUDENT_ROLE());
        const results = await Promise.all(
          roster.map(async (item) => {
            try {
              const allowed = await readContract.hasRole(studentRole, item.address);
              return [item.address.toLowerCase(), Boolean(allowed)];
            } catch {
              return [item.address.toLowerCase(), null];
            }
          })
        );
        if (!cancelled) setRosterStatus(Object.fromEntries(results));
      } catch {
        if (!cancelled) setRosterStatus({});
      }
    }

    loadStatuses();
    return () => {
      cancelled = true;
    };
  }, [readContract, roster]);

  function applyBackendStudents(items) {
    setRoster((previous) => {
      const merged = mergeBackendRoster(previous, items);
      saveRoster(merged);
      return merged;
    });
  }

  async function syncProfilesToServer(entries) {
    if (!wallet || entries.length === 0) return { saved: 0, failed: 0 };

    setSyncingRoster(true);
    let saved = 0;
    let aborted = false;
    let cursor = 0;
    const concurrency = Math.min(4, entries.length);

    async function worker() {
      while (!aborted) {
        const index = cursor;
        if (index >= entries.length) return;
        cursor += 1;
        const entry = entries[index];
        try {
          await saveStudentProfile(wallet, {
            walletAddress: entry.address,
            name: entry.name || "",
            note: entry.note || ""
          });
          saved += 1;
        } catch {
          // 登录签名被拒绝、401 或后端不可用时立即中止，避免连弹签名框。
          aborted = true;
          return;
        }
      }
    }

    await Promise.all(Array.from({ length: concurrency }, () => worker()));
    setSyncingRoster(false);
    return { saved, failed: aborted ? entries.length - saved : 0 };
  }

  async function handleSyncRoster() {
    if (!wallet || roster.length === 0) {
      notify("当前没有可同步的研究者名单", "error");
      return;
    }

    const result = await syncProfilesToServer(roster);
    if (result.failed > 0) {
      notify(`后端同步完成 ${result.saved}/${roster.length}，失败 ${result.failed} 条`, "error");
    } else {
      notify(`已同步 ${result.saved} 条研究者资料到后端`, "success");
    }
  }

  async function loadBackendRoster() {
    if (!wallet) {
      notify("请先连接项目负责人钱包", "error");
      return;
    }

    setLoadingRoster(true);
    try {
      const data = await fetchStudents(wallet);
      const items = Array.isArray(data?.items) ? data.items : [];
      applyBackendStudents(items);
      notify(`已从后端加载 ${items.length} 条研究者资料`, "success");
    } catch (loadError) {
      notify(loadError?.message || "从后端加载名单失败", "error");
    } finally {
      setLoadingRoster(false);
    }
  }

  useEffect(() => {
    if (!wallet || !roles.teacher || !getApiToken()) return undefined;

    let cancelled = false;
    fetchStudents(wallet)
      .then((data) => {
        if (cancelled) return;
        const items = Array.isArray(data?.items) ? data.items : [];
        if (items.length > 0) applyBackendStudents(items);
      })
      .catch(() => {
        // 后端不可用时继续使用 localStorage 名单
      });

    return () => {
      cancelled = true;
    };
  }, [wallet, roles.teacher]);

  useEffect(() => {
    if (!wallet || !roles.teacher) {
      setServerAssignments([]);
      setCourses([]);
      return undefined;
    }

    let cancelled = false;

    async function loadBackendMeta() {
      // 并发发起，共享 ensureApiLogin 的 single-flight，拒签时只弹一次。
      const [list, courseList] = await Promise.all([
        fetchAssignmentsOnServer(wallet).catch(() => []),
        fetchCourses(wallet).catch(() => [])
      ]);
      if (cancelled) return;
      setServerAssignments(Array.isArray(list) ? list : []);
      setCourses(Array.isArray(courseList) ? courseList : []);
    }

    loadBackendMeta();
    return () => {
      cancelled = true;
    };
  }, [wallet, roles.teacher]);

  function assignmentMeta(chainAssignmentId) {
    return serverAssignments.find(
      (item) => Number(item.chainAssignmentId) === Number(chainAssignmentId)
    );
  }

  async function openMetaEditor(assignment) {
    if (!wallet) {
      notify("请先连接钱包", "error");
      return;
    }
    if (!roles.teacher) {
      notify("只有项目负责人可以补充成果任务信息", "error");
      return;
    }

    setMetaTarget(assignment);
    setMetaOpen(true);
    setMetaError("");
    setMetaLoading(true);
    try {
      const [list, courseList] = await Promise.all([
        fetchAssignmentsOnServer(wallet),
        courses.length > 0 ? Promise.resolve(courses) : fetchCourses(wallet)
      ]);
      const assignmentsList = Array.isArray(list) ? list : [];
      const courseData = Array.isArray(courseList) ? courseList : [];
      setServerAssignments(assignmentsList);
      if (courses.length === 0) setCourses(courseData);

      const local = assignmentsList.find(
        (item) => Number(item.chainAssignmentId) === Number(assignment.id)
      );
      setMetaLocal(local || null);
      if (local) {
        setMetaForm({
          description: local.description || "",
          metadataUri: local.metadataUri || "",
          courseId: local.courseId ? String(local.courseId) : ""
        });
      } else {
        setMetaForm({ description: "", metadataUri: "", courseId: "" });
        setMetaError("后端尚未索引该成果任务。请确认后端已启动，并等待索引器同步后再试。");
      }
    } catch (loadError) {
      setMetaError(loadError?.message || "读取成果任务补充信息失败");
      setMetaLocal(null);
    } finally {
      setMetaLoading(false);
    }
  }

  async function handleSaveMeta(event) {
    event.preventDefault();
    if (!metaLocal) return;

    setMetaSaving(true);
    try {
      const updated = await updateAssignmentMeta(wallet, metaLocal.id, {
        description: metaForm.description,
        metadataUri: metaForm.metadataUri,
        courseId: metaForm.courseId ? Number(metaForm.courseId) : 0
      });
      setServerAssignments((current) =>
        current.map((item) => (item.id === updated.id ? updated : item))
      );
      setMetaLocal(updated);
      notify("成果任务补充信息已保存", "success");
      setMetaOpen(false);
    } catch (saveError) {
      notify(saveError?.message || "保存成果任务补充信息失败", "error");
    } finally {
      setMetaSaving(false);
    }
  }

  async function handleBatchGrant(revoke = false) {
    if (!contract || !roles.teacher) {
      notify("只有项目负责人可以管理研究者权限", "error");
      return;
    }
    if (!ensureExpectedChain()) return;
    if (validEntries.length === 0) {
      notify("请至少输入一个有效的研究者地址", "error");
      return;
    }

    setGranting(true);
    setError("");
    if (invalidCount > 0) {
      setError(`已跳过 ${invalidCount} 行格式不正确的地址`);
    }

    const nextRoster = [...roster];
    const failures = [];
    const grantedEntries = [];
    let success = 0;

    for (let index = 0; index < validEntries.length; index += 1) {
      const entry = validEntries[index];
      setBatchProgress({
        current: index + 1,
        total: validEntries.length,
        action: revoke ? "revoke" : "grant"
      });

      try {
        const tx = revoke
          ? await contract.revokeStudent(entry.address)
          : await contract.grantStudent(entry.address);
        await tx.wait();
        success += 1;
        if (!revoke) grantedEntries.push(entry);

        const existingIndex = nextRoster.findIndex(
          (item) => item.address.toLowerCase() === entry.address.toLowerCase()
        );
        if (revoke) {
          if (existingIndex >= 0) {
            nextRoster[existingIndex] = {
              ...nextRoster[existingIndex],
              revokedAt: new Date().toISOString()
            };
          }
        } else {
          const record = {
            address: entry.address,
            name: entry.name,
            note: entry.note,
            addedAt: new Date().toISOString()
          };
          if (existingIndex >= 0) {
            nextRoster[existingIndex] = { ...nextRoster[existingIndex], ...record };
          } else {
            nextRoster.push(record);
          }
        }

        setRosterStatus((current) => ({
          ...current,
          [entry.address.toLowerCase()]: !revoke
        }));
      } catch (grantError) {
        const message =
          grantError?.shortMessage || grantError?.reason || grantError?.message || "交易失败";
        failures.push({ address: entry.address, message });
        if (grantError?.code === "ACTION_REJECTED" || grantError?.code === 4001) {
          break;
        }
      }
    }

    let profileSync = null;
    if (!revoke && grantedEntries.length > 0) {
      profileSync = await syncProfilesToServer(grantedEntries);
    }

    setRoster(nextRoster);
    const rosterSaved = saveRoster(nextRoster);
    setGranting(false);
    setBatchProgress(null);

    if (!revoke) {
      setRosterText("");
    }

    if (failures.length > 0) {
      setError(
        `${revoke ? "撤销" : "授权"}完成 ${success}/${validEntries.length}；失败：${failures
          .map((item) => `${shortAddress(item.address)} ${item.message}`)
          .join("；")}`
      );
      notify(`批量${revoke ? "撤销" : "授权"}部分失败`, "error");
    } else if (profileSync && profileSync.failed > 0) {
      notify(
        `链上授权完成 ${success}/${validEntries.length}，但 ${profileSync.failed} 条研究者资料未能同步到后端`,
        "error"
      );
    } else if (!rosterSaved) {
      notify("链上操作已完成，但研究者名单未能写入浏览器本地存储（可能空间不足）", "error");
    } else {
      notify(
        `批量${revoke ? "撤销" : "授权"}完成：${success}/${validEntries.length}${
          profileSync ? `，已同步 ${profileSync.saved} 条资料到后端` : ""
        }`,
        "success"
      );
    }

    onRefresh();
  }

  async function handleToggleOne(item, revoke) {
    if (!contract || !roles.teacher) {
      notify("只有项目负责人可以管理研究者权限", "error");
      return;
    }
    if (!ensureExpectedChain()) return;

    setRevokingAddress(item.address);
    setError("");
    try {
      const tx = revoke
        ? await contract.revokeStudent(item.address)
        : await contract.grantStudent(item.address);
      await tx.wait();
      setRosterStatus((current) => ({
        ...current,
        [item.address.toLowerCase()]: !revoke
      }));

      let profileSyncFailed = false;
      if (!revoke) {
        try {
          await saveStudentProfile(wallet, {
            walletAddress: item.address,
            name: item.name || "",
            note: item.note || ""
          });
        } catch {
          profileSyncFailed = true;
        }
      }

      notify(
        revoke
          ? "已撤销研究者角色"
          : profileSyncFailed
            ? "链上已授权，但研究者资料未同步到后端"
            : "已授权研究者角色并同步资料",
        profileSyncFailed ? "error" : "success"
      );
      onRefresh();
    } catch (toggleError) {
      notify(toggleError?.shortMessage || "操作失败", "error");
    } finally {
      setRevokingAddress("");
    }
  }

  return (
    <div className="page-stack">
      {!roles.teacher ? (
        <div className="alert alert-info">
          <div>
            <strong>{wallet ? "当前账户是研究者视图" : "钱包未连接"}</strong>
            <p>
              研究者可以查看成果任务并提交留证；创建成果任务、授权研究者和关闭成果任务需要项目负责人账户。
            </p>
          </div>
          {wallet ? <Badge tone={roles.student ? "success" : "warning"}>{roles.student ? "研究者" : "未授权"}</Badge> : null}
        </div>
      ) : null}

      <div className="assignments-top">
        <div className="card">
          <div className="card-head">
            <div>
              <h2>创建成果任务</h2>
              <p>设置研究项目、截止时间，研究者提交时自动判定逾期</p>
            </div>
            <Badge tone={roles.teacher ? "success" : "neutral"}>
              {roles.teacher ? "项目负责人权限" : "只读"}
            </Badge>
          </div>

          <form onSubmit={handleCreate} className="form-stack">
            <Field label="成果任务名称">
              <input
                className="input"
                value={title}
                onChange={(event) => setTitle(event.target.value)}
                placeholder="例如：区块链技术与应用 · 期末大成果任务"
                disabled={!roles.teacher}
              />
            </Field>
            <Field label="项目名称">
              <input
                className="input"
                value={course}
                onChange={(event) => setCourse(event.target.value)}
                placeholder="例如：区块链技术与应用"
                disabled={!roles.teacher}
              />
            </Field>
            <Field label="截止时间（可选）" hint="留空表示长期有效；超过截止时间仍可提交，但会标记为逾期">
              <input
                type="datetime-local"
                className="input"
                value={deadline}
                onChange={(event) => setDeadline(event.target.value)}
                disabled={!roles.teacher}
              />
            </Field>

            {error ? <p className="form-error">{error}</p> : null}

            <button
              type="submit"
              className="btn btn-primary full-width"
              disabled={!roles.teacher || creating}
            >
              {creating ? (
                <>
                  <Spinner /> 正在创建…
                </>
              ) : (
                <>
                  <Icon name="plus" size={16} />
                  创建成果任务
                </>
              )}
            </button>
          </form>
        </div>

        <div className="card">
          <div className="card-head">
            <div>
              <h2>研究者权限</h2>
              <p>只有被授权的地址可以提交留证</p>
            </div>
            <Icon name="users" size={20} />
          </div>

          <Field
            label="批量研究者名单"
            hint="每行一个：钱包地址,姓名,备注；姓名和备注可省略"
          >
            <textarea
              className="input textarea mono"
              rows={5}
              value={rosterText}
              onChange={(event) => setRosterText(event.target.value)}
              placeholder={
                "0x70997970C51812dc3A010C7d01b50e0d17dc79C8,张三,2023001\n0x3C44CdDdB6a900fa2b585dd299e03d12FA4293BC,李四,2023002"
              }
              disabled={!roles.teacher || granting}
            />
          </Field>

          <div className="button-row">
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => handleBatchGrant(false)}
              disabled={!roles.teacher || granting || validEntries.length === 0}
            >
              {granting && batchProgress?.action === "grant" ? (
                <>
                  <Spinner /> {batchProgress.current}/{batchProgress.total}
                </>
              ) : (
                <>
                  <Icon name="check" size={16} />
                  批量授权（{validEntries.length}）
                </>
              )}
            </button>
            <button
              type="button"
              className="btn btn-ghost"
              onClick={() => handleBatchGrant(true)}
              disabled={!roles.teacher || granting || validEntries.length === 0}
            >
              {granting && batchProgress?.action === "revoke" ? (
                <>
                  <Spinner /> {batchProgress.current}/{batchProgress.total}
                </>
              ) : (
                "批量撤销"
              )}
            </button>
          </div>

          <div className="button-row">
            <button
              type="button"
              className="btn btn-soft"
              onClick={handleSyncRoster}
              disabled={!roles.teacher || syncingRoster || roster.length === 0}
            >
              {syncingRoster ? <Spinner /> : <Icon name="upload" size={15} />}
              同步名单到后端
            </button>
            <button
              type="button"
              className="btn btn-ghost"
              onClick={loadBackendRoster}
              disabled={!roles.teacher || loadingRoster}
            >
              {loadingRoster ? <Spinner /> : <Icon name="download" size={15} />}
              从后端加载
            </button>
          </div>

          {invalidCount > 0 ? (
            <p className="form-error">有 {invalidCount} 行地址格式不正确，将被跳过。</p>
          ) : null}
          {batchProgress ? (
            <p className="muted small">
              正在处理 {batchProgress.current}/{batchProgress.total}，每个地址需要在 MetaMask 确认一次。
            </p>
          ) : null}

          <div className="roster-list">
            <div className="roster-list-head">
              <strong>已登记研究者</strong>
              <span className="muted small">{roster.length} 人</span>
            </div>
            {roster.length === 0 ? (
              <p className="muted small">批量授权后，姓名和备注会同步到后端，并在当前浏览器保留副本。</p>
            ) : (
              roster.map((item) => {
                const active = rosterStatus[item.address.toLowerCase()];
                return (
                  <div className="roster-row" key={item.address}>
                    <div className="roster-person">
                      <div>
                        <strong>{item.name || "未命名研究者"}</strong>
                        <span className="mono muted small">{shortAddress(item.address)}</span>
                      </div>
                      {item.note ? <span className="roster-note">{item.note}</span> : null}
                    </div>
                    <div className="roster-actions">
                      <Badge
                        tone={active === true ? "success" : active === false ? "neutral" : "warning"}
                      >
                        {active === true ? "已授权" : active === false ? "未授权" : "查询中"}
                      </Badge>
                      <button
                        type="button"
                        className="btn btn-ghost sm"
                        disabled={!roles.teacher || revokingAddress === item.address}
                        onClick={() => handleToggleOne(item, active === true)}
                      >
                        {revokingAddress === item.address ? (
                          <Spinner />
                        ) : active === true ? (
                          "撤销"
                        ) : (
                          "授权"
                        )}
                      </button>
                    </div>
                  </div>
                );
              })
            )}
          </div>

          <div className="permission-note">
            <Icon name="lock" size={15} />
            <p>
              姓名和备注会同步到后端 users 表，并在当前浏览器保留副本；两者都不上链。每个地址的授权/撤销仍需一次 MetaMask 交易。
            </p>
          </div>
        </div>
      </div>

      <div className="section-head">
        <div>
          <h2>成果任务列表</h2>
          <p>共 {assignments.length} 个成果任务</p>
        </div>
      </div>

      {assignments.length === 0 ? (
        <div className="card">
          <EmptyState
            icon="book"
            title="还没有成果任务"
            description="项目负责人账户在上方创建第一个成果任务后，研究者就可以提交留证。"
          />
        </div>
      ) : (
        <div className="assignment-cards">
          {assignments
            .slice()
            .sort((a, b) => b.id - a.id)
            .map((assignment) => {
              const count = submissionCounts.get(assignment.id) || 0;
              const expired = isDeadlinePassed(assignment.deadline, estimateChainNow(chainNow));
              const meta = assignmentMeta(assignment.id);

              return (
                <div className={`assignment-card ${!assignment.active ? "closed" : ""}`} key={assignment.id}>
                  <div className="assignment-card-top">
                    <span className="assignment-id">#{assignment.id}</span>
                    <div className="badge-row">
                      {!assignment.active ? (
                        <Badge tone="neutral">已关闭</Badge>
                      ) : expired ? (
                        <Badge tone="warning">已截止</Badge>
                      ) : (
                        <Badge tone="success">进行中</Badge>
                      )}
                    </div>
                  </div>

                  <h3>{assignment.title}</h3>
                  <p className="assignment-course">{assignment.course}</p>

                  {meta?.description ? (
                    <p className="assignment-desc">{meta.description}</p>
                  ) : null}
                  {meta?.metadataUri && safeExternalUrl(meta.metadataUri) ? (
                    <a
                      className="assignment-attachment"
                      href={safeExternalUrl(meta.metadataUri)}
                      target="_blank"
                      rel="noreferrer"
                    >
                      <Icon name="link" size={13} />
                      附件 / 参考链接
                    </a>
                  ) : null}

                  <div className="assignment-meta">
                    <span>
                      <Icon name="clock" size={14} />
                      {assignment.deadline ? formatTime(assignment.deadline) : "长期有效"}
                    </span>
                    <span>
                      <Icon name="file" size={14} />
                      {count} 条留证
                    </span>
                    <span>
                      <Icon name="users" size={14} />
                      {shortAddress(assignment.creator)}
                    </span>
                  </div>

                  <div className="assignment-actions">
                    <button
                      type="button"
                      className="btn btn-soft sm"
                      onClick={() => onGoSubmit(assignment.id)}
                      disabled={!assignment.active}
                    >
                      去提交
                    </button>
                    {roles.teacher ? (
                      <button
                        type="button"
                        className="btn btn-ghost sm"
                        onClick={() => toggleActive(assignment)}
                      >
                        {assignment.active ? "关闭成果任务" : "重新开放"}
                      </button>
                    ) : null}
                    {roles.teacher ? (
                      <button
                        type="button"
                        className="btn btn-ghost sm"
                        onClick={() => openMetaEditor(assignment)}
                      >
                        补充信息
                      </button>
                    ) : null}
                  </div>
                </div>
              );
            })}
        </div>
      )}

      <Modal
        open={metaOpen}
        title={`补充成果任务信息${metaTarget ? ` #${metaTarget.id}` : ""}`}
        onClose={() => {
          if (!metaSaving) setMetaOpen(false);
        }}
      >
        {metaLoading ? (
          <div className="inline-loading">
            <Spinner /> 正在读取后端成果任务信息…
          </div>
        ) : (
          <form className="form-stack" onSubmit={handleSaveMeta}>
            {metaError ? (
              <div className="alert alert-error">
                <div>
                  <strong>无法编辑</strong>
                  <p>{metaError}</p>
                </div>
              </div>
            ) : null}

            <Field label="所属项目" hint="研究项目来自“研究项目”；仅链下关联，不改变链上成果任务字段">
              <select
                className="input select"
                value={metaForm.courseId}
                onChange={(event) =>
                  setMetaForm((current) => ({ ...current, courseId: event.target.value }))
                }
                disabled={!metaLocal || metaSaving}
              >
                <option value="">不所属项目</option>
                {courses.map((course) => (
                  <option key={course.id} value={course.id}>
                    {course.code} · {course.name}
                    {course.term ? `（${course.term}）` : ""}
                  </option>
                ))}
              </select>
            </Field>

            <Field label="成果任务描述">
              <textarea
                className="input textarea"
                rows={4}
                value={metaForm.description}
                onChange={(event) =>
                  setMetaForm((current) => ({ ...current, description: event.target.value }))
                }
                placeholder="例如：实现一个包含哈希留证与 Merkle 批次的 DApp"
                disabled={!metaLocal || metaSaving}
              />
            </Field>

            <Field label="附件 / 参考链接" hint="可填写云库、项目主页或附件下载地址；不上链">
              <input
                className="input"
                value={metaForm.metadataUri}
                onChange={(event) =>
                  setMetaForm((current) => ({ ...current, metadataUri: event.target.value }))
                }
                placeholder="https://..."
                disabled={!metaLocal || metaSaving}
              />
            </Field>

            <div className="button-row modal-actions">
              <button
                type="submit"
                className="btn btn-primary"
                disabled={!metaLocal || metaSaving}
              >
                {metaSaving ? (
                  <>
                    <Spinner /> 保存中…
                  </>
                ) : (
                  "保存补充信息"
                )}
              </button>
              <button
                type="button"
                className="btn btn-ghost"
                onClick={() => setMetaOpen(false)}
                disabled={metaSaving}
              >
                取消
              </button>
            </div>
          </form>
        )}
      </Modal>
    </div>
  );
}
