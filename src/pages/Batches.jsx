import { useEffect, useMemo, useState } from "react";
import Icon from "../components/Icon";
import { Badge, EmptyState, Spinner } from "../components/ui";
import { clearApiToken, confirmBatchOnServer, fetchServerManifests } from "../lib/api";
import {
  CHAIN_NAME,
  CONTRACT_ADDRESS,
  DEPLOYMENT_BLOCK,
  EXPECTED_CHAIN_ID,
  normalizeBatch
} from "../lib/chain";
import { formatTime, shortAddress, shortHash } from "../lib/format";
import {
  buildMerkleTree,
  getProof,
  submissionLeaf,
  verifyBatchManifestLocal
} from "../lib/merkle";

const STORAGE_KEY_PREFIX = "chainproof_batch_manifests_v1";

// 本地清单按钱包地址隔离，避免切换账号后看到别人的批次清单。
function storageKey(account) {
  return `${STORAGE_KEY_PREFIX}:${String(account || "").toLowerCase()}`;
}

function loadManifests(account) {
  try {
    const raw = localStorage.getItem(storageKey(account));
    const list = raw ? JSON.parse(raw) : [];
    if (!Array.isArray(list)) return [];
    return list.filter(
      (item) =>
        item &&
        item.batchId &&
        (!item.contract ||
          item.contract.toLowerCase() === CONTRACT_ADDRESS.toLowerCase())
    );
  } catch {
    return [];
  }
}

function saveManifests(account, list) {
  try {
    localStorage.setItem(storageKey(account), JSON.stringify(list));
  } catch {
    // 配额不足时仍保留内存中的清单，避免把已成功的链上锚定误报为失败
  }
  return list;
}

function saveManifest(account, manifest) {
  const list = loadManifests(account).filter(
    (item) => Number(item.batchId) !== Number(manifest.batchId)
  );
  list.unshift(manifest);
  return saveManifests(account, list);
}

export default function Batches({
  contract,
  readContract,
  submissions,
  batches,
  wallet,
  roles,
  notify,
  onRefresh
}) {
  const account = wallet?.account;
  const [manifests, setManifests] = useState([]);
  const [anchoring, setAnchoring] = useState(false);
  const [verifyingId, setVerifyingId] = useState(null);
  const [verification, setVerification] = useState(null);
  const [error, setError] = useState("");

  useEffect(() => {
    setManifests(loadManifests(account));
  }, [account]);

  useEffect(() => {
    let cancelled = false;

    async function loadServerManifests() {
      if (!wallet || !roles?.teacher) return;
      try {
        const serverManifests = await fetchServerManifests(wallet);
        if (cancelled || serverManifests.length === 0) return;
        // 内存中合并全部服务端清单后单次写回 localStorage，消除 O(N^2) 序列化。
        const mergedMap = new Map(
          loadManifests(account).map((item) => [Number(item.batchId), item])
        );
        for (const manifest of serverManifests) {
          const batchKey = Number(manifest.batchId);
          const existing = mergedMap.get(batchKey);
          const next =
            existing?.txHash && !manifest.txHash
              ? {
                  ...manifest,
                  txHash: existing.txHash,
                  contract: manifest.contract || existing.contract,
                  chainId: manifest.chainId || existing.chainId
                }
              : manifest;
          mergedMap.set(batchKey, next);
        }
        const mergedList = Array.from(mergedMap.values()).sort(
          (a, b) => Number(b.batchId) - Number(a.batchId)
        );
        setManifests(saveManifests(account, mergedList));
      } catch (loadError) {
        if (cancelled) return;
        if (loadError?.status === 401) clearApiToken();
      }
    }

    loadServerManifests();
    return () => {
      cancelled = true;
    };
  }, [wallet, roles?.teacher]);

  // 链重启或重新部署后，本地可能残留同一合约地址下的旧清单；root 不匹配时清理。
  useEffect(() => {
    if (batches.length === 0) return;
    const chainBatches = new Map(batches.map((batch) => [Number(batch.id), batch]));
    setManifests((previous) => {
      const valid = previous.filter((manifest) => {
        const batch = chainBatches.get(Number(manifest.batchId));
        return (
          batch &&
          String(batch.root).toLowerCase() === String(manifest.root).toLowerCase()
        );
      });
      if (valid.length === previous.length) return previous;
      return saveManifests(account, valid);
    });
  }, [batches, account]);

  const manifestByBatch = useMemo(
    () => new Map(manifests.map((item) => [Number(item.batchId), item])),
    [manifests]
  );
  const sortedBatches = useMemo(
    () => [...batches].sort((a, b) => Number(b.id) - Number(a.id)),
    [batches]
  );
  const latestBatch = sortedBatches[0] || null;
  // 按 submissions 缓存建树，保证项目负责人与研究者只读视图都能准确展示 allAnchored 状态，并供 handleAnchor 复用。
  const currentTree = useMemo(() => {
    if (submissions.length === 0) return null;
    const ordered = [...submissions].sort((a, b) => Number(a.id) - Number(b.id));
    const leaves = ordered.map(submissionLeaf);
    const { root, layers } = buildMerkleTree(leaves);
    return { ordered, leaves, root, layers };
  }, [submissions]);
  const currentRoot = currentTree?.root || "";
  const allAnchored =
    Boolean(latestBatch) &&
    Boolean(currentTree) &&
    Number(latestBatch.count) === submissions.length &&
    String(latestBatch.root).toLowerCase() === String(currentRoot).toLowerCase();

  async function handleAnchor() {
    setError("");

    if (!contract || !wallet) {
      notify("请先连接钱包", "error");
      return;
    }
    if (!roles.teacher) {
      notify("只有项目负责人可以锚定批次", "error");
      return;
    }
    if (wallet.chainId !== EXPECTED_CHAIN_ID) {
      notify(`请先切换到 ${CHAIN_NAME}`, "error");
      return;
    }
    if (submissions.length === 0) {
      setError("当前没有留证记录，无法生成批次");
      return;
    }

    setAnchoring(true);
    try {
      const tree =
        currentTree ||
        (() => {
          const ordered = [...submissions].sort((a, b) => Number(a.id) - Number(b.id));
          const leaves = ordered.map(submissionLeaf);
          return { ordered, leaves, ...buildMerkleTree(leaves) };
        })();
      const { ordered: orderedSubmissions, leaves, root, layers } = tree;
      const tx = await contract.anchorBatch(root, orderedSubmissions.length);
      const receipt = await tx.wait();

      let batchId = null;
      for (const log of receipt.logs) {
        try {
          const parsed = contract.interface.parseLog(log);
          if (parsed?.name === "BatchAnchored") {
            batchId = Number(parsed.args.batchId);
            break;
          }
        } catch {
          // 忽略其他合约日志
        }
      }
      if (!batchId) {
        try {
          const chainBatches = await readContract.getBatches();
          batchId = chainBatches.length;
        } catch {
          batchId = 0;
        }
      }
      if (!batchId) {
        throw new Error("交易已确认，但无法从事件日志中解析批次编号，请刷新后手动导入清单");
      }

      const entries = orderedSubmissions.map((item, index) => ({
        submissionId: item.id,
        assignmentId: item.assignmentId,
        fileName: item.fileName,
        fileHash: item.fileHash,
        submitter: item.submitter,
        timestamp: item.timestamp,
        leaf: leaves[index],
        proof: getProof(layers, index)
      }));

      const manifest = {
        version: 1,
        batchId,
        root,
        count: entries.length,
        createdAt: new Date().toISOString(),
        chainId: EXPECTED_CHAIN_ID,
        contract: CONTRACT_ADDRESS,
        txHash: receipt.hash,
        entries
      };

      setManifests(saveManifest(account, manifest));
      setVerification(null);
      try {
        await confirmBatchOnServer(wallet, manifest);
        notify(`批次 #${batchId} 已锚定并同步到后端，共 ${entries.length} 条记录`, "success");
      } catch (syncError) {
        notify(
          `批次 #${batchId} 已锚定；后端同步失败，清单已保存在本地：${
            syncError?.message || "未知错误"
          }`,
          "error"
        );
      }
      onRefresh();
    } catch (anchorError) {
      const message =
        anchorError?.shortMessage || anchorError?.reason || anchorError?.message || "锚定失败";
      setError(message);
      notify(message, "error");
    } finally {
      setAnchoring(false);
    }
  }

  async function verifyManifest(manifest) {
    if (!readContract) return;
    if (!Array.isArray(manifest.entries) || manifest.entries.length === 0) {
      notify("清单为空，无法验证", "error");
      return;
    }

    setVerifyingId(manifest.batchId);
    setVerification(null);

    try {
      // 从链上获取权威批次根（仅 1 次 RPC，取代对 N 条记录发 N 次 verifyBatchProof RPC），
      // 再在本地严格校验条目数、去重、重算叶子与路径长度（闭环 KI-15）。
      const latestChainBatches = Array.from(await readContract.getBatches()).map(normalizeBatch);
      const chainBatch = latestChainBatches.find(
        (item) => Number(item.id) === Number(manifest.batchId)
      );
      if (!chainBatch) {
        notify("链上不存在该批次，无法验证", "error");
        return;
      }

      const check = verifyBatchManifestLocal(manifest, chainBatch);
      setVerification({ batchId: manifest.batchId, passed: check.passed, total: check.total });
      notify(
        check.ok ? "全部 Merkle 证明验证通过" : check.reason || "部分证明未通过",
        check.ok ? "success" : "error"
      );
    } catch (verifyError) {
      notify(verifyError?.shortMessage || verifyError?.message || "验证失败", "error");
    } finally {
      setVerifyingId(null);
    }
  }

  function downloadManifest(manifest) {
    const blob = new Blob([JSON.stringify(manifest, null, 2)], {
      type: "application/json"
    });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = `chainproof-batch-${manifest.batchId}.json`;
    link.click();
    URL.revokeObjectURL(url);
  }

  async function syncManifest(manifest) {
    if (!manifest?.txHash) {
      notify("清单缺少交易哈希，无法同步到后端", "error");
      return;
    }
    try {
      await confirmBatchOnServer(wallet, manifest);
      notify(`批次 #${manifest.batchId} 清单已同步到后端`, "success");
    } catch (syncError) {
      notify(`同步失败：${syncError?.message || "未知错误"}`, "error");
    }
  }

  async function rebuildManifest(batch) {
    const count = Number(batch.count);
    if (!count || submissions.length < count) {
      notify("当前链上记录数量不足，无法重建清单", "error");
      return;
    }

    const ordered = [...submissions]
      .sort((a, b) => Number(a.id) - Number(b.id))
      .slice(0, count);
    const leaves = ordered.map(submissionLeaf);
    const { root, layers } = buildMerkleTree(leaves);

    if (String(root).toLowerCase() !== String(batch.root).toLowerCase()) {
      notify(
        "无法自动重建：当前记录集合与链上批次根不一致（可能批次不是全量锚定或记录已变化）",
        "error"
      );
      return;
    }

    let txHash = "";
    try {
      if (readContract?.filters?.BatchAnchored) {
        const filter = readContract.filters.BatchAnchored(batch.id);
        const startBlock = DEPLOYMENT_BLOCK > 0 ? DEPLOYMENT_BLOCK : 0;
        const latestBlockNum = await readContract.runner?.getBlockNumber?.();
        if (Number.isInteger(latestBlockNum) && latestBlockNum >= startBlock) {
          const windowSize = 2000;
          for (let to = latestBlockNum; to >= startBlock; to -= windowSize) {
            const from = Math.max(startBlock, to - windowSize + 1);
            const events = await readContract.queryFilter(filter, from, to);
            if (events.length > 0) {
              txHash = events[events.length - 1].transactionHash || "";
              break;
            }
          }
        } else {
          const events = await readContract.queryFilter(filter, startBlock, "latest");
          if (events.length > 0) {
            txHash = events[events.length - 1].transactionHash || "";
          }
        }
      }
    } catch {
      // 拿不到交易哈希时仍保存本地清单，只是无法直接同步到后端
    }

    const manifest = {
      version: 1,
      batchId: batch.id,
      root,
      count,
      createdAt: new Date().toISOString(),
      chainId: EXPECTED_CHAIN_ID,
      contract: CONTRACT_ADDRESS,
      txHash,
      entries: ordered.map((item, index) => ({
        submissionId: item.id,
        assignmentId: item.assignmentId,
        fileName: item.fileName,
        fileHash: item.fileHash,
        submitter: item.submitter,
        timestamp: item.timestamp,
        leaf: leaves[index],
        proof: getProof(layers, index)
      }))
    };

    setManifests(saveManifest(account, manifest));
    notify(
      txHash
        ? `批次 #${batch.id} 清单已重建，可同步到后端`
        : `批次 #${batch.id} 清单已重建，但未找到交易哈希，暂不能同步到后端`,
      txHash ? "success" : "warning"
    );
  }

  async function handleManifestUpload(file) {
    if (!file) return;

    try {
      const parsed = JSON.parse(await file.text());
      if (!parsed.batchId || !parsed.root || !Array.isArray(parsed.entries) || parsed.entries.length === 0) {
        throw new Error("清单缺少 batchId、root 或有效 entries");
      }
      if (
        parsed.contract &&
        parsed.contract.toLowerCase() !== CONTRACT_ADDRESS.toLowerCase()
      ) {
        throw new Error("清单合约地址与当前部署不一致");
      }
      if (parsed.chainId && Number(parsed.chainId) !== EXPECTED_CHAIN_ID) {
        throw new Error("清单 chainId 与当前网络不一致");
      }

      const chainBatch = batches.find((batch) => Number(batch.id) === Number(parsed.batchId));
      if (!chainBatch) {
        throw new Error("链上不存在该批次，请刷新页面后重试");
      }
      if (String(chainBatch.root).toLowerCase() !== String(parsed.root).toLowerCase()) {
        throw new Error("清单 root 与链上批次不一致，可能来自旧链或已被篡改");
      }
      const check = verifyBatchManifestLocal(parsed, chainBatch);
      if (!check.ok) {
        throw new Error(check.reason || "清单内容校验失败，可能已被篡改");
      }

      setManifests(saveManifest(account, parsed));
      notify("批次清单已导入", "success");
    } catch (uploadError) {
      notify(uploadError?.message || "清单格式不正确", "error");
    }
  }

  return (
    <div className="page-stack">
      {!roles.teacher ? (
        <div className="alert alert-info">
          <div>
            <strong>批次锚定由项目负责人执行</strong>
            <p>
              研究者可以查看批次与验证证明。项目负责人可以把多条提交构造成 Merkle 树，只把根写入链上。
            </p>
          </div>
          <Badge tone="neutral">只读</Badge>
        </div>
      ) : null}

      <div className="batch-hero card">
        <div className="batch-hero-copy">
          <span className="eyebrow">
            <span className="eyebrow-dot" />
            Merkle 批量锚定
          </span>
          <h1>一次交易，锚定全部记录</h1>
          <p>
            把当前所有留证记录构造成 Merkle 树，只把根写入链上。每条记录都有一份 Merkle
            Proof，可以独立证明自己属于这个批次，显著降低批量留证成本。
          </p>

          <div className="batch-actions">
            <button
              type="button"
              className="btn btn-primary btn-lg"
              onClick={handleAnchor}
              disabled={anchoring || !roles.teacher || submissions.length === 0 || allAnchored}
            >
              {anchoring ? (
                <>
                  <Spinner /> 正在构造并锚定…
                </>
              ) : allAnchored ? (
                <>
                  <Icon name="check" size={18} />
                  当前记录已全部锚定
                </>
              ) : (
                <>
                  <Icon name="layers" size={18} />
                  生成并锚定批次（{submissions.length} 条）
                </>
              )}
            </button>
            <label className="btn btn-ghost btn-lg file-btn">
              <Icon name="upload" size={16} />
              导入批次清单
              <input
                type="file"
                accept="application/json"
                hidden
                onChange={(event) => {
                  handleManifestUpload(event.target.files?.[0]);
                  event.target.value = "";
                }}
              />
            </label>
          </div>

          {error ? <p className="form-error">{error}</p> : null}
          {!roles.teacher ? (
            <p className="muted small">当前账户不是项目负责人，无法发起锚定。</p>
          ) : null}
          {allAnchored ? (
            <p className="muted small">
              当前 {submissions.length} 条记录已全部包含在批次 #{latestBatch.id} 中；新增记录后可再次锚定。
            </p>
          ) : null}
        </div>

        <div className="merkle-demo" aria-hidden="true">
          <div className="merkle-row">
            <span className="merkle-node leaf">H1</span>
            <span className="merkle-node leaf">H2</span>
            <span className="merkle-node leaf">H3</span>
            <span className="merkle-node leaf">H4</span>
          </div>
          <div className="merkle-arrow">↓ 两两哈希</div>
          <div className="merkle-row">
            <span className="merkle-node mid">H12</span>
            <span className="merkle-node mid">H34</span>
          </div>
          <div className="merkle-arrow">↓</div>
          <div className="merkle-row">
            <span className="merkle-node root">Merkle Root 上链</span>
          </div>
        </div>
      </div>

      <div className="section-head">
        <div>
          <h2>链上批次</h2>
          <p>共 {batches.length} 个批次；本地保存的清单可用于生成证明</p>
        </div>
      </div>

      {batches.length === 0 ? (
        <div className="card">
          <EmptyState
            icon="layers"
            title="还没有锚定批次"
            description="项目负责人账户点击上方按钮，把当前全部留证记录构造成 Merkle 批次。"
          />
        </div>
      ) : (
        <div className="batch-list">
          {sortedBatches.map((batch) => {
              const manifest = manifestByBatch.get(batch.id);
              const result = verification?.batchId === batch.id ? verification : null;

              return (
                <div className="batch-card" key={batch.id}>
                  <div className="batch-card-head">
                    <div className="batch-title">
                      <span className="batch-index">#{batch.id}</span>
                      <div>
                        <h3>批次 #{batch.id}</h3>
                        <p>{formatTime(batch.timestamp)} · {shortAddress(batch.anchor)} 锚定</p>
                      </div>
                    </div>
                    <Badge tone={manifest ? "success" : "neutral"}>
                      {manifest ? "本地清单可用" : "无本地清单"}
                    </Badge>
                  </div>

                  <div className="batch-meta">
                    <div>
                      <span>记录数</span>
                      <strong>{batch.count}</strong>
                    </div>
                    <div>
                      <span>Merkle Root</span>
                      <strong className="mono">{shortHash(batch.root, 12, 10)}</strong>
                    </div>
                    <div>
                      <span>链上时间</span>
                      <strong>{formatTime(batch.timestamp)}</strong>
                    </div>
                  </div>

                  {result ? (
                    <div className={`batch-verify ${result.passed === result.total ? "ok" : "bad"}`}>
                      <Icon name={result.passed === result.total ? "check" : "alert"} size={16} />
                      Merkle Proof 验证：{result.passed}/{result.total} 通过
                    </div>
                  ) : null}

                  <div className="batch-card-actions">
                    {!manifest ? (
                      <button
                        type="button"
                        className="btn btn-soft sm"
                        onClick={() => rebuildManifest(batch)}
                      >
                        <Icon name="refresh" size={15} />
                        从链上重建清单
                      </button>
                    ) : null}
                    {manifest?.txHash && roles?.teacher ? (
                      <button
                        type="button"
                        className="btn btn-ghost sm"
                        onClick={() => syncManifest(manifest)}
                      >
                        <Icon name="upload" size={15} />
                        同步到后端
                      </button>
                    ) : null}
                    <button
                      type="button"
                      className="btn btn-soft sm"
                      disabled={!manifest || verifyingId === batch.id}
                      onClick={() => manifest && verifyManifest(manifest)}
                    >
                      {verifyingId === batch.id ? <Spinner /> : <Icon name="shield" size={15} />}
                      验证全部证明
                    </button>
                    <button
                      type="button"
                      className="btn btn-ghost sm"
                      disabled={!manifest}
                      onClick={() => manifest && downloadManifest(manifest)}
                    >
                      <Icon name="download" size={15} />
                      下载清单
                    </button>
                  </div>
                </div>
              );
            })}
        </div>
      )}
    </div>
  );
}
