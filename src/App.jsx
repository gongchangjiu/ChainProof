import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Contract } from "ethers";
import { SetupScreen, Sidebar, Topbar } from "./components/Layout";
import Toast from "./components/Toast";
import Dashboard from "./pages/Dashboard";
import Profile from "./pages/Profile";
import Submit from "./pages/Submit";
import Verify from "./pages/Verify";
import Assignments from "./pages/Assignments";
import Batches from "./pages/Batches";
import Similarity from "./pages/Similarity";
import Records from "./pages/Records";
import Files from "./pages/Files";
import Courses from "./pages/Courses";
import Appeals from "./pages/Appeals";
import Stats from "./pages/Stats";
import AuditLogs from "./pages/AuditLogs";
import Handover from "./pages/Handover";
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
  const [toast, setToast] = useState(null);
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
    setToast({ message, type, id: Date.now() });
  }, []);

  const refresh = useCallback(() => {
    setRefreshTick((tick) => tick + 1);
  }, []);

  useEffect(() => {
    if (!toast) return undefined;
    const timer = setTimeout(() => setToast(null), 5200);
    return () => clearTimeout(timer);
  }, [toast]);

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
  }, [readContract, refreshTick]);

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
  const effectiveRoles =
    rolesFor && accountKey && rolesFor.toLowerCase() === accountKey
      ? roles
      : { teacher: false, student: false };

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
        if (refreshId === walletRefreshId.current && !manualDisconnectRef.current) setWallet(nextWallet);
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
      // 切号瞬间先降权并离开教师页，避免子页面用旧角色发请求。
      setRoles({ teacher: false, student: false });
      setRolesFor("");
      const nextAccount = accounts?.[0]?.toLowerCase();
      setWallet((current) => current?.account.toLowerCase() === nextAccount ? current : null);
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

  async function handleConnect() {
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
  }

  async function handleSwitchChain() {
    try {
      await switchToExpectedChain();
      await refreshWallet(false);
      notify(`已切换到 ${CHAIN_NAME}`, "success");
    } catch (error) {
      notify(error?.message || "切换网络失败", "error");
    }
  }

  function handleTabChange(nextTab) {
    setTab(nextTab);
    window.scrollTo({ top: 0, behavior: "smooth" });
  }

  function handleGoSubmit(assignmentId) {
    if (assignmentId) setSelectedAssignmentId(assignmentId);
    handleTabChange("submit");
  }

  const isHandover = tab === "handover";
  if (!hasDeployment && !isHandover) {
    return <SetupScreen onOpenHandover={() => handleTabChange("handover")} />;
  }

  const wrongNetwork = Boolean(!isHandover && wallet && wallet.chainId !== EXPECTED_CHAIN_ID);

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
          onDisconnect={() => {
            manualDisconnectRef.current = true;
            walletRefreshId.current += 1;
            setWallet(null);
            clearApiToken();
          }}
        />
        <div className={`loading-line ${(!isHandover && data.loading) || connecting ? "active" : ""}`} />

        <main className="page">
          {!isHandover && data.error ? (
            <div className="alert alert-error page-alert">
              <div>
                <strong>无法读取链上数据</strong>
                <p>{data.error}</p>
                <p className="alert-hint">
                  请确认链节点可访问（本地演示：<code>npm run chain</code>）并完成部署（
                  <code>npm run deploy:local</code>）。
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
        </main>
      </div>

      <Toast toast={toast} onClose={() => setToast(null)} />
    </div>
  );
}
