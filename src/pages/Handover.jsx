import { useEffect, useRef, useState } from "react";
import { BrowserProvider, Contract, isHexString, toQuantity } from "ethers";
import Icon from "../components/Icon";
import { Badge, EmptyState, Field, Spinner } from "../components/ui";
import { apiDownload, apiRequest, apiUpload, ensureApiLogin, withApiAuth } from "../lib/api";
import { shortAddress, shortHash } from "../lib/format";
import { findAnchoredTransaction, inspectAnchorTransaction, sameHex } from "../lib/handover-recovery.mjs";
import { deliveryDigest, metadataHash } from "../lib/handover.mjs";
import { sha256File } from "../lib/hash";

const DELIVERY_TYPES = {
  Delivery: [
    { name: "workId", type: "bytes32" },
    { name: "versionNo", type: "uint256" },
    { name: "parentCommitment", type: "bytes32" },
    { name: "pdfSha256", type: "bytes32" },
    { name: "metadataHash", type: "bytes32" },
    { name: "sender", type: "address" },
    { name: "receiver", type: "address" }
  ]
};
const RECEIPT_TYPES = { Receipt: [{ name: "deliveryDigest", type: "bytes32" }] };
const VERSION_STATES = {
  draft: { label: "待交付", tone: "neutral" },
  delivered: { label: "已交付", tone: "info" },
  received: { label: "已签收", tone: "success" }
};

const RECOVERY_MESSAGES = {
  missing: "钱包 RPC 未查到交易或回执。其他节点仍可能持有该交易，请先查看钱包里的交易记录。",
  failed: "钱包 RPC 显示原交易执行失败。可重新核对并清除本地交易记录。",
  pending: "钱包 RPC 仍能查到原交易，已保留交易哈希。请等候确认后再查询。",
  unverified: "钱包 RPC 返回了交易回执，但链上暂未查到匹配批次。已保留交易哈希，请核对钱包的交易记录。",
  none: "链上暂未登记此批次。如果钱包中已有待确认交易，请等待出块或填入交易哈希。"
};

function versionPath(version, action) {
  return `/handover/versions/${encodeURIComponent(version.id)}/${action}`;
}

function txStorageKey(data, batch) {
  const { chainId, verifyingContract } = data.domain;
  return `chainproof_handover_tx:${chainId}:${data.genesisHash}:${verifyingContract.toLowerCase()}:${batch.batchId}:${batch.root}`;
}

function readStoredTx(key) {
  try {
    return localStorage.getItem(key) || "";
  } catch {
    return "";
  }
}

function errorMessage(error, fallback) {
  if (error?.code === "ACTION_REJECTED" || error?.code === 4001) return "已取消钱包操作。";
  return error?.shortMessage || error?.message || fallback;
}

function VersionUpload({ version, parent, draft, disabled, onUpload }) {
  return (
    <form className="card form-stack" onSubmit={(event) => {
      event.preventDefault();
      const form = event.currentTarget;
      onUpload(new FormData(form), () => form.reset());
    }}>
      <div className="card-head">
        <div>
          <h2>{draft ? `替换 v${version} 草稿` : `上传 v${version} PDF`}</h2>
          <p>{draft ? "重新选择 PDF，并更新标题和版本说明。签署交付后版本冻结。" : parent ? "新版本将引用 v1 的交付承诺。" : "上传后生成待签名的交接记录。"}</p>
        </div>
      </div>
      <Field label="成果标题">
        <input name="title" className="input" defaultValue={draft?.title || parent?.title || ""} required disabled={disabled} />
      </Field>
      <Field label="版本说明">
        <textarea name="changeNote" className="input textarea" defaultValue={draft?.changeNote || ""} disabled={disabled} />
      </Field>
      <Field label={`v${version} 原件`}>
        <input name="file" type="file" className="input" accept="application/pdf,.pdf" required disabled={disabled} />
      </Field>
      <div className="button-row">
        <button type="submit" className="btn btn-primary" disabled={disabled}>
          <Icon name="upload" size={16} /> {draft ? "替换草稿" : `上传 v${version}`}
        </button>
      </div>
    </form>
  );
}

function VersionCard({ version, canDeliver, canReceive, canDownload, busy, networkReady, onSign, onDownload }) {
  const { delivery, state, title, changeNote, commitment, anchored } = version;
  const { versionNo, workId, pdfSha256, parentCommitment } = delivery;
  const status = VERSION_STATES[state];
  const [fileCheck, setFileCheck] = useState(null);
  const verificationRun = useRef(0);
  const fileMatches = sameHex(fileCheck?.hash, pdfSha256);

  async function checkFile(file) {
    const run = ++verificationRun.current;
    setFileCheck(file ? { checking: true } : null);
    if (!file) return;
    try {
      const hash = await sha256File(file);
      if (run === verificationRun.current) setFileCheck({ hash });
    } catch (error) {
      if (run === verificationRun.current) setFileCheck({ error: errorMessage(error, "无法读取本地 PDF") });
    }
  }

  return (
    <article className="card">
      <div className="card-head">
        <div>
          <h2>v{versionNo} · {title}</h2>
          {changeNote ? <p style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{changeNote}</p> : null}
        </div>
        <div className="badge-row">
          <Badge tone={status.tone}>{status.label}</Badge>
          <Badge tone={anchored ? "success" : version.batchId ? "warning" : "neutral"}>
            {anchored ? "已锚定" : version.batchId ? "等待锚定确认" : "未锚定"}
          </Badge>
        </div>
      </div>
      <div className="detail-grid" style={{ overflowWrap: "anywhere" }}>
        <div><span>成果编号</span><strong className="mono">{workId}</strong></div>
        <div><span>PDF SHA-256</span><strong className="mono">{pdfSha256}</strong></div>
        {String(versionNo) === "2" ? (
          <div><span>v1 父承诺</span><strong className="mono">{parentCommitment}</strong></div>
        ) : null}
        {commitment ? <div><span>版本承诺</span><strong className="mono">{commitment}</strong></div> : null}
      </div>

      {canReceive ? (
        <form className="inline-alert" onSubmit={(event) => {
          event.preventDefault();
          if (fileMatches) onSign(version, "receipt");
        }}>
          <Field label="选择本地 v2 PDF" hint="浏览器会复算文件的 SHA-256。核对成功后可签收。">
            <input
              type="file"
              className="input"
              accept="application/pdf,.pdf"
              onChange={(event) => checkFile(event.target.files?.[0])}
              disabled={busy}
            />
          </Field>
          {fileCheck ? (
            <p className={fileCheck.error || (!fileCheck.checking && !fileMatches) ? "form-error" : "muted small"} role="status">
              {fileCheck.error || (fileCheck.checking ? "正在复算 SHA-256…" : fileMatches
                ? "摘要一致，可以签收此版本。"
                : "摘要不一致，请选择与此版本对应的 PDF。")}
              {fileCheck.hash ? <><br /><code style={{ overflowWrap: "anywhere" }}>{fileCheck.hash}</code></> : null}
            </p>
          ) : null}
          <div className="button-row modal-actions">
            <button className="btn btn-primary" type="submit" disabled={busy || !fileMatches || !networkReady}>
              <Icon name="check" size={16} /> 签收 v2
            </button>
          </div>
        </form>
      ) : null}

      <div className="button-row modal-actions">
        {canDeliver ? (
          <button type="button" className="btn btn-primary" disabled={busy || !networkReady} onClick={() => onSign(version, "delivery")}>
            <Icon name="wallet" size={16} /> 签署并交付 v{versionNo}
          </button>
        ) : null}
        {canDownload ? (
          <button type="button" className="btn btn-ghost" disabled={busy} onClick={() => onDownload(version, "file")}>
            <Icon name="download" size={16} /> 下载 v{versionNo} PDF
          </button>
        ) : null}
        {anchored ? (
          <button type="button" className="btn btn-ghost" disabled={busy} onClick={() => onDownload(version, "credential")}>
            <Icon name="download" size={16} /> 导出 v{versionNo} 凭证
          </button>
        ) : null}
      </div>
    </article>
  );
}

export default function Handover({ wallet, onConnect, onWalletRefresh, notify }) {
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");
  const [revision, setRevision] = useState(0);
  const [network, setNetwork] = useState(null);
  const [preparedBatch, setPreparedBatch] = useState(null);
  const [savedTx, setSavedTx] = useState(null);
  const [manualHash, setManualHash] = useState("");
  const [recovery, setRecovery] = useState(null);
  const running = useRef(false);
  const active = useRef(false);
  const account = wallet?.account;
  const signer = wallet?.signer;
  const domain = data?.domain;
  const chainId = domain?.chainId;
  const genesisHash = data?.genesisHash;

  function reload() {
    setLoading(true);
    setRevision((value) => value + 1);
  }

  useEffect(() => {
    active.current = true;
    return () => { active.current = false; };
  }, []);

  useEffect(() => {
    if (!wallet) return undefined;
    let cancelled = false;
    setLoading(true);
    setLoadError("");
    async function load() {
      try {
        const result = await withApiAuth(wallet, () => apiRequest("/handover"));
        if (!cancelled) setData(result);
      } catch (loadFailure) {
        if (cancelled) return;
        setData(null);
        setLoadError(loadFailure.status === 403
          ? "此钱包未配置为交付方、接收方或锚定员。"
          : errorMessage(loadFailure, "无法读取交接记录"));
      } finally {
        if (!cancelled) setLoading(false);
      }
    }
    load();
    return () => { cancelled = true; };
  }, [wallet, revision]);

  useEffect(() => {
    if (!signer?.provider || !chainId || !genesisHash) return undefined;
    let cancelled = false;
    Promise.all([signer.provider.getNetwork(), signer.provider.getBlock(0)]).then(
      ([current, genesis]) => {
        if (!cancelled) setNetwork({ signer, chainId: current.chainId.toString(), genesisHash: genesis?.hash });
      },
      () => {
        if (!cancelled) setNetwork({ signer, chainId: "" });
      }
    );
    return () => { cancelled = true; };
  }, [signer, chainId, genesisHash, revision]);

  const walletChain = network?.signer === signer ? network?.chainId : "";
  const networkReady = walletChain === String(chainId) && sameHex(network?.genesisHash, genesisHash);
  const versions = data?.versions || [];
  const v1 = versions.find(({ delivery }) => String(delivery.versionNo) === "1");
  const v2 = versions.find(({ delivery }) => String(delivery.versionNo) === "2");
  const isSender = sameHex(account, data?.sender);
  const draft = isSender && versions.find(({ state }) => state === "draft");
  const isReceiver = sameHex(account, data?.receiver);
  const isAnchor = sameHex(account, data?.anchor);
  const batch = data?.batch || preparedBatch;
  const key = batch && data ? txStorageKey(data, batch) : "";
  const knownHash = batch ? batch.txHash || cachedHash(key) : "";
  const batchRecovery = recovery?.key === key && recovery.hash === knownHash ? recovery : null;
  const canPrepare = v1?.state === "delivered" && v2?.state === "received";
  const disabled = Boolean(busy || loading);

  async function run(label, action, { login = true } = {}) {
    if (running.current) return;
    running.current = true;
    setBusy(label);
    setError("");
    try {
      if (login) await ensureApiLogin(wallet);
      if (active.current) await action();
    } catch (failure) {
      if (!active.current) return;
      const message = errorMessage(failure, `${label}失败`);
      setError(message);
      notify(message, "error");
    } finally {
      running.current = false;
      if (active.current) setBusy("");
    }
  }

  async function requireNetwork(provider = signer.provider) {
    const [current, genesis] = await Promise.all([provider.getNetwork(), provider.getBlock(0)]);
    if (current.chainId !== BigInt(domain.chainId) || !sameHex(genesis?.hash, genesisHash)) {
      throw new Error(`请在钱包中选择配置的版本登记网络 RPC（链 ID ${domain.chainId}）。`);
    }
  }

  function switchNetwork() {
    run("切换网络", async () => {
      try {
        await window.ethereum.request({
          method: "wallet_switchEthereumChain",
          params: [{ chainId: toQuantity(chainId) }]
        });
      } catch (failure) {
        if (failure?.code === 4902) throw new Error(`请先在钱包中添加版本登记网络 #${chainId}。`);
        throw failure;
      }
      await onWalletRefresh(false);
      reload();
    }, { login: false });
  }

  function upload(form, reset, draftVersion) {
    run(draftVersion ? "替换草稿" : "上传 PDF", async () => {
      if (!draftVersion && v1) form.set("workId", v1.delivery.workId);
      const entries = Array.from(form.entries());
      const endpoint = draftVersion ? versionPath(draftVersion, "replace") : "/handover/versions";
      await withApiAuth(wallet, () => {
        const payload = new FormData();
        for (const [key, value] of entries) {
          payload.append(key, value);
        }
        return apiUpload(endpoint, payload);
      });
      if (!active.current) return;
      reset();
      reload();
      notify(draftVersion ? "草稿已替换，可以签署交付。" : "PDF 已上传，可以签署交付。");
    });
  }

  function sign(version, action) {
    run(action === "delivery" ? "签署交付" : "签收 PDF", async () => {
      const { delivery, title, changeNote } = version;
      if (!sameHex(metadataHash(title, changeNote), delivery.metadataHash)) {
        throw new Error("标题或版本说明与交付摘要不一致。");
      }
      const digest = deliveryDigest(domain, delivery);
      await requireNetwork();
      if (!active.current) return;
      const signature = action === "delivery"
        ? await signer.signTypedData(domain, DELIVERY_TYPES, delivery)
        : await signer.signTypedData(domain, RECEIPT_TYPES, { deliveryDigest: digest });
      if (!active.current) return;
      await withApiAuth(wallet, () => apiRequest(versionPath(version, action), { method: "POST", body: { signature } }));
      if (!active.current) return;
      reload();
      notify(action === "delivery" ? "交付签名已保存。" : "签收签名已保存。");
    });
  }

  function download(version, action) {
    run(action === "file" ? "下载 PDF" : "导出凭证", async () => {
      const { blob, filename } = await withApiAuth(wallet, () => apiDownload(versionPath(version, action)));
      if (!active.current) return;
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = filename;
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    });
  }

  function cachedHash(storageKey) {
    return savedTx?.key === storageKey ? savedTx.hash : readStoredTx(storageKey);
  }

  function rememberHash(target, hash) {
    const storageKey = txStorageKey(data, target);
    try {
      localStorage.setItem(storageKey, hash);
      setSavedTx(null);
    } catch {
      setSavedTx({ key: storageKey, hash });
    }
    setRecovery(null);
  }

  async function confirmBatch(target, hash) {
    if (!active.current) return;
    if (!isHexString(hash, 32)) throw new Error("请输入完整的 32 字节交易哈希。");
    await withApiAuth(wallet, () => apiRequest(`/handover/batches/${encodeURIComponent(target.batchId)}/confirm`, {
      method: "POST",
      body: { txHash: hash }
    }));
    if (!active.current) return;
    setManualHash("");
    reload();
    notify("批次已锚定，可以导出两版凭证。");
  }

  function anchorBatch() {
    run("锚定批次", async () => {
      await requireNetwork();
      if (!active.current) return;
      const contract = new Contract(domain.verifyingContract, data.abi, signer);
      const target = batch || await withApiAuth(wallet, () => apiRequest("/handover/batches", {
        method: "POST",
        body: { versionIds: [v1.id, v2.id] }
      }));
      if (!active.current) return;
      setPreparedBatch(target);
      const storageKey = txStorageKey(data, target);
      const anchoredHash = await findAnchoredTransaction(contract, target, data);
      if (!active.current) return;
      if (anchoredHash) {
        rememberHash(target, anchoredHash);
        await confirmBatch(target, anchoredHash);
        return;
      }

      if (target.txHash || cachedHash(storageKey)) {
        throw new Error("已有锚定交易记录，请先查询链上交易。");
      }
      if (!active.current) return;
      const tx = await contract.anchorBatch(target.batchId, target.root, target.count);
      rememberHash(target, tx.hash);
      let receipt;
      try {
        receipt = await tx.wait(1, 60000);
      } catch (failure) {
        if (failure.code !== "TRANSACTION_REPLACED") throw failure;
        if (failure.cancelled) {
          throw new Error("原锚定交易已被取消或替换。请查询链上交易以核对原交易记录。");
        }
        receipt = failure.receipt;
        if (receipt) rememberHash(target, receipt.hash);
      }
      if (!receipt) throw new Error("交易仍待确认，可以使用交易哈希重试。");
      await confirmBatch(target, receipt.hash);
    });
  }

  function recoverBatch(confirmClear = false) {
    run(confirmClear ? "复查锚定交易" : "查询锚定交易", async () => {
      setRecovery(null);
      // Each inspection must reach the wallet RPC, including the check before clearing.
      const provider = new BrowserProvider(window.ethereum, undefined, { cacheTimeout: -1 });
      await requireNetwork(provider);
      const contract = new Contract(domain.verifyingContract, data.abi, provider);
      const result = await inspectAnchorTransaction(provider, contract, batch, data, knownHash);
      if (!active.current) return;
      if (result.state === "anchored") {
        rememberHash(batch, result.hash);
        await confirmBatch(batch, result.hash);
        return;
      }
      setRecovery({ key, hash: knownHash, state: result.state });
      if (confirmClear && result.state === batchRecovery?.state && (result.state === "missing" || result.state === "failed")) {
        const persisted = readStoredTx(key);
        if (!sameHex(cachedHash(key), knownHash) || (persisted && !sameHex(persisted, knownHash))) {
          throw new Error("本地锚定交易记录已变更，请重新查询。");
        }
        if (persisted) localStorage.removeItem(key);
        setSavedTx(null);
        setRecovery(null);
        setManualHash("");
        notify("已清除本地交易记录，可以继续锚定。");
      }
    });
  }

  if (!wallet) {
    return (
      <div className="card">
        <EmptyState icon="wallet" title="连接钱包后开始版本交接" description="请使用配置为交付方、接收方或锚定员的钱包。"
          action={<button type="button" className="btn btn-primary" onClick={onConnect}>连接钱包</button>}
        />
      </div>
    );
  }

  if (!data) {
    return loading ? (
      <div className="inline-loading" role="status"><Spinner /> 正在核验钱包身份并读取交接记录…</div>
    ) : (
      <div className="alert alert-error" role="alert">
        <div><strong>无法打开版本交接</strong><p>{loadError}</p></div>
        <button type="button" className="btn btn-ghost" onClick={reload}>重试</button>
      </div>
    );
  }

  return (
    <div className="page-stack">
      <section className="card" aria-label="版本交接配置">
        <div className="card-head">
          <div>
            <h2>版本交接工作区</h2>
            <p>版本登记网络 #{chainId} · 登记合约 <code title={domain.verifyingContract}>{shortAddress(domain.verifyingContract)}</code></p>
          </div>
          <button type="button" className="btn btn-ghost" disabled={disabled} onClick={reload}>
            <Icon name="refresh" size={16} /> 刷新
          </button>
        </div>
        <div className="badge-row" aria-label="参与角色">
          <Badge tone={isSender ? "info" : "neutral"}>交付方 {shortAddress(data.sender)}{isSender ? "（当前钱包）" : ""}</Badge>
          <Badge tone={isReceiver ? "info" : "neutral"}>接收方 {shortAddress(data.receiver)}{isReceiver ? "（当前钱包）" : ""}</Badge>
          <Badge tone={isAnchor ? "info" : "neutral"}>锚定员 {shortAddress(data.anchor)}{isAnchor ? "（当前钱包）" : ""}</Badge>
        </div>
      </section>

      {!networkReady ? (
        <div className="alert alert-warning" role="status">
          <div>
            <strong>签名与锚定需要连接版本登记网络 #{chainId}</strong>
            <p>{walletChain ? `钱包当前位于链 #${walletChain}。` : "正在核对钱包网络，或钱包网络暂不可用。"}</p>
          </div>
          <button type="button" className="btn btn-warn" onClick={switchNetwork} disabled={disabled}>切换到版本登记网络</button>
        </div>
      ) : null}

      {error ? <div className="alert alert-error" role="alert">{error}</div> : null}
      {busy || loading ? <div className="inline-loading" role="status"><Spinner /> {busy || "刷新交接记录"}…</div> : null}

      {versions.length ? (
        [v1, v2].filter(Boolean).map((version) => (
          <VersionCard
            key={version.id}
            version={version}
            canDeliver={isSender && version.state === "draft"}
            canReceive={isReceiver && version === v2 && version.state === "delivered"}
            canDownload={isSender || (isReceiver && version.state !== "draft")}
            busy={disabled}
            networkReady={networkReady}
            onSign={sign}
            onDownload={download}
          />
        ))
      ) : !isSender ? (
        <div className="card"><EmptyState title="等待交付方上传 v1 PDF" /></div>
      ) : null}

      {isSender && (!v1 || (v1.state === "delivered" && !v2)) ? (
        <VersionUpload key={v1 ? "v2" : "v1"} parent={v1} version={v1 ? 2 : 1} disabled={disabled} onUpload={upload} />
      ) : null}

      {draft ? (
        <VersionUpload key={`${draft.id}:${draft.delivery.pdfSha256}:${draft.delivery.metadataHash}`} draft={draft}
          version={draft.delivery.versionNo} disabled={disabled} onUpload={(form, reset) => upload(form, reset, draft)} />
      ) : null}

      {isAnchor ? (
        <section className="card" aria-label="批次锚定">
          <div className="card-head">
            <div>
              <h2>批次锚定</h2>
              <p>{batch ? `批次 #${batch.batchId} · ${batch.count} 个版本` : "v1 交付、v2 签收后，可将两个版本一并锚定。"}</p>
            </div>
            {batch ? <Badge tone={batch.anchored ? "success" : "warning"}>{batch.anchored ? "已锚定" : "待确认"}</Badge> : null}
          </div>
          {batch ? <p className="small muted">Merkle 根 <code title={batch.root}>{shortHash(batch.root, 16, 12)}</code></p> : null}
          {knownHash ? <p className="small muted" style={{ overflowWrap: "anywhere" }}>交易哈希 <code>{knownHash}</code></p> : null}
          {!batch?.anchored ? (
            <>
              <div className="button-row modal-actions">
                {!knownHash ? (
                  <button type="button" className="btn btn-primary" onClick={anchorBatch} disabled={disabled || !networkReady || !(batch || canPrepare)}>
                    <Icon name="layers" size={16} /> {batch ? "继续锚定" : "锚定 v1 和 v2"}
                  </button>
                ) : null}
                {batch ? (
                  <button type="button" className="btn btn-ghost" onClick={() => recoverBatch()} disabled={disabled || !networkReady}>
                    <Icon name="search" size={16} /> 查询链上交易
                  </button>
                ) : null}
              </div>
              {batchRecovery ? (
                <div className="inline-alert">
                  <p role="status">{RECOVERY_MESSAGES[batchRecovery.state]}</p>
                  {batchRecovery.state === "missing" || batchRecovery.state === "failed" ? (
                    <button type="button" className="btn btn-warn" onClick={() => recoverBatch(true)} disabled={disabled || !networkReady}>
                      复查并清除本地交易记录
                    </button>
                  ) : null}
                </div>
              ) : null}
              {batch ? (
                <form className="inline-alert" onSubmit={(event) => {
                  event.preventDefault();
                  run("确认锚定", () => confirmBatch(batch, manualHash.trim() || knownHash));
                }}>
                  <Field label="交易哈希" hint="已提交交易时可粘贴哈希，重试后端确认。">
                    <input
                      className="input mono"
                      value={manualHash}
                      onChange={(event) => setManualHash(event.target.value)}
                      placeholder={knownHash || "0x…"}
                      disabled={disabled}
                    />
                  </Field>
                  <button className="btn btn-ghost" type="submit" disabled={disabled || !(manualHash.trim() || knownHash)}>
                    确认锚定交易
                  </button>
                </form>
              ) : null}
            </>
          ) : null}
        </section>
      ) : null}
    </div>
  );
}
