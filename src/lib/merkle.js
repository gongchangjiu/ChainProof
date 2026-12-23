import { AbiCoder, concat, keccak256 } from "ethers";

const coder = AbiCoder.defaultAbiCoder();
const BYTES32_RE = /^0x[0-9a-fA-F]{64}$/;

function normalizeBytes32(value) {
  if (typeof value !== "string" || !BYTES32_RE.test(value)) {
    throw new Error("Merkle 节点必须是 32 字节 0x 十六进制哈希");
  }
  return value.toLowerCase();
}

/**
 * 叶子节点 = keccak256(keccak256(abi.encode(记录ID, 任务 ID, 文件哈希, 提交者, 时间戳)))
 * 双重哈希可以降低叶子节点被伪造为中间节点的风险。
 */
export function submissionLeaf(submission) {
  const encoded = coder.encode(
    ["uint256", "uint256", "bytes32", "address", "uint64"],
    [
      submission.id,
      submission.assignmentId,
      submission.fileHash,
      submission.submitter,
      submission.timestamp
    ]
  );
  return keccak256(keccak256(encoded));
}

function hashPair(a, b) {
  const left = normalizeBytes32(a);
  const right = normalizeBytes32(b);
  // 等长 66 字符小写十六进制串的字典序与 256 位无符号整数大小序严格一致，免去每次 BigInt 分配。
  return left <= right
    ? keccak256(concat([left, right]))
    : keccak256(concat([right, left]));
}

export function buildMerkleTree(leaves) {
  if (!Array.isArray(leaves) || leaves.length === 0) {
    throw new Error("没有可锚定的记录");
  }

  const layers = [leaves.map(normalizeBytes32)];

  while (layers[layers.length - 1].length > 1) {
    const previous = layers[layers.length - 1];
    const next = [];

    for (let i = 0; i < previous.length; i += 2) {
      const left = previous[i];
      const right = i + 1 < previous.length ? previous[i + 1] : previous[i];
      next.push(hashPair(left, right));
    }

    layers.push(next);
  }

  return {
    root: layers[layers.length - 1][0],
    layers
  };
}

export function getProof(layers, index) {
  if (!Array.isArray(layers) || layers.length === 0 || !Array.isArray(layers[0])) {
    return [];
  }
  if (index < 0 || index >= layers[0].length) {
    return [];
  }

  const proof = [];
  let cursor = index;

  for (let level = 0; level < layers.length - 1; level += 1) {
    const layer = layers[level];
    const siblingIndex = cursor % 2 === 0 ? cursor + 1 : cursor - 1;
    const sibling = siblingIndex < layer.length ? layer[siblingIndex] : layer[cursor];
    proof.push(sibling);
    cursor = Math.floor(cursor / 2);
  }

  return proof;
}

export function expectedProofLength(count) {
  const n = Number(count);
  if (!Number.isInteger(n) || n <= 1) return 0;
  let depth = 0;
  let width = n;
  while (width > 1) {
    width = Math.ceil(width / 2);
    depth += 1;
  }
  return depth;
}

export function computeProofRoot(leaf, proof) {
  if (!Array.isArray(proof)) {
    throw new Error("proof 必须是数组");
  }
  let current = normalizeBytes32(leaf);
  for (let i = 0; i < proof.length; i += 1) {
    current = hashPair(current, proof[i]);
  }
  return current;
}

// 权威本地校验整份批次清单（顺带闭环 KI-15）：
// 校验数量、submissionId 唯一性、重算叶子与 entry.leaf 一致、路径长度匹配树高且 proofRoot === chainBatch.root。
export function verifyBatchManifestLocal(manifest, chainBatch) {
  const entries = Array.isArray(manifest?.entries) ? manifest.entries : [];
  if (!chainBatch || !BYTES32_RE.test(String(chainBatch.root || ""))) {
    return { ok: false, passed: 0, total: entries.length, reason: "链上不存在该批次或批次根无效" };
  }
  const expectedCount = Number(chainBatch.count || 0);
  if (entries.length === 0 || entries.length !== expectedCount) {
    return {
      ok: false,
      passed: 0,
      total: entries.length,
      reason: `清单条目数（${entries.length}）与链上批次记录数（${expectedCount}）不一致`
    };
  }

  const expectedRoot = chainBatch.root.toLowerCase();
  if (
    manifest?.batchId !== undefined &&
    chainBatch?.id !== undefined &&
    Number(manifest.batchId) !== Number(chainBatch.id)
  ) {
    return {
      ok: false,
      passed: 0,
      total: entries.length,
      reason: `清单批次编号（${manifest.batchId}）与链上批次编号（${chainBatch.id}）不一致`
    };
  }
  if (!BYTES32_RE.test(String(manifest?.root || "")) || String(manifest.root).toLowerCase() !== expectedRoot) {
    return {
      ok: false,
      passed: 0,
      total: entries.length,
      reason: "清单顶层批次根与链上批次根不一致"
    };
  }
  if (Number(manifest?.count) !== expectedCount) {
    return {
      ok: false,
      passed: 0,
      total: entries.length,
      reason: `清单顶层计数（${manifest?.count}）与链上批次记录数（${expectedCount}）不一致`
    };
  }
  const wantProofLen = expectedProofLength(expectedCount);
  const seenIds = new Set();
  let passed = 0;
  let firstError = "";

  for (const entry of entries) {
    try {
      const subId = Number(entry.submissionId);
      if (!Number.isInteger(subId) || subId <= 0 || seenIds.has(subId)) {
        if (!firstError) firstError = `存在无效或重复的 submissionId: ${entry.submissionId}`;
        continue;
      }
      seenIds.add(subId);

      if (!Array.isArray(entry.proof) || entry.proof.length !== wantProofLen) {
        if (!firstError) firstError = `条目 #${subId} 的 Merkle 路径长度不正确`;
        continue;
      }

      const recomputedLeaf = submissionLeaf({
        id: entry.submissionId,
        assignmentId: entry.assignmentId,
        fileHash: entry.fileHash,
        submitter: entry.submitter,
        timestamp: entry.timestamp
      });
      if (recomputedLeaf.toLowerCase() !== String(entry.leaf || "").toLowerCase()) {
        if (!firstError) firstError = `条目 #${subId} 的业务字段与叶子哈希不一致`;
        continue;
      }

      const root = computeProofRoot(recomputedLeaf, entry.proof);
      if (root === expectedRoot) {
        passed += 1;
      } else if (!firstError) {
        firstError = `条目 #${subId} 的 Merkle 证明与链上批次根不一致`;
      }
    } catch (err) {
      if (!firstError) firstError = err?.message || "清单条目格式不正确";
    }
  }

  return {
    ok: passed === entries.length && seenIds.size === expectedCount,
    passed,
    total: entries.length,
    reason: firstError
  };
}
