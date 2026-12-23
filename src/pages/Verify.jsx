import { useMemo, useRef, useState } from "react";
import Icon from "../components/Icon";
import { Badge, CopyButton, EmptyState, Field, Spinner } from "../components/ui";
import { normalizeSubmission } from "../lib/chain";
import { formatTime, isValidHash, safeExternalUrl, shortAddress, shortHash } from "../lib/format";
import { sha256File } from "../lib/hash";

export default function Verify({ readContract, assignments, submissions, notify }) {
  const assignmentTitleMap = useMemo(
    () => new Map(assignments.map((item) => [Number(item.id), item.title])),
    [assignments]
  );
  const [hashInput, setHashInput] = useState("");
  const [file, setFile] = useState(null);
  const [source, setSource] = useState(null); // "file" | "hash"，决定结果区文案
  const [hashing, setHashing] = useState(false);
  const [verifying, setVerifying] = useState(false);
  const [searched, setSearched] = useState(false);
  const [firstRecord, setFirstRecord] = useState(null);
  const [matchedRecords, setMatchedRecords] = useState([]);
  const [error, setError] = useState("");
  const [dragging, setDragging] = useState(false);
  const verifyRequestRef = useRef(0);

  async function runVerify(targetHash, requestId) {
    if (!readContract) {
      setError("合约未就绪");
      return;
    }

    setVerifying(true);
    setError("");
    setSearched(false);

    try {
      const raw = await readContract.getFirstSubmissionByHash(targetHash);
      if (requestId !== verifyRequestRef.current) return;
      const normalized = normalizeSubmission(raw);
      const matches = submissions.filter(
        (item) => item.fileHash.toLowerCase() === targetHash.toLowerCase()
      );
      setFirstRecord(normalized);
      setMatchedRecords(matches);
      setSearched(true);
    } catch (verifyError) {
      if (requestId === verifyRequestRef.current) {
        setError(verifyError?.shortMessage || verifyError?.message || "链上查询失败");
        notify("链上查询失败，请确认 RPC 与合约配置正确", "error");
      }
    } finally {
      if (requestId === verifyRequestRef.current) {
        setVerifying(false);
      }
    }
  }

  function resetResult() {
    setSearched(false);
    setFirstRecord(null);
    setMatchedRecords([]);
    setError("");
    // 取消旧请求时清掉 loading，避免哈希失败等提前退出把转圈留在页面上。
    setVerifying(false);
  }

  async function handleFile(nextFile) {
    if (!nextFile) return;
    const requestId = ++verifyRequestRef.current;
    setFile(nextFile);
    setSource("file");
    resetResult();
    setHashing(true);

    try {
      const digest = await sha256File(nextFile);
      if (requestId !== verifyRequestRef.current) return;
      setHashInput(digest);
      await runVerify(digest, requestId);
    } catch (hashError) {
      if (requestId === verifyRequestRef.current) {
        setError(hashError?.message || "计算哈希失败");
      }
    } finally {
      // 即使哈希过程中手动查询让 requestId 前进，也必须结束 loading 状态。
      setHashing(false);
    }
  }

  function handleManualVerify() {
    const value = hashInput.trim();
    if (!isValidHash(value)) {
      setError("请输入 0x 开头的 64 位十六进制哈希");
      notify("哈希格式不正确", "error");
      return;
    }
    const requestId = ++verifyRequestRef.current;
    // 手动查询与已选文件无关，必须清掉旧文件，避免结果区被旧文件“背书”。
    setFile(null);
    setSource("hash");
    resetResult();
    runVerify(value, requestId);
  }

  return (
    <div className="page-stack">
      <div className="verify-grid">
        <div className="card">
          <div className="card-head">
            <div>
              <h2>上传原始文件</h2>
              <p>重新计算 SHA-256，与链上记录比对</p>
            </div>
            <Badge tone="info">推荐</Badge>
          </div>

          <label
            className={`dropzone ${dragging ? "dragging" : ""}`}
            onDragOver={(event) => {
              event.preventDefault();
              setDragging(true);
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={(event) => {
              event.preventDefault();
              setDragging(false);
              handleFile(event.dataTransfer.files?.[0]);
            }}
          >
            <input
              type="file"
              onChange={(event) => {
                handleFile(event.target.files?.[0]);
                // 清空 value，保证再次选择同一个文件也能触发验证。
                event.target.value = "";
              }}
              hidden
            />
            <span className="dropzone-icon">
              <Icon name="shield" size={26} />
            </span>
            <strong>{file ? file.name : "未选择文件：拖拽或点击选择"}</strong>
            <span className="muted">
              {hashing ? "正在计算哈希并查询链上记录…" : "文件不会上传，只在浏览器本地计算"}
            </span>
          </label>

          {hashing || verifying ? (
            <div className="inline-loading">
              <Spinner /> 正在验证…
            </div>
          ) : null}
        </div>

        <div className="card">
          <div className="card-head">
            <div>
              <h2>直接输入哈希</h2>
              <p>适合核对别人提供的留证哈希</p>
            </div>
          </div>

          <Field label="SHA-256 哈希" hint="0x + 64 位十六进制字符">
            <textarea
              className="input textarea mono"
              rows={4}
              value={hashInput}
              onChange={(event) => setHashInput(event.target.value)}
              placeholder="0x…"
            />
          </Field>

          <button type="button" className="btn btn-primary full-width" onClick={handleManualVerify}>
            <Icon name="search" size={16} />
            查询链上记录
          </button>

          <div className="verify-tip">
            <Icon name="lock" size={15} />
            <p>哈希一致只能说明内容一致；提交时间以首次写入区块的时间为准。</p>
          </div>
        </div>
      </div>

      {error ? (
        <div className="alert alert-error">
          <div>
            <strong>验证失败</strong>
            <p>{error}</p>
          </div>
        </div>
      ) : null}

      {searched && firstRecord ? (
        <div className="page-stack">
          <div className="card verify-result">
            <div className="verify-result-head">
              <div className="verify-seal">
                <Icon name="shield" size={30} />
                <span className="verify-check">
                  <Icon name="check" size={14} />
                </span>
              </div>
              <div>
                <span className="eyebrow">
                  <span className="eyebrow-dot" />
                  链上记录存在
                </span>
                <h2>
                  {source === "file" ? "验证通过，内容与留证哈希一致" : "链上存在该哈希的记录"}
                </h2>
                <p>
                  {source === "file"
                    ? "该文件在区块时间 "
                    : "该哈希在区块时间 "}
                  {formatTime(firstRecord.timestamp)} 已被提交，
                  提交者为 {shortAddress(firstRecord.submitter)}。
                </p>
              </div>
            </div>

            <div className="detail-grid">
              <div>
                <span>记录编号</span>
                <strong>#{firstRecord.id}</strong>
              </div>
              <div>
                <span>所属成果任务</span>
                <strong>{assignmentTitleMap.get(Number(firstRecord.assignmentId)) || `成果任务 #${firstRecord.assignmentId}`}</strong>
              </div>
              <div>
                <span>首次提交者</span>
                <strong className="mono">{shortAddress(firstRecord.submitter)}</strong>
              </div>
              <div>
                <span>区块时间</span>
                <strong>{formatTime(firstRecord.timestamp)}</strong>
              </div>
              <div className="span-2">
                <span>文件哈希</span>
                <div className="inline-value">
                  <code className="mono wrap">{firstRecord.fileHash}</code>
                  <CopyButton text={firstRecord.fileHash} />
                </div>
              </div>
              {firstRecord.uri ? (
                <div className="span-2">
                  <span>外部链接</span>
                  {safeExternalUrl(firstRecord.uri) ? (
                    <a
                      href={safeExternalUrl(firstRecord.uri)}
                      target="_blank"
                      rel="noreferrer"
                      className="text-link"
                    >
                      {firstRecord.uri}
                      <Icon name="external" size={13} />
                    </a>
                  ) : (
                    <span className="muted small">链接协议不受支持，已禁用</span>
                  )}
                </div>
              ) : null}
            </div>

            <div className="result-flags">
              <Badge tone="success">哈希一致</Badge>
              {firstRecord.duplicate ? <Badge tone="danger">该记录提交时已重复</Badge> : null}
              {firstRecord.late ? <Badge tone="warning">逾期提交</Badge> : null}
            </div>
          </div>

          {matchedRecords.length > 1 ? (
            <div className="card">
              <div className="card-head">
                <div>
                  <h2>相同哈希的提交记录</h2>
                  <p>共 {matchedRecords.length} 条，最早一条是优先权证据；重复列表来自本地索引，刷新页面或重新查询后更新</p>
                </div>
              </div>
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>记录</th>
                      <th>提交者</th>
                      <th>区块时间</th>
                      <th>状态</th>
                    </tr>
                  </thead>
                  <tbody>
                    {matchedRecords
                      .slice()
                      .sort((a, b) => a.timestamp - b.timestamp)
                      .map((item, index) => (
                        <tr key={item.id}>
                          <td>
                            #{item.id} {index === 0 ? <Badge tone="success">最早</Badge> : null}
                          </td>
                          <td className="mono">{shortAddress(item.submitter)}</td>
                          <td>{formatTime(item.timestamp)}</td>
                          <td>
                            {item.duplicate ? <Badge tone="danger">重复</Badge> : <Badge tone="success">首次</Badge>}
                          </td>
                        </tr>
                      ))}
                  </tbody>
                </table>
              </div>
            </div>
          ) : null}
        </div>
      ) : null}

      {searched && !firstRecord ? (
        <div className="card">
          <EmptyState
            icon="search"
            title="链上没有找到这个哈希"
            description={`哈希 ${shortHash(hashInput, 14, 10)} 尚未被提交，或文件内容与留证时不完全一致（任何细微修改都会改变哈希）。`}
          />
        </div>
      ) : null}

      {!searched && !hashing && !verifying ? (
        <div className="card">
          <EmptyState
            icon="shield"
            title="等待验证"
            description="上传原文件或粘贴哈希，系统会查询首次留证记录并展示区块时间。"
          />
        </div>
      ) : null}
    </div>
  );
}
