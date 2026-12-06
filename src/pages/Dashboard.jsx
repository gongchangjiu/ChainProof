import Icon from "../components/Icon";
import { Badge, EmptyState, StatCard } from "../components/ui";
import { formatTime, shortAddress, shortHash, timeAgo } from "../lib/format";

function assignmentTitle(assignments, id) {
  const found = assignments.find((item) => item.id === Number(id));
  return found ? found.title : `作业 #${id}`;
}

export default function Dashboard({ data, wallet, roles, onNavigate, onGoSubmit }) {
  const { stats, assignments, submissions, batches } = data;
  const recent = [...submissions].sort((a, b) => b.id - a.id).slice(0, 5);
  const latest = recent[0] || null;

  return (
    <div className="page-stack">
      <section className="hero">
        <div className="hero-copy">
          <span className="eyebrow">
            <span className="eyebrow-dot" />
            区块链时间戳 · 学术优先权
          </span>
          <h1>
            让每一次提交，
            <br />
            都有不可篡改的时间证据。
          </h1>
          <p>
            文件哈希与区块时间绑定，平台、导师或任何第三方都无法事后修改提交记录或倒签时间。
            文件原文不上链，只留下可验证的证据。
          </p>
          <div className="hero-actions">
            <button type="button" className="btn btn-primary btn-lg" onClick={() => onNavigate("submit")}>
              <Icon name="upload" size={18} />
              提交存证
            </button>
            <button type="button" className="btn btn-ghost btn-lg" onClick={() => onNavigate("verify")}>
              <Icon name="shield" size={18} />
              验证文件
            </button>
          </div>
          <div className="hero-meta">
            <span>
              <Icon name="lock" size={14} /> 原文不上链
            </span>
            <span>
              <Icon name="check" size={14} /> 任何人可验证
            </span>
            <span>
              <Icon name="clock" size={14} /> 区块时间锚定
            </span>
          </div>
        </div>

        <div className="hero-visual">
          <div className="chain-card">
            <div className="chain-card-head">
              <span className="chain-dot" />
              <span>链上存证记录</span>
              <span className="mono chain-block-no">{latest ? `#${latest.id}` : "—"}</span>
            </div>
            <div className="chain-line">
              <span>文件哈希</span>
              <span className="mono">{latest ? shortHash(latest.fileHash) : "尚无记录"}</span>
            </div>
            <div className="chain-line">
              <span>提交者</span>
              <span className="mono">{latest ? shortAddress(latest.submitter) : "—"}</span>
            </div>
            <div className="chain-line">
              <span>区块时间</span>
              <span className="mono">{latest ? formatTime(latest.timestamp) : "—"}</span>
            </div>
            <div className="chain-seal">
              <Icon name="shield" size={16} />
              <span>{latest ? "不可篡改 · 已确认" : "等待首条存证"}</span>
            </div>
          </div>
          <span className="floating-chip chip-a">SHA-256</span>
          <span className="floating-chip chip-b">EIP-712</span>
          <span className="floating-chip chip-c">Merkle</span>
        </div>
      </section>

      <section className="stats-grid">
        <StatCard
          label="作业数量"
          value={stats.assignments}
          hint="教师创建的存证任务"
          icon="book"
          tone="indigo"
        />
        <StatCard
          label="存证记录"
          value={stats.submissions}
          hint="已写入链上的提交"
          icon="file"
          tone="cyan"
        />
        <StatCard
          label="Merkle 批次"
          value={batches.length}
          hint="批量锚定的根"
          icon="layers"
          tone="violet"
        />
        <StatCard
          label="重复哈希"
          value={stats.duplicates}
          hint="需要人工核查的线索"
          icon="alert"
          tone="amber"
        />
      </section>

      <section className="dashboard-grid">
        <div className="card">
          <div className="card-head">
            <div>
              <h2>最近存证</h2>
              <p>最新写入区块的提交记录</p>
            </div>
            <button type="button" className="link-btn" onClick={() => onNavigate("records")}>
              查看全部 <Icon name="external" size={14} />
            </button>
          </div>

          {recent.length === 0 ? (
            <EmptyState
              icon="file"
              title="还没有存证记录"
              description="连接钱包后提交第一份文件，或运行 npm run seed:local 写入演示数据。"
              action={
                <button type="button" className="btn btn-primary" onClick={() => onNavigate("submit")}>
                  去提交
                </button>
              }
            />
          ) : (
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>文件</th>
                    <th>作业</th>
                    <th>提交者</th>
                    <th>时间</th>
                    <th>状态</th>
                  </tr>
                </thead>
                <tbody>
                  {recent.map((item) => (
                    <tr key={item.id} className="clickable" onClick={() => onNavigate("records")}>
                      <td>
                        <div className="file-cell">
                          <span className="file-icon">
                            <Icon name="file" size={15} />
                          </span>
                          <div>
                            <div className="file-name">{item.fileName || "未命名文件"}</div>
                            <div className="mono muted small">{shortHash(item.fileHash)}</div>
                          </div>
                        </div>
                      </td>
                      <td>{assignmentTitle(assignments, item.assignmentId)}</td>
                      <td className="mono">{shortAddress(item.submitter)}</td>
                      <td title={formatTime(item.timestamp)}>{timeAgo(item.timestamp)}</td>
                      <td>
                        {item.duplicate ? (
                          <Badge tone="danger">重复哈希</Badge>
                        ) : item.late ? (
                          <Badge tone="warning">逾期</Badge>
                        ) : (
                          <Badge tone="success">已存证</Badge>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>

        <div className="card flow-card">
          <div className="card-head">
            <div>
              <h2>存证如何发生</h2>
              <p>三步建立可验证的时间证据</p>
            </div>
          </div>

          <ol className="flow-list">
            <li>
              <span className="flow-index">01</span>
              <div>
                <h3>浏览器计算哈希</h3>
                <p>文件在本地计算 SHA-256，原文不上传、不上链。</p>
              </div>
            </li>
            <li>
              <span className="flow-index">02</span>
              <div>
                <h3>钱包签名绑定身份</h3>
                <p>EIP-712 签名覆盖作业、文件哈希与随机数，防止代提交和重放。</p>
              </div>
            </li>
            <li>
              <span className="flow-index">03</span>
              <div>
                <h3>合约写入区块时间</h3>
                <p>哈希与区块时间戳一并固化，第三方可独立核验。</p>
              </div>
            </li>
          </ol>

          <div className="role-strip">
            <div className={`role-orb ${roles.teacher ? "orb-teacher" : roles.student ? "orb-student" : "orb-none"}`}>
              <Icon name={roles.teacher ? "users" : roles.student ? "file" : "wallet"} size={16} />
            </div>
            <div>
              <strong>
                {!wallet
                  ? "钱包未连接"
                  : roles.teacher
                    ? "当前身份：教师"
                    : roles.student
                      ? "当前身份：学生"
                      : "当前账户未授权"}
              </strong>
              <p>
                {!wallet
                  ? "连接 MetaMask 后可以提交与验证。"
                  : roles.teacher
                    ? "可以创建作业、授权学生并锚定批次。"
                    : roles.student
                      ? "可以提交作业并验证自己的存证。"
                      : "请联系教师账户在作业管理中授权学生角色。"}
              </p>
            </div>
          </div>

          {roles.student && assignments.some((item) => item.active) ? (
            <button
              type="button"
              className="btn btn-soft full-width"
              onClick={() => onGoSubmit(assignments.find((item) => item.active)?.id)}
            >
              去提交当前作业
            </button>
          ) : null}
        </div>
      </section>
    </div>
  );
}
