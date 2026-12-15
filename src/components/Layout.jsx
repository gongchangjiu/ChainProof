import Icon from "./Icon";
import { shortAddress } from "../lib/format";
import { CHAIN_NAME, CONTRACT_ADDRESS, EXPECTED_CHAIN_ID } from "../lib/chain";

export const NAV_ITEMS = [
  { id: "dashboard", label: "总览", icon: "grid" },
  { id: "profile", label: "个人资料", icon: "users" },
  { id: "submit", label: "提交存证", icon: "upload" },
  { id: "handover", label: "交付签收", icon: "file" },
  { id: "verify", label: "验证存证", icon: "shield" },
  { id: "assignments", label: "作业管理", icon: "book" },
  { id: "courses", label: "课程管理", icon: "book" },
  { id: "batches", label: "批次锚定", icon: "layers" },
  { id: "similarity", label: "相似度核查", icon: "search" },
  { id: "records", label: "全部记录", icon: "list" },
  { id: "files", label: "文件归档", icon: "folder" },
  { id: "appeals", label: "申诉通知", icon: "alert" },
  { id: "stats", label: "统计报表", icon: "chart", teacherOnly: true },
  { id: "audit", label: "审计日志", icon: "lock", teacherOnly: true }
];

const PAGE_META = {
  dashboard: { title: "工作台总览", subtitle: "作业与科研成果的链上时间证据" },
  profile: { title: "个人资料", subtitle: "维护链下姓名、学号、邮箱与院系" },
  submit: { title: "提交存证", subtitle: "计算哈希、签名并写入区块时间戳" },
  handover: { title: "交付签收", subtitle: "交付 PDF、核对原件并导出链上凭证" },
  verify: { title: "验证存证", subtitle: "用原始文件核对链上哈希与提交时间" },
  assignments: { title: "作业管理", subtitle: "创建作业、设置截止时间与学生权限" },
  batches: { title: "批次锚定", subtitle: "Merkle 批量上链，降低存证成本" },
  similarity: { title: "相似度核查", subtitle: "内容相似度与链上先后的组合线索" },
  records: { title: "全部存证记录", subtitle: "浏览、筛选和核验每一条提交" },
  files: { title: "文件归档", subtitle: "查看、下载和清理后端归档的原文" },
  courses: { title: "课程管理", subtitle: "维护课程代码、名称与学期" },
  appeals: { title: "申诉与通知", subtitle: "申诉处理、处理结果与站内通知" },
  stats: { title: "统计报表", subtitle: "按作业、学生和时间范围查看与导出" },
  audit: { title: "审计日志", subtitle: "登录、授权、批次、上传与导出操作留痕" }
};

export function Sidebar({ tab, onChange, stats, wallet, roles, wrongNetwork }) {
  const isHandover = tab === "handover";
  return (
    <aside className="sidebar">
      <div className="brand">
        <div className="brand-mark">链</div>
        <div>
          <div className="brand-name">链证</div>
          <div className="brand-sub">ChainProof</div>
        </div>
      </div>

      <div className="nav-label">工作台</div>
      <nav className="nav">
        {NAV_ITEMS.filter((item) => !item.teacherOnly || roles?.teacher).map((item) => (
          <button
            key={item.id}
            type="button"
            className={`nav-item ${tab === item.id ? "active" : ""}`}
            onClick={() => onChange(item.id)}
          >
            <Icon name={item.icon} size={18} />
            <span>{item.label}</span>
            {item.id === "records" && stats?.submissions > 0 ? (
              <span className="nav-count">{stats.submissions}</span>
            ) : null}
          </button>
        ))}
      </nav>

      <div className="sidebar-foot">
        <div className="network-card">
          <div className="network-row">
            <span
              className={`status-dot ${
                isHandover || !wallet ? "status-idle" : wrongNetwork ? "status-bad" : "status-ok"
              }`}
            />
            <span>
              {wallet
                ? isHandover
                  ? "钱包已连接"
                  : wrongNetwork
                    ? "网络不匹配"
                    : "存证链已连接"
                : "钱包未连接"}
            </span>
          </div>
          {!isHandover ? (
            <>
              <div className="network-meta">{CHAIN_NAME} · #{EXPECTED_CHAIN_ID}</div>
              <div className="network-meta mono">{shortAddress(CONTRACT_ADDRESS)}</div>
            </>
          ) : null}
        </div>
        <p className="sidebar-note">文件只计算 SHA-256 哈希，原文不上链存储。</p>
      </div>
    </aside>
  );
}

export function Topbar({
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

  const roleLabel = roles.teacher ? "教师" : roles.student ? "学生" : "未授权";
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
            切换到存证链
          </button>
        ) : null}

        {!wallet ? (
          <button type="button" className="btn btn-primary" onClick={onConnect}>
            <Icon name="wallet" size={16} />
            连接钱包
          </button>
        ) : (
          <div className="account-chip">
            <span className={`status-dot ${isHandover ? "status-idle" : wrongNetwork ? "status-bad" : "status-ok"}`} />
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
}

export function SetupScreen({ onOpenHandover }) {
  return (
    <div className="setup-page">
      <div className="setup-card">
        <div className="setup-brand">
          <div className="brand-mark large">链</div>
          <div>
            <div className="brand-name light">链证 ChainProof</div>
            <div className="brand-sub light">作业与科研成果优先权存证</div>
          </div>
        </div>

        <h1>合约尚未部署</h1>
        <p className="setup-lead">
          前端还没有读取到合约地址。请在项目根目录依次执行下面的命令，然后刷新页面。
        </p>

        <div className="setup-steps">
          <div className="setup-step">
            <span className="step-index">1</span>
            <div>
              <strong>启动区块链节点</strong>
              <pre>npm run chain</pre>
            </div>
          </div>
          <div className="setup-step">
            <span className="step-index">2</span>
            <div>
              <strong>另开终端部署合约</strong>
              <pre>npm run deploy:local</pre>
            </div>
          </div>
          <div className="setup-step">
            <span className="step-index">3</span>
            <div>
              <strong>可选：写入演示数据</strong>
              <pre>npm run seed:local</pre>
            </div>
          </div>
        </div>

        <p className="setup-note">
          部署脚本会把合约地址和 ABI 写入 <code>src/deployment.json</code>，刷新后即可使用。
        </p>
        <button type="button" className="btn btn-primary" onClick={onOpenHandover}>
          进入交付签收
        </button>
      </div>
    </div>
  );
}
