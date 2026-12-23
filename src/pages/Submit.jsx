import { useEffect, useRef, useState } from "react";
import Icon from "../components/Icon";
import { Badge, CopyButton, EmptyState, Field, Spinner } from "../components/ui";
import { confirmSubmissionOnServer, uploadFileToServer } from "../lib/api";
import { CHAIN_NAME, CONTRACT_ADDRESS, EXPECTED_CHAIN_ID, normalizeSubmission } from "../lib/chain";
import {
  estimateChainNow,
  formatBytes,
  formatTime,
  isDeadlinePassed,
  safeExternalUrl,
  shortAddress,
  shortHash
} from "../lib/format";
import { sha256File } from "../lib/hash";

const SUBMIT_TYPES = {
  SubmitRequest: [
    { name: "assignmentId", type: "uint256" },
    { name: "fileHash", type: "bytes32" },
    { name: "fileName", type: "string" },
    { name: "uri", type: "string" },
    { name: "nonce", type: "uint256" },
    { name: "deadline", type: "uint256" }
  ]
};

export default function Submit({
  contract,
  readContract,
  wallet,
  roles,
  assignments,
  chainNow,
  selectedAssignmentId,
  onRefresh,
  notify,
  onConnect,
  onNavigate
}) {
  const [assignmentId, setAssignmentId] = useState("");
  const [file, setFile] = useState(null);
  const [hash, setHash] = useState("");
  const [hashing, setHashing] = useState(false);
  const [duplicateInfo, setDuplicateInfo] = useState(null);
  const [uri, setUri] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [result, setResult] = useState(null);
  const [error, setError] = useState("");
  const [dragging, setDragging] = useState(false);
  const [archiving, setArchiving] = useState(false);
  const [archiveInfo, setArchiveInfo] = useState(null);
  const [archiveError, setArchiveError] = useState("");
  const hashRequestRef = useRef(0);

  const selectedAssignment = assignments.find((item) => String(item.id) === assignmentId);
  const nowSeconds = estimateChainNow(chainNow);

  useEffect(() => {
    if (selectedAssignmentId) setAssignmentId(String(selectedAssignmentId));
  }, [selectedAssignmentId]);

  useEffect(() => {
    if (assignmentId) return;
    const first = assignments.find((item) => item.active) || assignments[0];
    if (first) setAssignmentId(String(first.id));
  }, [assignments, assignmentId]);

  // 切换钱包地址时清掉上一个账号的提交回执与归档信息。
  useEffect(() => {
    reset();
  }, [wallet?.account]);

  async function acceptFile(nextFile) {
    if (!nextFile) return;

    const requestId = ++hashRequestRef.current;
    setFile(nextFile);
    setHash("");
    setDuplicateInfo(null);
    setResult(null);
    setError("");
    setHashing(true);

    try {
      const digest = await sha256File(nextFile);
      if (requestId !== hashRequestRef.current) return;
      setHash(digest);

      if (readContract) {
        const existingRaw = await readContract.getFirstSubmissionByHash(digest);
        if (requestId !== hashRequestRef.current) return;
        setDuplicateInfo(normalizeSubmission(existingRaw));
      }
    } catch (hashError) {
      if (requestId === hashRequestRef.current) {
        setError(hashError?.message || "计算文件哈希失败");
      }
    } finally {
      if (requestId === hashRequestRef.current) {
        setHashing(false);
      }
    }
  }

  function reset() {
    hashRequestRef.current += 1;
    setFile(null);
    setHash("");
    setDuplicateInfo(null);
    setUri("");
    setResult(null);
    setError("");
    setArchiveInfo(null);
    setArchiveError("");
  }

  async function handleSubmit() {
    if (!file || !hash || !selectedAssignment) {
      notify("请先选择成果任务和文件", "error");
      return;
    }
    if (!wallet || !contract) {
      notify("请先连接钱包", "error");
      return;
    }
    if (wallet.chainId !== EXPECTED_CHAIN_ID) {
      notify(`请先切换到 ${CHAIN_NAME}`, "error");
      return;
    }
    if (!roles.student) {
      notify("当前账户没有研究者角色，请联系项目负责人授权", "error");
      return;
    }
    const trimmedUri = uri.trim();
    if (trimmedUri && !safeExternalUrl(trimmedUri)) {
      notify("外部链接只支持 http/https 地址", "error");
      return;
    }

    setSubmitting(true);
    setError("");

    try {
      // 并发获取用户 nonce 与最新区块时间，减少一次链上串行 RTT
      const [nonce, latestBlock] = await Promise.all([
        readContract.nonces(wallet.account),
        readContract.runner.getBlock("latest")
      ]);
      const chainNow = Number(latestBlock?.timestamp) || Math.floor(Date.now() / 1000);
      const signatureDeadline = BigInt(chainNow + 3600);
      const payload = {
        assignmentId: BigInt(selectedAssignment.id),
        fileHash: hash,
        fileName: file.name,
        uri: safeExternalUrl(trimmedUri),
        nonce,
        deadline: signatureDeadline
      };

      const signature = await wallet.signer.signTypedData(
        {
          name: "ChainProof",
          version: "1",
          chainId: wallet.chainId,
          verifyingContract: CONTRACT_ADDRESS
        },
        SUBMIT_TYPES,
        payload
      );

      const tx = await contract.submit(
        payload.assignmentId,
        payload.fileHash,
        payload.fileName,
        payload.uri,
        payload.nonce,
        payload.deadline,
        signature
      );

      notify("交易已提交，等待链上确认…", "info");
      const receipt = await tx.wait();

      let recordId = null;
      let eventTimestamp = Math.floor(Date.now() / 1000);
      let eventLate = false;
      let eventDuplicate = Boolean(duplicateInfo);

      for (const log of receipt.logs) {
        try {
          const parsed = contract.interface.parseLog(log);
          if (parsed?.name === "Submitted") {
            recordId = Number(parsed.args.id);
            eventTimestamp = Number(parsed.args.timestamp);
            eventLate = Boolean(parsed.args.late);
            eventDuplicate = Boolean(parsed.args.duplicate);
            break;
          }
        } catch {
          // 忽略其他合约的日志
        }
      }

      setResult({
        id: recordId,
        txHash: receipt.hash,
        fileName: file.name,
        fileHash: hash,
        assignmentTitle: selectedAssignment.title,
        timestamp: eventTimestamp,
        late: eventLate,
        duplicate: eventDuplicate
      });

      notify("留证成功，记录已写入链上", "success");
      onRefresh();
    } catch (submitError) {
      const message =
        submitError?.shortMessage || submitError?.reason || submitError?.message || "提交失败";
      setError(message);
      notify(message, "error");
    } finally {
      setSubmitting(false);
    }
  }

  async function handleArchive() {
    if (!file || !result?.txHash || !wallet) return;

    setArchiving(true);
    setArchiveError("");
    try {
      const uploaded = await uploadFileToServer(wallet, file, hash);
      let linked = false;
      let message = "文件已上传到后端，但尚未关联链上提交";
      try {
        await confirmSubmissionOnServer(wallet, result.txHash, uploaded.fileId);
        linked = true;
        message = "文件已上传并关联到本次链上提交";
        notify("原文已归档到后端并关联留证记录", "success");
      } catch (linkError) {
        message = `文件已上传（fileId #${uploaded.fileId}），但关联失败：${
          linkError?.message || "未知错误"
        }`;
        notify(message, "error");
      }
      setArchiveInfo({ fileId: uploaded.fileId, linked, message });
    } catch (archiveFailure) {
      const message = archiveFailure?.message || "上传归档失败";
      setArchiveError(message);
      notify(message, "error");
    } finally {
      setArchiving(false);
    }
  }

  async function handleRetryLink() {
    if (!archiveInfo?.fileId || !result?.txHash || !wallet) return;

    setArchiving(true);
    setArchiveError("");
    try {
      await confirmSubmissionOnServer(wallet, result.txHash, archiveInfo.fileId);
      setArchiveInfo({
        ...archiveInfo,
        linked: true,
        message: "文件已关联到本次链上提交"
      });
      notify("归档文件已关联到留证记录", "success");
    } catch (linkError) {
      const message = linkError?.message || "关联失败";
      setArchiveError(message);
      notify(message, "error");
    } finally {
      setArchiving(false);
    }
  }

  if (result) {
    return (
      <div className="page-stack">
        <div className="card result-card">
          <div className="result-icon">
            <Icon name="check" size={30} />
          </div>
          <span className="eyebrow">
            <span className="eyebrow-dot" />
            已写入区块
          </span>
          <h1>留证成功</h1>
          <p className="result-lead">
            这条记录已经绑定区块时间。任何持有原文件的人都可以重新计算哈希并验证。
          </p>

          <div className="detail-grid">
            <div>
              <span>记录编号</span>
              <strong>#{result.id ?? "—"}</strong>
            </div>
            <div>
              <span>成果任务</span>
              <strong>{result.assignmentTitle}</strong>
            </div>
            <div>
              <span>文件</span>
              <strong>{result.fileName}</strong>
            </div>
            <div>
              <span>区块时间</span>
              <strong>{formatTime(result.timestamp)}</strong>
            </div>
            <div className="span-2">
              <span>文件哈希</span>
              <div className="inline-value">
                <code className="mono wrap">{result.fileHash}</code>
                <CopyButton text={result.fileHash} />
              </div>
            </div>
            <div className="span-2">
              <span>交易哈希</span>
              <div className="inline-value">
                <code className="mono wrap">{result.txHash}</code>
                <CopyButton text={result.txHash} />
              </div>
            </div>
          </div>

          <div className="result-flags">
            {result.duplicate ? <Badge tone="danger">重复哈希</Badge> : <Badge tone="success">首次留证</Badge>}
            {result.late ? <Badge tone="warning">逾期提交</Badge> : <Badge tone="neutral">未逾期</Badge>}
          </div>

          {file ? (
            <div className="archive-box">
              <div className="archive-copy">
                <Icon name="upload" size={18} />
                <div>
                  <strong>可选：把原文归档到后端</strong>
                  <p>
                    后端会保存文件原文并关联本次链上记录；链上仍然只保存哈希。归档前请确认文件不包含不愿公开的敏感信息。
                  </p>
                </div>
              </div>

              {archiveInfo ? (
                <div className={`alert ${archiveInfo.linked ? "alert-success" : "alert-warning"} inline-alert`}>
                  <Icon name={archiveInfo.linked ? "check" : "alert"} size={16} />
                  <div>
                    <strong>{archiveInfo.linked ? "已归档并关联" : "文件已上传，尚未关联"}</strong>
                    <p>{archiveInfo.message}</p>
                    {!archiveInfo.linked ? (
                      <button
                        type="button"
                        className="btn btn-ghost sm"
                        onClick={handleRetryLink}
                        disabled={archiving}
                      >
                        {archiving ? <Spinner /> : <Icon name="refresh" size={14} />}
                        重试关联
                      </button>
                    ) : null}
                  </div>
                </div>
              ) : (
                <button
                  type="button"
                  className="btn btn-ghost"
                  onClick={handleArchive}
                  disabled={archiving}
                >
                  {archiving ? (
                    <>
                      <Spinner /> 正在上传…
                    </>
                  ) : (
                    <>
                      <Icon name="upload" size={16} />
                      上传原文并关联
                    </>
                  )}
                </button>
              )}

              {archiveError ? <p className="form-error">{archiveError}</p> : null}
            </div>
          ) : null}

          <div className="result-actions">
            <button type="button" className="btn btn-primary" onClick={reset}>
              继续提交
            </button>
            <button
              type="button"
              className="btn btn-ghost"
              onClick={() => {
                reset();
                onNavigate("records");
              }}
            >
              查看全部记录
            </button>
          </div>
        </div>
      </div>
    );
  }

  if (assignments.length === 0) {
    return (
      <div className="card">
        <EmptyState
          icon="book"
          title="还没有可提交的成果任务"
          description="项目负责人账户先创建成果任务后，研究者才能提交留证。"
          action={
            <button type="button" className="btn btn-primary" onClick={() => onNavigate("assignments")}>
              去成果任务
            </button>
          }
        />
      </div>
    );
  }

  const activeAssignments = assignments.filter((item) => item.active);
  const hasActive = activeAssignments.length > 0;

  return (
    <div className="submit-grid">
      <div className="page-stack">
        <div className="card">
          <div className="card-head">
            <div>
              <h2>选择成果任务</h2>
              <p>留证记录会绑定到所选成果任务</p>
            </div>
            <Badge tone={hasActive ? "success" : "warning"}>
              {hasActive ? `${activeAssignments.length} 个可提交` : "暂无可提交成果材料"}
            </Badge>
          </div>

          <div className="assignment-options">
            {assignments.map((item) => {
              const selected = String(item.id) === assignmentId;
              return (
                <button
                  key={item.id}
                  type="button"
                  className={`assignment-option ${selected ? "selected" : ""} ${!item.active ? "disabled" : ""}`}
                  onClick={() => item.active && setAssignmentId(String(item.id))}
                >
                  <div className="assignment-option-top">
                    <span className="assignment-id">#{item.id}</span>
                    {!item.active ? (
                      <Badge tone="neutral">已关闭</Badge>
                    ) : item.deadline && isDeadlinePassed(item.deadline, nowSeconds) ? (
                      <Badge tone="warning">已截止</Badge>
                    ) : (
                      <Badge tone="success">进行中</Badge>
                    )}
                  </div>
                  <strong>{item.title}</strong>
                  <span className="muted">{item.course}</span>
                  <span className="assignment-deadline">
                    <Icon name="clock" size={13} />
                    {item.deadline
                      ? isDeadlinePassed(item.deadline, nowSeconds)
                        ? "已截止（提交将标记逾期）"
                        : `截止 ${formatTime(item.deadline)}`
                      : "长期有效"}
                  </span>
                </button>
              );
            })}
          </div>
        </div>

        <div className="card">
          <div className="card-head">
            <div>
              <h2>上传文件</h2>
              <p>浏览器本地计算 SHA-256，文件不会上传</p>
            </div>
          </div>

          {!file ? (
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
                acceptFile(event.dataTransfer.files?.[0]);
              }}
            >
              <input
                type="file"
                onChange={(event) => {
                  const next = event.target.files?.[0];
                  // 清空 value，允许重复选择同一路径（文件内容可能已改）。
                  event.target.value = "";
                  acceptFile(next);
                }}
                hidden
              />
              <span className="dropzone-icon">
                <Icon name="upload" size={26} />
              </span>
              <strong>拖拽文件到这里，或点击选择</strong>
              <span className="muted">支持任意格式；文件只用于本地计算哈希</span>
            </label>
          ) : (
            <div className="file-panel">
              <div className="file-panel-head">
                <span className="file-icon large">
                  <Icon name="file" size={20} />
                </span>
                <div className="file-panel-name">
                  <strong>{file.name}</strong>
                  <span className="muted">{formatBytes(file.size)}</span>
                </div>
                <button type="button" className="icon-btn" onClick={reset} aria-label="移除文件">
                  <Icon name="x" size={16} />
                </button>
              </div>

              <div className="hash-box">
                <span className="hash-label">
                  <Icon name="hash" size={14} /> SHA-256
                </span>
                {hashing ? (
                  <span className="hash-loading">
                    <Spinner /> 正在计算…
                  </span>
                ) : (
                  <>
                    <code className="mono wrap">{hash || "—"}</code>
                    {hash ? <CopyButton text={hash} /> : null}
                  </>
                )}
              </div>

              {duplicateInfo ? (
                <div className="alert alert-warning inline-alert">
                  <Icon name="alert" size={18} />
                  <div>
                    <strong>该哈希已存在链上记录</strong>
                    <p>
                      首次提交者 {shortAddress(duplicateInfo.submitter)}，时间{" "}
                      {formatTime(duplicateInfo.timestamp)}。继续提交会被标记为“重复哈希”。
                    </p>
                  </div>
                </div>
              ) : hash && !hashing ? (
                <div className="alert alert-success inline-alert">
                  <Icon name="check" size={18} />
                  <div>
                    <strong>该哈希尚未被记录</strong>
                    <p>提交后将成为这条内容的链上时间证据。</p>
                  </div>
                </div>
              ) : null}
            </div>
          )}
        </div>
      </div>

      <div className="page-stack">
        <div className="card">
          <div className="card-head">
            <div>
              <h2>提交信息</h2>
              <p>签名会绑定以下内容</p>
            </div>
          </div>

          <div className="summary-list">
            <div className="summary-row">
              <span>成果任务</span>
              <strong>{selectedAssignment ? selectedAssignment.title : "未选择"}</strong>
            </div>
            <div className="summary-row">
              <span>研究项目</span>
              <strong>{selectedAssignment?.course || "—"}</strong>
            </div>
            <div className="summary-row">
              <span>文件哈希</span>
              <strong className="mono">{hash ? shortHash(hash) : "待计算"}</strong>
            </div>
            <div className="summary-row">
              <span>提交者</span>
              <strong className="mono">{wallet ? shortAddress(wallet.account) : "未连接钱包"}</strong>
            </div>
            <div className="summary-row">
              <span>区块时间</span>
              <strong>交易确认时确定</strong>
            </div>
          </div>

          <Field label="外部链接（可选）" hint="例如彩云云库的文件地址或项目主页">
            <input
              className="input"
              value={uri}
              onChange={(event) => setUri(event.target.value)}
              placeholder="https://…"
            />
          </Field>

          <div className="signature-note">
            <Icon name="lock" size={16} />
            <div>
              <strong>EIP-712 签名</strong>
              <p>
                钱包会对任务编号、文件哈希、文件名、链接、随机数和签名截止时间进行签名。
                合约验签通过后才写入记录，签名无法被重放。
              </p>
            </div>
          </div>

          {!wallet ? (
            <div className="alert alert-info">
              <div>
                <strong>需要连接钱包</strong>
                <p>提交留证要用钱包私钥签名。请先在右上角连接 MetaMask。</p>
              </div>
              <button type="button" className="btn btn-primary sm" onClick={onConnect}>
                连接钱包
              </button>
            </div>
          ) : null}

          {wallet && !roles.student ? (
            <div className="alert alert-warning">
              <div>
                <strong>当前账户没有研究者角色</strong>
                <p>请让项目负责人账户在“成果任务”中授权该地址后再提交。</p>
              </div>
            </div>
          ) : null}

          {error ? (
            <div className="alert alert-error">
              <div>
                <strong>提交失败</strong>
                <p>{error}</p>
              </div>
            </div>
          ) : null}

          <button
            type="button"
            className="btn btn-primary full-width btn-lg"
            onClick={handleSubmit}
            disabled={!file || !hash || hashing || submitting || !selectedAssignment?.active}
          >
            {submitting ? (
              <>
                <Spinner /> 等待链上确认…
              </>
            ) : (
              <>
                <Icon name="upload" size={18} />
                {duplicateInfo ? "仍然提交（标记为重复）" : "签名并提交留证"}
              </>
            )}
          </button>

          <p className="privacy-note">
            <Icon name="shield" size={14} />
            平台只保存文件哈希与提交元数据，不保存文件内容。
          </p>
        </div>
      </div>
    </div>
  );
}
