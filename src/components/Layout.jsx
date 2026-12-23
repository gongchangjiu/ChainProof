import { memo } from "react";
import Icon from "./Icon";
import { shortAddress } from "../lib/format";
import { CHAIN_NAME, CONTRACT_ADDRESS, EXPECTED_CHAIN_ID } from "../lib/chain";

export const NAV_GROUPS = [
  {
    id: "workspace",
    label: "工作台",
    items: [
      { id: "dashboard", label: "总览", icon: "grid" },
      { id: "profile", label: "个人资料", icon: "users" }
    ]
  },
  {
    id: "evidence",
    label: "成果证据",
    items: [
      { id: "submit", label: "成果提交", icon: "upload" },
      { id: "verify", label: "留证核验", icon: "shield" },
      { id: "handover", label: "版本交接", icon: "file" }
    ]
  },
  {
    id: "collaboration",
    label: "项目与协作",
    items: [
      { id: "courses", label: "研究项目", icon: "book" },
      { id: "assignments", label: "成果任务", icon: "book" },
      { id: "batches", label: "批次锚定", icon: "layers" },
      { id: "similarity", label: "内容比对", icon: "search" }
    ]
  },
  {
    id: "archives",
    label: "档案与治理",
    items: [
      { id: "records", label: "留证档案", icon: "list" },
      { id: "files", label: "文件归档", icon: "folder" },
      { id: "appeals", label: "异议申诉", icon: "alert" },
      { id: "stats", label: "统计报表", icon: "chart", teacherOnly: true },
      { id: "audit", label: "审计日志", icon: "lock", teacherOnly: true }
    ]
  }
];

export const NAV_ITEMS = NAV_GROUPS.flatMap((group) => group.items);

const PAGE_META = {
  dashboard: { title: "统一工作台", subtitle: "成果留证、版本交接与科研协作证据总览" },
  profile: { title: "个人资料", subtitle: "维护链下姓名、成员编号、邮箱与院系" },
  submit: { title: "成果提交", subtitle: "上传成果原件，签名登记单方时间留证" },
  verify: { title: "留证核验", subtitle: "用原始文件和链上记录复核完整性、提交者与时间" },
  handover: { title: "版本交接", subtitle: "交付方、接收方与锚定方共同确认成果版本与签收" },
  assignments: { title: "成果任务", subtitle: "创建成果任务、设置截止时间并管理研究者权限" },
  batches: { title: "批次锚定", subtitle: "Merkle 批量上链，降低留证成本" },
  similarity: { title: "内容比对", subtitle: "文本相似度线索与留证先后的组合核对" },
  records: { title: "留证档案", subtitle: "浏览、筛选和核验每一条单方留证记录" },
  files: { title: "文件归档", subtitle: "查看、下载和清理后端归档的原文" },
  courses: { title: "研究项目", subtitle: "维护项目编号、名称与研究周期" },
  appeals: { title: "异议申诉", subtitle: "异议处理、处理结果与站内通知" },
  stats: { title: "统计报表", subtitle: "按成果任务、研究者和时间范围查看与导出" },
  audit: { title: "审计日志", subtitle: "登录、授权、批次、上传与导出操作留痕" }
};

export const Sidebar = memo(function Sidebar({ tab, onChange, stats, wallet, roles, wrongNetwork }) {
  return (
    <aside className="sidebar">
      <div className="brand">
        <div className="brand-mark">链</div>
        <div>
          <div className="brand-name">链证</div>
          <div className="brand-sub">ChainProof</div>
        </div>
      </div>

      <nav className="nav" aria-label="主导航">
        {NAV_GROUPS.map((group) => {
          const visible = group.items.filter((item) => !item.teacherOnly || roles?.teacher);
          if (visible.length === 0) return null;
          return (
            <div className="nav-group" key={group.id}>
              <div className="nav-label">{group.label}</div>
              {visible.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  className={`nav-item ${tab === item.id ? "active" : ""}`}
                  aria-current={tab === item.id ? "page" : undefined}
                  onClick={() => onChange(item.id)}
                >
                  <Icon name={item.icon} size={18} />
                  <span>{item.label}</span>
                  {item.id === "records" && stats?.submissions > 0 ? (
                    <span className="nav-count">{stats.submissions}</span>
                  ) : null}
                </button>
              ))}
            </div>
          );
        })}
      </nav>

      <div className="sidebar-foot">
        <div className="network-card">
          <div className="network-row">
            <span
              className={`status-dot ${
                !wallet ? "status-idle" : wrongNetwork ? "status-bad" : "status-ok"
              }`}
            />
            <span>
              {!wallet ? "钱包未连接" : wrongNetwork ? "网络不匹配" : "留证网络已连接"}
            </span>
          </div>
          <div className="network-meta">{CHAIN_NAME} · #{EXPECTED_CHAIN_ID}</div>
          <div className="network-meta mono">成果留证 {shortAddress(CONTRACT_ADDRESS)}</div>
        </div>
        <p className="sidebar-note">原文不上链；链上保存哈希、时间承诺与版本签收凭证。</p>
      </div>
    </aside>
  );
});

export const Topbar = memo(function Topbar({
  tab,
  wallet,
  roles,
  wrongNetwork,
  onConnect,
  onSwitch,
  onDisconnect
}) {
  const meta = PAGE_META[tab] || PAGE_META.dashboard;
  const isHandover = tab === "handover";
  const roleLabel = roles.teacher ? "项目负责人" : roles.student ? "研究者" : "未授权";
  const roleClass = roles.teacher ? "role-teacher" : roles.student ? "role-student" : "role-none";

  return (
    <header className="topbar">
      <div className="topbar-title">
        <h1>{meta.title}</h1>
        <p>{meta.subtitle}</p>
      </div>

      <div className="topbar-actions">
        {wallet && wrongNetwork ? (
          <button type="button" className="btn btn-warn" onClick={onSwitch}>
            <Icon name="refresh" size={16} />
            切换到留证网络
          </button>
        ) : null}

        {!wallet ? (
          <button type="button" className="btn btn-primary" onClick={onConnect}>
            <Icon name="wallet" size={16} />
            连接钱包
          </button>
        ) : (
          <div className="account-chip">
            <span className={`status-dot ${wrongNetwork ? "status-bad" : "status-ok"}`} />
            <span className="mono account-address">{shortAddress(wallet.account)}</span>
            {!isHandover ? <span className={`role-tag ${roleClass}`}>{roleLabel}</span> : null}
            <button
              type="button"
              className="icon-btn"
              title="断开连接"
              aria-label="断开连接"
              onClick={onDisconnect}
            >
              <Icon name="x" size={14} />
            </button>
          </div>
        )}
      </div>
    </header>
  );
});

export function SetupScreen({ onOpenHandover }) {
  return (
    <div className="setup-page">
      <div className="setup-card">
        <div className="setup-brand">
          <div className="brand-mark large">链</div>
          <div>
            <div className="brand-name light">链证 ChainProof</div>
            <div className="brand-sub light">科研成果留证与版本交接平台</div>
          </div>
        </div>

        <h1>本地环境尚未准备完成</h1>
        <p className="setup-lead">
          尚未读取到成果留证合约地址。请在 GoLand 中按顺序运行下列配置，无需先在终端启动命令。
        </p>

        <div className="setup-steps">
          <div className="setup-step">
            <span className="step-index">1</span>
            <div>
              <strong>启动本地链并保持运行</strong>
              <pre>Handover 1 - Chain</pre>
            </div>
          </div>
          <div className="setup-step">
            <span className="step-index">2</span>
            <div>
              <strong>一次部署两套合约、生成配置并构建前端</strong>
              <pre>Handover 2 - Prepare</pre>
            </div>
          </div>
          <div className="setup-step">
            <span className="step-index">3</span>
            <div>
              <strong>启动统一后端后刷新本页</strong>
              <pre>Handover 3 - Backend</pre>
            </div>
          </div>
        </div>

        <p className="setup-note">
          Prepare 会在同一 RPC 部署成果留证与版本交接合约，并写入 <code>src/deployment.json</code>。
          若刚完成准备，请刷新页面；独立核验可再运行 <code>Handover 4 - Verifier</code>。
        </p>
        <div className="button-row">
          <button type="button" className="btn btn-primary" onClick={() => window.location.reload()}>
            刷新页面
          </button>
          <button type="button" className="btn btn-ghost" onClick={onOpenHandover}>
            先进入版本交接
          </button>
        </div>
      </div>
    </div>
  );
}
