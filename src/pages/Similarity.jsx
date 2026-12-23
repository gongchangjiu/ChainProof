import { useRef, useState } from "react";
import Icon from "../components/Icon";
import { Badge, CopyButton, Spinner } from "../components/ui";
import { compareSimilarityOnServer, deleteServerFile, uploadFileToServer } from "../lib/api";
import { normalizeSubmission } from "../lib/chain";
import { formatBytes, formatTime, shortAddress, shortHash } from "../lib/format";
import { sha256File } from "../lib/hash";
import { compareTextFiles, isTextFile } from "../lib/similarity";

// 与 lib/similarity.js 的 TEXT_EXTENSIONS 保持一致，让文件选择器先拦掉 PDF/Word。
const TEXT_ACCEPT =
  ".txt,.md,.markdown,.csv,.json,.js,.jsx,.ts,.tsx,.py,.java,.c,.cpp,.h,.hpp,.html,.css,.scss,.sol,.sql,.xml,.yml,.yaml,.log,.tex";

function verdictFor(score) {
  if (score >= 90) return { label: "高度重合", tone: "danger", text: "两份文本几乎一致，建议优先人工核查。" };
  if (score >= 60) return { label: "明显重合", tone: "warning", text: "两份文本存在较大范围的重合内容。" };
  if (score >= 30) return { label: "部分重合", tone: "info", text: "两份文本存在一定重合，可能需要结合上下文判断。" };
  return { label: "重合度较低", tone: "success", text: "从字符片段看，两份文本的重合度较低。" };
}

function mapServerRecord(record) {
  if (!record) return null;
  const timestamp = record.blockTime
    ? Math.floor(new Date(record.blockTime).getTime() / 1000)
    : 0;
  return {
    id: Number(record.chainSubmissionId || record.id || 0),
    timestamp,
    submitter: record.submitter || "",
    fileHash: record.fileHash || ""
  };
}

export default function Similarity({ readContract, wallet, notify }) {
  const [fileA, setFileA] = useState(null);
  const [fileB, setFileB] = useState(null);
  const [hashA, setHashA] = useState("");
  const [hashB, setHashB] = useState("");
  const [comparing, setComparing] = useState(false);
  const [useServer, setUseServer] = useState(false);
  const [result, setResult] = useState(null);
  const [error, setError] = useState("");
  const hashRequestsRef = useRef({ A: 0, B: 0 });
  const hashPromisesRef = useRef({ A: null, B: null });

  async function selectFile(side, file) {
    if (!file || comparing) return;

    const requestId = hashRequestsRef.current[side] + 1;
    hashRequestsRef.current[side] = requestId;
    hashPromisesRef.current[side] = null;

    setError("");
    setResult(null);

    if (!isTextFile(file)) {
      if (side === "A") {
        setFileA(null);
        setHashA("");
      } else {
        setFileB(null);
        setHashB("");
      }
      setError("演示版相似度算法只支持文本类文件（txt、md、csv、代码等）。PDF/Word 请先转为文本。");
      return;
    }

    if (side === "A") {
      setFileA(file);
      setHashA("");
    } else {
      setFileB(file);
      setHashB("");
    }

    const hashTask = sha256File(file);
    hashPromisesRef.current[side] = hashTask;
    try {
      const digest = await hashTask;
      if (requestId !== hashRequestsRef.current[side]) return;
      if (side === "A") {
        setHashA(digest);
      } else {
        setHashB(digest);
      }
    } catch (hashError) {
      if (hashPromisesRef.current[side] === hashTask) {
        hashPromisesRef.current[side] = null;
      }
      if (requestId === hashRequestsRef.current[side]) {
        setError(hashError?.message || "计算文件哈希失败");
      }
    }
  }

  async function handleCompare() {
    setError("");

    if (!fileA || !fileB) {
      notify("请先选择两份文件", "error");
      return;
    }
    if (!isTextFile(fileA) || !isTextFile(fileB)) {
      setError("演示版相似度算法只支持文本类文件（txt、md、csv、代码等）。PDF/Word 请先转为文本。");
      return;
    }

    if (useServer && !wallet) {
      setError("服务端内容比对要求先连接钱包并登录后端");
      return;
    }

    setComparing(true);
    try {
      // 复用已计算或正在计算中的哈希任务，避免重复读取大文件算 SHA-256。
      const [digestA, digestB] = await Promise.all([
        hashA || hashPromisesRef.current.A || sha256File(fileA),
        hashB || hashPromisesRef.current.B || sha256File(fileB)
      ]);
      setHashA(digestA);
      setHashB(digestB);

      if (useServer) {
        const [resA, resB] = await Promise.allSettled([
          uploadFileToServer(wallet, fileA, digestA),
          uploadFileToServer(wallet, fileB, digestB)
        ]);
        if (resA.status === "rejected" || resB.status === "rejected") {
          // 其一上传失败时尽力清理已上传成功的另一份文件，避免遗留垃圾归档。
          if (resA.status === "fulfilled" && resA.value?.fileId) {
            deleteServerFile(wallet, resA.value.fileId).catch(() => {});
          }
          if (resB.status === "fulfilled" && resB.value?.fileId) {
            deleteServerFile(wallet, resB.value.fileId).catch(() => {});
          }
          throw resA.status === "rejected" ? resA.reason : resB.reason;
        }
        const server = await compareSimilarityOnServer(wallet, resA.value.fileId, resB.value.fileId);

        setResult({
          jaccard: server.jaccard,
          containment: server.containment,
          identical: server.identical,
          charCountA: server.charCountA,
          charCountB: server.charCountB,
          shingleCountA: server.shingleCountA,
          shingleCountB: server.shingleCountB,
          recordA: mapServerRecord(server.recordA),
          recordB: mapServerRecord(server.recordB),
          digestA: server.fileA?.sha256 || digestA,
          digestB: server.fileB?.sha256 || digestB,
          source: "server"
        });
      } else {
        const similarity = await compareTextFiles(fileA, fileB);

        let recordA = null;
        let recordB = null;
        if (readContract) {
          const [rawA, rawB] = await Promise.all([
            readContract.getFirstSubmissionByHash(digestA),
            readContract.getFirstSubmissionByHash(digestB)
          ]);
          recordA = normalizeSubmission(rawA);
          recordB = normalizeSubmission(rawB);
        }

        setResult({
          ...similarity,
          recordA,
          recordB,
          digestA,
          digestB,
          source: "local"
        });
      }
    } catch (compareError) {
      setError(compareError?.message || "比对失败");
    } finally {
      setComparing(false);
    }
  }

  let earlier = null;
  if (result?.recordA && result?.recordB) {
    earlier =
      result.recordA.timestamp === result.recordB.timestamp
        ? "same"
        : result.recordA.timestamp < result.recordB.timestamp
          ? "A"
          : "B";
  } else if (result?.recordA) {
    earlier = "A";
  } else if (result?.recordB) {
    earlier = "B";
  }

  const verdict = result ? verdictFor(result.jaccard) : null;

  return (
    <div className="page-stack">
      <div className="card similarity-intro">
        <div className="card-head">
          <div>
            <h2>内容相似度 + 链上时间</h2>
            <p>先用 5-gram 字符片段做本地比对，再叠加链上留证时间</p>
          </div>
          <Badge tone="info">演示级算法</Badge>
        </div>

        <p className="muted">
          这个页面用于展示“内容比对服务”的接口位置：生产环境可以替换为机构内容比对服务或第三方 API。
          当前算法在浏览器本地运行，文件不会上传；结果只作为人工核查线索，不构成学术不端认定。
        </p>
      </div>

      <div className="similarity-grid">
        <div className="card file-slot">
          <div className="file-slot-head">
            <span className="slot-label">文件 A</span>
            <Badge tone="neutral">较早?</Badge>
          </div>
          <label className="dropzone compact">
            <input
              type="file"
              accept={TEXT_ACCEPT}
              hidden
              disabled={comparing}
              onChange={(event) => {
                selectFile("A", event.target.files?.[0]);
                event.target.value = "";
              }}
            />
            <span className="dropzone-icon">
              <Icon name="file" size={22} />
            </span>
            <strong>{fileA ? fileA.name : "选择文本文件 A"}</strong>
            <span className="muted">{fileA ? formatBytes(fileA.size) : "txt / md / csv / 代码"}</span>
          </label>
          {hashA ? (
            <div className="mini-hash">
              <span>SHA-256</span>
              <code className="mono">{shortHash(hashA, 12, 8)}</code>
              <CopyButton text={hashA} label="" />
            </div>
          ) : null}
        </div>

        <div className="compare-orb">
          <Icon name="search" size={20} />
        </div>

        <div className="card file-slot">
          <div className="file-slot-head">
            <span className="slot-label">文件 B</span>
            <Badge tone="neutral">较晚?</Badge>
          </div>
          <label className="dropzone compact">
            <input
              type="file"
              accept={TEXT_ACCEPT}
              hidden
              disabled={comparing}
              onChange={(event) => {
                selectFile("B", event.target.files?.[0]);
                event.target.value = "";
              }}
            />
            <span className="dropzone-icon">
              <Icon name="file" size={22} />
            </span>
            <strong>{fileB ? fileB.name : "选择文本文件 B"}</strong>
            <span className="muted">{fileB ? formatBytes(fileB.size) : "txt / md / csv / 代码"}</span>
          </label>
          {hashB ? (
            <div className="mini-hash">
              <span>SHA-256</span>
              <code className="mono">{shortHash(hashB, 12, 8)}</code>
              <CopyButton text={hashB} label="" />
            </div>
          ) : null}
        </div>
      </div>

      <div className="compare-actions">
        <button
          type="button"
          className="btn btn-primary btn-lg"
          onClick={handleCompare}
          disabled={!fileA || !fileB || comparing || (useServer && !wallet)}
        >
          {comparing ? (
            <>
              <Spinner /> 正在计算…
            </>
          ) : (
            <>
              <Icon name="chart" size={18} />
              {useServer ? "上传并服务端比对" : "开始本地比对"}
            </>
          )}
        </button>

        <label className="server-option">
          <input
            type="checkbox"
            checked={useServer}
            disabled={comparing}
            onChange={(event) => {
              setUseServer(event.target.checked);
              setResult(null);
              setError("");
            }}
          />
          <span>使用服务端内容比对（会上传两份文本到后端归档）</span>
        </label>
        {useServer && !wallet ? (
          <p className="muted small">服务端内容比对要求先连接钱包并登录后端。</p>
        ) : null}
      </div>

      {error ? (
        <div className="alert alert-error">
          <div>
            <strong>无法比对</strong>
            <p>{error}</p>
          </div>
        </div>
      ) : null}

      {result ? (
        <div className="page-stack">
          <div className="card similarity-result">
            <div className="score-block">
              <span className="score-label">内容相似度</span>
              <div className={`score-value tone-${verdict.tone}`}>
                {result.jaccard}
                <span>%</span>
              </div>
              <Badge tone={verdict.tone}>{verdict.label}</Badge>
              <p>{verdict.text}</p>
              <span className="muted small">
                {result.source === "server"
                  ? "服务端内容比对 · 两份文本已上传到后端归档"
                  : "本地比对 · 文件未上传"}
              </span>
            </div>

            <div className="score-details">
              <div className="score-bar">
                <span style={{ transform: `scaleX(${Math.min(1, Math.max(0, result.jaccard / 100))})` }} />
              </div>
              <div className="metric-grid">
                <div>
                  <span>Jaccard 相似度</span>
                  <strong>{result.jaccard}%</strong>
                </div>
                <div>
                  <span>包含度</span>
                  <strong>{result.containment}%</strong>
                </div>
                <div>
                  <span>有效字符 A / B</span>
                  <strong>
                    {result.charCountA} / {result.charCountB}
                  </strong>
                </div>
                <div>
                  <span>片段数量 A / B</span>
                  <strong>
                    {result.shingleCountA} / {result.shingleCountB}
                  </strong>
                </div>
              </div>
              {result.identical ? (
                <div className="alert alert-warning inline-alert">
                  <Icon name="alert" size={18} />
                  <div>
                    <strong>两份文本归一化后完全一致</strong>
                    <p>如果链上时间不同，说明相同内容被重复提交。</p>
                  </div>
                </div>
              ) : null}
            </div>
          </div>

          <div className="card">
            <div className="card-head">
              <div>
                <h2>链上时间对照</h2>
                <p>先提交不等于先创作，但可以作为核查时间线的一部分</p>
              </div>
            </div>

            <div className="timeline">
              <div className={`timeline-item ${earlier === "A" ? "earlier" : ""}`}>
                <div className="timeline-dot" />
                <div>
                  <span className="timeline-label">
                    文件 A {earlier === "A" ? <Badge tone="success">链上更早</Badge> : null}
                  </span>
                  <strong>{fileA.name}</strong>
                  {result.recordA ? (
                    <p>
                      {formatTime(result.recordA.timestamp)} ·{" "}
                      {shortAddress(result.recordA.submitter)}
                    </p>
                  ) : (
                    <p className="muted">尚未在链上找到该哈希的留证记录</p>
                  )}
                </div>
              </div>

              <div className={`timeline-item ${earlier === "B" ? "earlier" : ""}`}>
                <div className="timeline-dot" />
                <div>
                  <span className="timeline-label">
                    文件 B {earlier === "B" ? <Badge tone="success">链上更早</Badge> : null}
                  </span>
                  <strong>{fileB.name}</strong>
                  {result.recordB ? (
                    <p>
                      {formatTime(result.recordB.timestamp)} ·{" "}
                      {shortAddress(result.recordB.submitter)}
                    </p>
                  ) : (
                    <p className="muted">尚未在链上找到该哈希的留证记录</p>
                  )}
                </div>
              </div>
            </div>

            <div className="combined-note">
              <Icon name="link" size={16} />
              <p>
                {result.recordA && result.recordB
                  ? `两份文件都已留证，${earlier === "A" ? "文件 A" : earlier === "B" ? "文件 B" : "两者"}的区块时间更早。内容相似度 ${result.jaccard}%，可结合时间线进行人工核查。`
                  : result.recordA || result.recordB
                    ? "其中一份文件尚未留证。若要固定时间证据，建议先对未留证的文件提交留证。"
                    : "两份文件都尚未留证。当前只有内容比对结果，还没有可信时间证据。"}
              </p>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}
