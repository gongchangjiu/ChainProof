import { useMemo } from "react";
import Icon from "../components/Icon";
import { Badge, EmptyState, StatCard } from "../components/ui";
import { formatTime, shortAddress, shortHash, timeAgo } from "../lib/format";

export default function Dashboard({ data, wallet, roles, onNavigate, onGoSubmit }) {
  const { stats, assignments, submissions, batches } = data;
  const assignmentTitleMap = useMemo(
    () => new Map(assignments.map((item) => [Number(item.id), item.title])),
    [assignments]
  );
  const recent = useMemo(
    () => [...submissions].sort((a, b) => b.id - a.id).slice(0, 5),
    [submissions]
  );
  const latest = recent[0] || null;

  return (
    <div className="page-stack unified-dashboard">
      <section className="hero">
        <div className="hero-copy">
          <span className="eyebrow">
            <span className="eyebrow-dot" />
            ChainProof · 科研成果可信留证与版本交接
          </span>
          <h1>
            从第一份成果，
            <br />
            到每一次版本交接。
          </h1>
          <p>
            单方成果提交后，由研究者钱包签名登记哈希与区块时间；多人协作修订时，由交付方、接收方与锚定方共同确认版本与签收。
            两条路径共用一个工作台、一套网络配置和同一套证据档案。
          </p>
          <div className="hero-actions">
            <button type="button" className="btn btn-primary btn-lg" onClick={() => onNavigate("submit")}>
              <Icon name="upload" size={18} />
              成果提交
            </button>
            <button type="button" className="btn btn-ghost btn-lg" onClick={() => onNavigate("handover")}>
              <Icon name="file" size={18} />
              版本交接
            </button>
            <button type="button" className="btn btn-ghost btn-lg" onClick={() => onNavigate("verify")}>
              <Icon name="shield" size={18} />
              留证核验
            </button>
          </div>
          <div className="hero-meta">
            <span>
              <Icon name="lock" size={14} /> 原文不写链
            </span>
            <span>
              <Icon name="check" size={14} /> 钱包签名可核验
            </span>
            <span>
              <Icon name="clock" size={14} /> 区块链时间锚定
            </span>
          </div>
        </div>

        <div className="hero-visual">
          <div className="chain-card">
            <div className="chain-card-head">
              <span className="chain-dot" />
              <span>最近单方留证</span>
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
              <span>{latest ? "链上已登记 · 可重新核验" : "等待首条成果留证"}</span>
            </div>
          </div>
          <span className="floating-chip chip-a">SHA-256</span>
          <span className="floating-chip chip-b">EIP-712</span>
          <span className="floating-chip chip-c">Merkle</span>
        </div>
      </section>

      <section className="evidence-paths" aria-label="两条成果证据路径">
        <article className="card evidence-path">
          <div className="evidence-path-top">
            <span className="evidence-path-icon tone-indigo">
              <Icon name="upload" size={21} />
            </span>
            <Badge tone="info">单方留证 · 个人或团队内部成果</Badge>
          </div>
          <h2>成果提交与留证</h2>
          <p>
            提交研究报告、实验数据、图表或论文手稿。浏览器计算 SHA-256，研究者用钱包签署成果声明，合约登记提交者、所属任务与区块时间。
            任何人持有原文件即可重新核验完整性与提交时间。
          </p>
          <div className="evidence-path-actions">
            <button type="button" className="btn btn-primary" onClick={() => onNavigate("submit")}>
              提交成果 <Icon name="external" size={14} />
            </button>
            <button type="button" className="btn btn-ghost" onClick={() => onNavigate("verify")}>
              核验留证
            </button>
          </div>
        </article>

        <article className="card evidence-path">
          <div className="evidence-path-top">
            <span className="evidence-path-icon tone-emerald">
              <Icon name="file" size={21} />
            </span>
            <Badge tone="success">多方确认 · 跨机构协作与版本交付</Badge>
          </div>
          <h2>版本交接与签收</h2>
          <p>
            同一成果从 v1 修订到 v2：交付方分别签署交付声明，接收方核对原文件后签收；平台把两版承诺纳入一个 Merkle 批次登记。
            双方各留 PDF 与 JSON 凭证，可脱离平台后端独立核验版本、签名与登记区块。
          </p>
          <div className="evidence-path-actions">
            <button type="button" className="btn btn-primary" onClick={() => onNavigate("handover")}>
              进入版本交接 <Icon name="external" size={14} />
            </button>
          </div>
        </article>
      </section>

      <section className="stats-grid evidence-stats">
        <StatCard
          label="成果任务"
          value={stats.assignments}
          hint="已创建的留证任务"
          icon="book"
          tone="indigo"
        />
        <StatCard
          label="单方留证记录"
          value={stats.submissions}
          hint="已写入链上的成果提交"
          icon="file"
          tone="cyan"
        />
        <StatCard
          label="Merkle 批次"
          value={batches.length}
          hint="批量锚定的证据根"
          icon="layers"
          tone="violet"
        />
        <StatCard
          label="重复哈希线索"
          value={stats.duplicates}
          hint="待人工核查的相同内容"
          icon="alert"
          tone="amber"
        />
      </section>

      <section className="dashboard-grid">
        <div className="card">
          <div className="card-head">
            <div>
              <h2>最近留证记录</h2>
              <p>最新写入链上的单方成果提交</p>
            </div>
            <button type="button" className="link-btn" onClick={() => onNavigate("records")}>
              查看留证档案 <Icon name="external" size={14} />
            </button>
          </div>

          {recent.length === 0 ? (
            <EmptyState
              icon="file"
              title="还没有成果留证记录"
              description="连接研究者钱包并提交第一份成果，链上登记后会显示在这里。"
              action={
                <button type="button" className="btn btn-primary" onClick={() => onNavigate("submit")}>
                  去提交成果
                </button>
              }
            />
          ) : (
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>文件</th>
                    <th>成果任务</th>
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
                      <td>{assignmentTitleMap.get(Number(item.assignmentId)) || `成果任务 #${item.assignmentId}`}</td>
                      <td className="mono">{shortAddress(item.submitter)}</td>
                      <td title={formatTime(item.timestamp)}>{timeAgo(item.timestamp)}</td>
                      <td>
                        {item.duplicate ? (
                          <Badge tone="danger">重复哈希</Badge>
                        ) : item.late ? (
                          <Badge tone="warning">逾期</Badge>
                        ) : (
                          <Badge tone="success">已留证</Badge>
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
              <h2>留证如何发生</h2>
              <p>同一条可信链路上，两种协作方式</p>
            </div>
          </div>

          <ol className="flow-list">
            <li>
              <span className="flow-index">01</span>
              <div>
                <h3>原件摘要</h3>
                <p>浏览器本地计算 SHA-256；原文可由提交者选择是否归档到后端，始终不写入区块链。</p>
              </div>
            </li>
            <li>
              <span className="flow-index">02</span>
              <div>
                <h3>钱包签署声明</h3>
                <p>单方路径签署成果任务与文件哈希；协作路径分别签署版本交付承诺与接收签收，防止代提交、张冠李戴或重放。</p>
              </div>
            </li>
            <li>
              <span className="flow-index">03</span>
              <div>
                <h3>链上登记与凭证导出</h3>
                <p>单方留证登记哈希与区块时间；版本交接将两版承诺汇入 Merkle 批次，可携带 PDF、凭证和公开合约独立复核。</p>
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
                    ? "当前身份：项目负责人"
                    : roles.student
                      ? "当前身份：研究者"
                      : "当前账户未授权"}
              </strong>
              <p>
                {!wallet
                  ? "连接 MetaMask 后可以提交成果、核验留证或进入版本交接。"
                  : roles.teacher
                    ? "可以创建成果任务、授权研究者并锚定批次；版本交接按对应钱包角色操作。"
                    : roles.student
                      ? "可以提交成果并核验留证；版本交接按交付方、接收方或锚定员配置操作。"
                      : "请联系项目负责人账户在成果任务管理中授权研究者角色，版本交接仅限指定参与钱包。"}
              </p>
            </div>
          </div>

          {roles.student && assignments.some((item) => item.active) ? (
            <button
              type="button"
              className="btn btn-soft full-width"
              onClick={() => onGoSubmit(assignments.find((item) => item.active)?.id)}
            >
              去提交当前成果任务
            </button>
          ) : null}
        </div>
      </section>
    </div>
  );
}
