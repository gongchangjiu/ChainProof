import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Contract } from "ethers";
import { SetupScreen, Sidebar, Topbar } from "./components/Layout";
import RouteErrorBoundary from "./components/RouteErrorBoundary";
import { ToastHost, pushToast } from "./components/Toast";
import { Spinner } from "./components/ui";
import Dashboard from "./pages/Dashboard";
import { clearApiToken } from "./lib/api";
import {
  CHAIN_NAME,
  CONTRACT_ABI,
  CONTRACT_ADDRESS,
  DEPLOYMENT,
  EXPECTED_CHAIN_ID,
  connectWallet,
  createReadContract,
  createReadProvider,
  hasDeployment,
  normalizeAssignment,
  normalizeBatch,
  normalizeStats,
  normalizeSubmission,
  switchToExpectedChain
} from "./lib/chain";

const Profile = lazy(() => import("./pages/Profile"));
const Submit = lazy(() => import("./pages/Submit"));
const Verify = lazy(() => import("./pages/Verify"));
const Assignments = lazy(() => import("./pages/Assignments"));
const Batches = lazy(() => import("./pages/Batches"));
const Similarity = lazy(() => import("./pages/Similarity"));
const Records = lazy(() => import("./pages/Records"));
const Files = lazy(() => import("./pages/Files"));
const Courses = lazy(() => import("./pages/Courses"));
const Appeals = lazy(() => import("./pages/Appeals"));
const Stats = lazy(() => import("./pages/Stats"));
const AuditLogs = lazy(() => import("./pages/AuditLogs"));
const Handover = lazy(() => import("./pages/Handover"));

const EMPTY_DATA = {
  stats: { assignments: 0, submissions: 0, batches: 0, duplicates: 0 },
  assignments: [],
  submissions: [],
  batches: [],
  chainNow: 0,
  loading: true,
  error: ""
};

const TEACHER_ONLY_TABS = new Set(["stats", "audit"]);

export default function App() {
  const [tab, setTab] = useState("dashboard");
  const [wallet, setWallet] = useState(null);
  const [roles, setRoles] = useState({ teacher: false, student: false });
  const [rolesFor, setRolesFor] = useState("");
  const [data, setData] = useState(EMPTY_DATA);
  const [refreshTick, setRefreshTick] = useState(0);
  const [selectedAssignmentId, setSelectedAssignmentId] = useState(null);
  const [connecting, setConnecting] = useState(false);
  const manualDisconnectRef = useRef(false);
  const walletRefreshId = useRef(0);

  const readProvider = useMemo(() => (hasDeployment ? createReadProvider() : null), []);
  const readContract = useMemo(
    () => (readProvider ? createReadContract(readProvider) : null),
    [readProvider]
  );
  const writeContract = useMemo(() => {
    if (!hasDeployment || !wallet?.signer) return null;
    return new Contract(CONTRACT_ADDRESS, CONTRACT_ABI, wallet.signer);
  }, [wallet]);

  const notify = useCallback((message, type = "success") => {
    pushToast(message, type);
  }, []);

  useEffect(() => {
    const onPreloadError = (event) => {
      event.preventDefault();
      pushToast("检测到前端模块资源已更新或加载失败，请刷新页面后重试。", "error");
    };
    window.addEventListener("vite:preloadError", onPreloadError);
    return () => window.removeEventListener("vite:preloadError", onPreloadError);
  }, []);

  const refresh = useCallback(() => {
    setRefreshTick((tick) => tick + 1);
  }, []);

  useEffect(() => {
    if (!readContract) {
      setData({ ...EMPTY_DATA, loading: false, error: hasDeployment ? "" : "尚未部署合约" });
      return undefined;
    }

    let cancelled = false;

    async function load() {
      setData((previous) => ({ ...previous, loading: true, error: "" }));
      try {
        const [statsRaw, assignmentsRaw, submissionsRaw, batchesRaw, latestBlock] =
          await Promise.all([
            readContract.getStats(),
            readContract.getAssignments(),
            readContract.getAllSubmissions(),
            readContract.getBatches(),
            readProvider.getBlock("latest")
          ]);

        if (cancelled) return;

        setData({
          stats: normalizeStats(statsRaw),
          assignments: Array.from(assignmentsRaw).map(normalizeAssignment),
          submissions: Array.from(submissionsRaw).map(normalizeSubmission).filter(Boolean),
          batches: Array.from(batchesRaw).map(normalizeBatch),
          chainNow: Number(latestBlock?.timestamp) || 0,
          loading: false,
          error: ""
        });
      } catch (error) {
        if (cancelled) return;
        setData({
          ...EMPTY_DATA,
          loading: false,
          error: error?.shortMessage || error?.message || "读取链上数据失败"
        });
      }
    }

    load();
    return () => {
      cancelled = true;
    };
  }, [readContract, readProvider, refreshTick]);

  useEffect(() => {
    if (!readContract || !wallet?.account) {
      setRoles({ teacher: false, student: false });
      setRolesFor("");
      return undefined;
    }

    const account = wallet.account;
    let cancelled = false;

    async function loadRoles() {
      try {
        const teacherRole = DEPLOYMENT.teacherRole || (await readContract.TEACHER_ROLE());
        const studentRole = DEPLOYMENT.studentRole || (await readContract.STUDENT_ROLE());
        const [teacher, student] = await Promise.all([
          readContract.hasRole(teacherRole, wallet.account),
          readContract.hasRole(studentRole, wallet.account)
        ]);
        if (!cancelled) {
          setRoles({ teacher, student });
          setRolesFor(account);
        }
      } catch {
        if (!cancelled) {
          setRoles({ teacher: false, student: false });
          setRolesFor(account);
        }
      }
    }

    loadRoles();
    return () => {
      cancelled = true;
    };
  }, [readContract, wallet?.account, refreshTick]);

  // 角色以地址为键：切号后的第一帧不匹配，立即降为无角色。
  const accountKey = String(wallet?.account || "").toLowerCase();
  const effectiveRoles = useMemo(
    () =>
      rolesFor && accountKey && rolesFor.toLowerCase() === accountKey
        ? roles
        : { teacher: false, student: false },
    [roles, rolesFor, accountKey]
  );

  useEffect(() => {
    if (TEACHER_ONLY_TABS.has(tab) && !effectiveRoles.teacher) {
      setTab("dashboard");
    }
  }, [tab, effectiveRoles.teacher]);

  const refreshWallet = useCallback(
    async (request = false) => {
      const refreshId = ++walletRefreshId.current;
      try {
        const nextWallet = await connectWallet({ request });
        if (refreshId === walletRefreshId.current && !manualDisconnectRef.current) {
          setWallet(nextWallet);
        }
      } catch (error) {
        if (request && refreshId === walletRefreshId.current && !manualDisconnectRef.current) {
          notify(error?.message || "连接钱包失败", "error");
        }
      }
    },
    [notify]
  );

  useEffect(() => {
    if (!window.ethereum) return undefined;

    refreshWallet(false);

    const handleAccounts = (accounts) => {
      if (manualDisconnectRef.current) return;
      // 切号瞬间立即清空旧会话并递增代际守卫，防止在途登录写回新账号（KI-16）。
      clearApiToken();
      setRoles({ teacher: false, student: false });
      setRolesFor("");
      const nextAccount = accounts?.[0]?.toLowerCase();
      setWallet((current) => (current?.account.toLowerCase() === nextAccount ? current : null));
      setTab((current) => (TEACHER_ONLY_TABS.has(current) ? "dashboard" : current));
      refreshWallet(false);
    };
    const handleChain = () => {
      if (!manualDisconnectRef.current) refreshWallet(false);
    };

    window.ethereum.on("accountsChanged", handleAccounts);
    window.ethereum.on("chainChanged", handleChain);

    return () => {
      window.ethereum.removeListener("accountsChanged", handleAccounts);
      window.ethereum.removeListener("chainChanged", handleChain);
    };
  }, [refreshWallet]);

  const handleConnect = useCallback(async () => {
    if (!window.ethereum) {
      notify("未检测到 MetaMask，请先安装浏览器钱包", "error");
      return;
    }
    setConnecting(true);
    manualDisconnectRef.current = false;
    try {
      await refreshWallet(true);
    } finally {
      setConnecting(false);
    }
  }, [notify, refreshWallet]);

  const handleSwitchChain = useCallback(async () => {
    try {
      await switchToExpectedChain();
      await refreshWallet(false);
      notify(`已切换到 ${CHAIN_NAME}`, "success");
    } catch (error) {
      notify(error?.message || "切换网络失败", "error");
    }
  }, [notify, refreshWallet]);

  const handleDisconnect = useCallback(() => {
    manualDisconnectRef.current = true;
    walletRefreshId.current += 1;
    setWallet(null);
    clearApiToken();
  }, []);

  const handleTabChange = useCallback((nextTab) => {
    setTab(nextTab);
    window.scrollTo(0, 0);
  }, []);

  const handleGoSubmit = useCallback(
    (assignmentId) => {
      if (assignmentId) setSelectedAssignmentId(assignmentId);
      handleTabChange("submit");
    },
    [handleTabChange]
  );

  const isHandover = tab === "handover";
  if (!hasDeployment && !isHandover) {
    return <SetupScreen onOpenHandover={() => handleTabChange("handover")} />;
  }

  const wrongNetwork = Boolean(wallet && wallet.chainId !== EXPECTED_CHAIN_ID);

  return (
    <div className="app-shell">
      <Sidebar
        tab={tab}
        onChange={handleTabChange}
        stats={data.stats}
        wallet={wallet}
        roles={effectiveRoles}
        wrongNetwork={wrongNetwork}
      />

      <div className="app-main">
        <Topbar
          tab={tab}
          wallet={wallet}
          roles={effectiveRoles}
          wrongNetwork={wrongNetwork}
          onConnect={handleConnect}
          onSwitch={handleSwitchChain}
          onDisconnect={handleDisconnect}
        />
        <div className={`loading-line ${(!isHandover && data.loading) || connecting ? "active" : ""}`} />

        <main className="page">
          {!isHandover && data.error ? (
            <div className="alert alert-error page-alert">
              <div>
                <strong>无法读取链上数据</strong>
                <p>{data.error}</p>
                <p className="alert-hint">
                  请确认本地链节点可访问；演示环境请在 GoLand 保持 Handover 1 - Chain 运行，
                  并执行一次 Handover 2 - Prepare 部署两套合约、构建前端后再刷新。
                </p>
              </div>
              <button type="button" className="btn btn-ghost" onClick={refresh}>
                重试
              </button>
            </div>
          ) : null}

          {tab === "dashboard" ? (
            <Dashboard
              data={data}
              wallet={wallet}
              roles={effectiveRoles}
              onNavigate={handleTabChange}
              onGoSubmit={handleGoSubmit}
            />
          ) : null}

          <RouteErrorBoundary resetKey={tab}>
            <Suspense
              fallback={
                <div className="card">
                  <div className="inline-loading">
                    <Spinner /> 正在加载页面模块…
                  </div>
                </div>
              }
            >
            {tab === "profile" ? (
              <Profile wallet={wallet} roles={effectiveRoles} notify={notify} />
            ) : null}

            {isHandover ? (
              <Handover
                key={accountKey}
                wallet={wallet}
                onConnect={handleConnect}
                onWalletRefresh={refreshWallet}
                notify={notify}
              />
            ) : null}

            {tab === "submit" ? (
              <Submit
                contract={writeContract}
                readContract={readContract}
                wallet={wallet}
                roles={effectiveRoles}
                assignments={data.assignments}
                submissions={data.submissions}
                chainNow={data.chainNow}
                selectedAssignmentId={selectedAssignmentId}
                onRefresh={refresh}
                notify={notify}
                onConnect={handleConnect}
                onNavigate={handleTabChange}
              />
            ) : null}

            {tab === "verify" ? (
              <Verify
                readContract={readContract}
                assignments={data.assignments}
                submissions={data.submissions}
                notify={notify}
              />
            ) : null}

            {tab === "assignments" ? (
              <Assignments
                contract={writeContract}
                readContract={readContract}
                assignments={data.assignments}
                submissions={data.submissions}
                chainNow={data.chainNow}
                wallet={wallet}
                roles={effectiveRoles}
                notify={notify}
                onRefresh={refresh}
                onGoSubmit={handleGoSubmit}
              />
            ) : null}

            {tab === "courses" ? (
              <Courses wallet={wallet} roles={effectiveRoles} notify={notify} />
            ) : null}

            {tab === "batches" ? (
              <Batches
                contract={writeContract}
                readContract={readContract}
                submissions={data.submissions}
                batches={data.batches}
                wallet={wallet}
                roles={effectiveRoles}
                notify={notify}
                onRefresh={refresh}
              />
            ) : null}

            {tab === "similarity" ? (
              <Similarity readContract={readContract} wallet={wallet} notify={notify} />
            ) : null}

            {tab === "records" ? (
              <Records
                submissions={data.submissions}
                assignments={data.assignments}
                wallet={wallet}
                roles={effectiveRoles}
                notify={notify}
              />
            ) : null}

            {tab === "files" ? (
              <Files wallet={wallet} roles={effectiveRoles} notify={notify} />
            ) : null}

            {tab === "appeals" ? (
              <Appeals
                wallet={wallet}
                roles={effectiveRoles}
                submissions={data.submissions}
                notify={notify}
              />
            ) : null}

            {tab === "stats" ? <Stats wallet={wallet} roles={effectiveRoles} notify={notify} /> : null}

            {tab === "audit" ? <AuditLogs wallet={wallet} roles={effectiveRoles} /> : null}
            </Suspense>
          </RouteErrorBoundary>
        </main>
      </div>

      <ToastHost />
    </div>
  );
}
