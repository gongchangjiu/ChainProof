import { Interface, ZeroAddress, ZeroHash, isHexString, toQuantity } from 'ethers';
import {
  finalizeVersionProof,
  metadataHash,
  pdfHashAsync,
  proofRoot,
  verifyDeliverySignature,
} from './handover.mjs';

const registry = new Interface([
  'event BatchAnchored(uint256 indexed batchId, bytes32 indexed root, uint32 count, address indexed anchor)',
  'function getBatch(uint256) view returns (bytes32 root, uint32 count, address anchor)',
]);
const checksPending = () => ({ status: 'unavailable', message: '缺少完成该项核验所需的证据。' });
const same = (left, right) => typeof left === 'string' && typeof right === 'string' && left.toLowerCase() === right.toLowerCase();
const uint = (value) => typeof value === 'string' && value.length <= 78 && /^[1-9]/.test(value) && !/[^0-9]/.test(value) && BigInt(value) < (1n << 256n);
const address = (value) => isHexString(value, 20) && !same(value, ZeroAddress);
const hash = (value) => isHexString(value, 32) && !same(value, ZeroHash);

class EvidenceMismatch extends Error {}

function requireMatch(matches, message) {
  if (!matches) throw new EvidenceMismatch(message);
}

function result(status, message) {
  return { status, message };
}

function validTrust(trust) {
  return trust?.schemaVersion === 1 && uint(trust.chainId) && address(trust.address) &&
    hash(trust.genesisHash) && hash(trust.deploymentTxHash) && hash(trust.deploymentBlockHash) &&
    Number.isSafeInteger(trust.deploymentBlock) && trust.deploymentBlock > 0 &&
    address(trust.sender) && address(trust.receiver) && !same(trust.sender, trust.receiver);
}

function checkLocalSignatures(credential, trust, checks) {
  const { domain, delivery, title, changeNote } = credential;
  requireMatch(domain?.name === 'ChainProof Handover' && domain.version === '1' && domain.chainId === trust.chainId &&
    same(domain.verifyingContract, trust.address) && same(credential.genesisHash, trust.genesisHash), '凭证与受信部署或签名域不一致。');
  requireMatch(same(delivery?.sender, trust.sender) && same(delivery.receiver, trust.receiver), '交付方或接收方与受信配置不一致。');
  requireMatch(delivery.versionNo === '1' || delivery.versionNo === '2', '当前协议只核验课程范围内的 v1 与 v2。');

  try {
    requireMatch(same(metadataHash(title, changeNote), delivery.metadataHash), '标题或修订说明与签名摘要不一致。');
  } catch {
    checks.metadata = result('mismatch', '元数据不是规范字段，或与签名摘要不一致。');
    return null;
  }
  checks.metadata = result('verified', '标题和修订说明与签名摘要一致。');

  let deliveryState;
  try {
    deliveryState = verifyDeliverySignature(domain, delivery, credential.senderSignature);
  } catch {
    checks.delivery = result('mismatch', '交付签名与指定版本或交付钱包不一致。');
    return null;
  }
  checks.delivery = result('verified', '交付钱包签署了这一版本。');

  if (delivery.versionNo === '1') {
    if (credential.receiverSignature !== null) {
      checks.receipt = result('mismatch', 'v1 的冻结快照不得包含签收签名。');
      return null;
    }
    checks.receipt = result('not_applicable', 'v1 只登记交付声明。');
    return finalizeVersionProof(deliveryState, delivery, null);
  }

  let proof;
  try {
    requireMatch(isHexString(credential.receiverSignature, 65), '缺少签收签名。');
    proof = finalizeVersionProof(deliveryState, delivery, credential.receiverSignature);
  } catch {
    checks.receipt = result('mismatch', '缺少有效签收签名，或签名与接收钱包不一致。');
    return null;
  }
  checks.receipt = result('verified', '接收钱包签收了这一版本。');
  return proof;
}

function checkInclusion(credential, version) {
  requireMatch(credential.count === 2 && Array.isArray(credential.proof) && credential.proof.length === 1 &&
    isHexString(credential.proof[0], 32) && same(version.commitment, credential.versionCommitment) &&
    same(version.leaf, credential.leaf) && same(proofRoot(version.leaf, credential.proof), credential.root), '版本承诺或两叶批次的 Merkle 证明不一致。');
}

function httpRPC(value) {
  const endpoint = new URL(value);
  if (!['http:', 'https:'].includes(endpoint.protocol) || endpoint.username || endpoint.password) {
    throw new Error('请选择可信的 HTTP 或 HTTPS 只读 RPC。');
  }
  return async (method, params) => {
    const response = await fetch(endpoint, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, cache: 'no-store',
      body: JSON.stringify({ jsonrpc: '2.0', id: 1, method, params }), signal: AbortSignal.timeout(6000),
    });
    if (!response.ok) throw new Error('RPC 请求失败。');
    const payload = await response.json();
    if (payload.error || !Object.hasOwn(payload, 'result')) throw new Error('RPC 未提供可核验的数据。');
    return payload.result;
  };
}

function canonicalParamKey(value) {
  if (value === null || typeof value !== 'object') {
    return JSON.stringify(value);
  }
  if (Array.isArray(value)) {
    return `[${value.map(canonicalParamKey).join(',')}]`;
  }
  const keys = Object.keys(value).sort();
  return `{${keys.map((k) => `${JSON.stringify(k)}:${canonicalParamKey(value[k])}`).join(',')}}`;
}

// 单次核验内的并发去重 RPC 缓存：仅缓存进行中与成功结果，失败结果立即移除，不跨分支污染错误分类。
function createCachedRPC(baseRpc) {
  const cache = new Map();
  return (method, params = []) => {
    const key = `${method}:${canonicalParamKey(params)}`;
    const existing = cache.get(key);
    if (existing) return existing;
    const promise = Promise.resolve()
      .then(() => baseRpc(method, params))
      .catch((error) => {
        if (cache.get(key) === promise) {
          cache.delete(key);
        }
        throw error;
      });
    cache.set(key, promise);
    return promise;
  };
}

async function readChain(trust, rpc) {
  const [chainID, genesis, deploymentReceipt, deploymentBlock] = await Promise.all([
    rpc('eth_chainId', []),
    rpc('eth_getBlockByNumber', ['0x0', false]),
    rpc('eth_getTransactionReceipt', [trust.deploymentTxHash]),
    rpc('eth_getBlockByNumber', [toQuantity(trust.deploymentBlock), false]),
  ]);
  if (!chainID || BigInt(chainID).toString() !== trust.chainId || !same(genesis?.hash, trust.genesisHash)) {
    throw new Error('RPC 当前网络与受信创世区块不一致。');
  }
  if (!deploymentReceipt || BigInt(deploymentReceipt.status) !== 1n ||
      BigInt(deploymentReceipt.blockNumber) !== BigInt(trust.deploymentBlock) ||
      !same(deploymentReceipt.transactionHash, trust.deploymentTxHash) ||
      !same(deploymentReceipt.contractAddress, trust.address) ||
      !same(deploymentReceipt.blockHash, trust.deploymentBlockHash) || !same(deploymentBlock?.hash, trust.deploymentBlockHash)) {
    throw new Error('该 RPC 未提供匹配的受信合约部署记录。');
  }
}

async function readAnchor(credential, trust, rpc) {
  const { txHash, blockNumber, blockHash, batchId, root, count, anchor, logIndex, blockTimestamp } = credential;
  requireMatch(hash(txHash) && hash(blockHash) && hash(root) && address(anchor) && uint(batchId) && uint(blockNumber) &&
    BigInt(blockNumber) >= BigInt(trust.deploymentBlock) && Number.isSafeInteger(logIndex) && logIndex >= 0 &&
    Number.isSafeInteger(blockTimestamp) && blockTimestamp > 0, '凭证的链上定位字段无效。');

  // 并行发出回执查询、合约历史状态查询与区块头确认（压缩为 1 轮 RPC），
  // 但使用 Promise.allSettled 按原顺序优先校验回执与日志，避免被篡改的 blockHash 触发 eth_call 报错后被误降级为 unavailable。
  const [receiptRes, stateRes, blockRes, deploymentBlockRes] = await Promise.allSettled([
    rpc('eth_getTransactionReceipt', [txHash]),
    rpc('eth_call', [
      { to: trust.address, data: registry.encodeFunctionData('getBatch', [batchId]) }, { blockHash, requireCanonical: true },
    ]),
    rpc('eth_getBlockByNumber', [toQuantity(blockNumber), false]),
    rpc('eth_getBlockByNumber', [toQuantity(trust.deploymentBlock), false]),
  ]);

  if (receiptRes.status === 'rejected') throw receiptRes.reason;
  const receipt = receiptRes.value;
  if (!receipt) throw new Error('交易暂无回执，可能仍待确认。');
  requireMatch(BigInt(receipt.status) === 1n && same(receipt.transactionHash, txHash) &&
    same(receipt.blockHash, blockHash) && BigInt(receipt.blockNumber).toString() === blockNumber, '凭证与成功的链上交易回执不一致。');
  const relevant = receipt.logs?.filter((log) => same(log.address, trust.address) && !log.removed &&
    same(log.blockHash, blockHash) && same(log.transactionHash, txHash) && BigInt(log.blockNumber).toString() === blockNumber &&
    BigInt(log.logIndex) === BigInt(logIndex));
  let event;
  if (relevant?.length === 1) {
    try { event = registry.parseLog(relevant[0]); } catch { /* An invalid event is a mismatch. */ }
  }
  requireMatch(event?.name === 'BatchAnchored' && event.args.batchId === BigInt(batchId) && same(event.args.root, root) &&
    event.args.count === BigInt(count) && same(event.args.anchor, anchor), '交易日志与预期的批次登记不一致。');
  if (stateRes.status === 'rejected') throw stateRes.reason;
  const batch = registry.decodeFunctionResult('getBatch', stateRes.value);
  requireMatch(same(batch.root, root) && batch.count === BigInt(count) && same(batch.anchor, anchor), '合约批次数据与凭证不一致。');
  if (blockRes.status === 'rejected') throw blockRes.reason;
  if (deploymentBlockRes.status === 'rejected') throw deploymentBlockRes.reason;
  const block = blockRes.value;
  const deploymentBlock = deploymentBlockRes.value;
  if (!same(deploymentBlock?.hash, trust.deploymentBlockHash) || !same(block?.hash, blockHash)) {
    throw new Error('RPC 无法确认部署区块和登记区块仍在当前链上。');
  }
  requireMatch(BigInt(block.number).toString() === blockNumber && Number(BigInt(block.timestamp)) === blockTimestamp, '区块时间或高度与凭证不一致。');
  return blockTimestamp;
}

function failure(error, fallback) {
  return error instanceof EvidenceMismatch ? result('mismatch', error.message) : result('unavailable', fallback);
}

export async function verifyHandover({ pdf, credential, trust, rpcUrl, parentCredential, rpc }) {
  const checks = Object.fromEntries(['file', 'metadata', 'delivery', 'receipt', 'parent', 'anchor'].map((key) => [key, checksPending()]));
  const report = (blockTimestamp) => ({
    status: Object.values(checks).some((item) => item.status === 'mismatch') ? 'mismatch'
      : Object.values(checks).some((item) => item.status === 'unavailable') ? 'unavailable' : 'verified',
    checks, blockTimestamp,
  });
  if (!validTrust(trust) || credential?.schemaVersion !== 1) {
    checks.anchor = result('unavailable', '请选择受信配置和支持的第 1 版凭证。');
    return report();
  }
  if (pdf instanceof Uint8Array) {
    const computedHash = await pdfHashAsync(pdf);
    checks.file = same(computedHash, credential.delivery?.pdfSha256)
      ? result('verified', 'PDF 字节与登记版本摘要一致。') : result('mismatch', 'PDF SHA-256 与凭证不一致。');
  }

  let version;
  try {
    version = checkLocalSignatures(credential, trust, checks);
  } catch (error) {
    checks.delivery = failure(error, '无法读取交付声明。');
  }
  if (!version) return report();

  let candidateParent;
  if (credential.delivery.versionNo === '1') {
    checks.parent = result('not_applicable', 'v1 为首个版本。');
  } else if (parentCredential) {
    try {
      requireMatch(parentCredential.schemaVersion === 1 && parentCredential.delivery?.versionNo === '1' &&
        same(parentCredential.delivery.workId, credential.delivery.workId), '父版凭证的作品编号或版本不符。');
      const parent = checkLocalSignatures(parentCredential, trust, {});
      requireMatch(parent && same(parent.commitment, credential.delivery.parentCommitment), '父版凭证与 v2 声明的父承诺不一致。');
      requireMatch(parentCredential.batchId === credential.batchId && same(parentCredential.root, credential.root),
        'v1 与 v2 必须登记在同一个批次并使用同一个 Merkle 根。');
      requireMatch(!same(parent.leaf, version.leaf) && same(parentCredential.proof?.[0], version.leaf) &&
        same(credential.proof?.[0], parent.leaf), '两份凭证的 Merkle 路径必须分别包含另一版本的叶子。');
      checkInclusion(parentCredential, parent);
      candidateParent = parentCredential;
    } catch (error) {
      checks.parent = failure(error, '无法读取父版凭证。');
    }
  } else {
    checks.parent = result('unavailable', 'v2 已声明父承诺，提供 v1 凭证即可复核父版登记。');
  }

  let timestamp;
  try {
    checkInclusion(credential, version);
    const read = createCachedRPC(rpc || httpRPC(rpcUrl));
    const [chainOutcome, anchorOutcome] = await Promise.allSettled([
      readChain(trust, read),
      readAnchor(credential, trust, read),
    ]);
    if (chainOutcome.status === 'rejected') throw chainOutcome.reason;
    if (anchorOutcome.status === 'rejected') throw anchorOutcome.reason;
    timestamp = anchorOutcome.value;
    checks.anchor = result('verified', '证明与受信合约中的批次、交易及登记区块一致。');
    if (candidateParent) {
      try {
        await readAnchor(candidateParent, trust, read);
        checks.parent = result('verified', 'v2 引用的 v1 承诺与两版在同一批次的登记均已核实。');
      } catch (error) {
        checks.parent = failure(error, '当前 RPC 无法核对父版登记。');
      }
    }
  } catch (error) {
    checks.anchor = failure(error, '无法通过所选 RPC 核验登记。请检查网络、部署与交易状态。');
  }
  return report(timestamp);
}
