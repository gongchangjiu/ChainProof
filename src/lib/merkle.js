import { AbiCoder, concat, keccak256 } from "ethers";

const coder = AbiCoder.defaultAbiCoder();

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
  return BigInt(a) <= BigInt(b)
    ? keccak256(concat([a, b]))
    : keccak256(concat([b, a]));
}

export function buildMerkleTree(leaves) {
  if (!Array.isArray(leaves) || leaves.length === 0) {
    throw new Error("没有可锚定的记录");
  }

  const layers = [leaves.slice()];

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
