import { isHexString, ZeroAddress, ZeroHash } from 'ethers';

export function sameHex(value, expected) {
  return typeof value === 'string' && value.length > 0 && typeof expected === 'string' && value.toLowerCase() === expected.toLowerCase();
}

export async function findAnchoredTransaction(contract, target, { anchor, deploymentBlock }) {
  let onChain;
  try {
    onChain = await contract.getBatch(target.batchId);
  } catch (failure) {
    if (failure.code === 'BAD_DATA' || failure.code === 'CALL_EXCEPTION') {
      throw new Error('钱包当前 RPC 无法读取交付登记合约，请在钱包中选择交付链的 RPC。');
    }
    throw failure;
  }
  if (onChain.count === 0n && sameHex(onChain.root, ZeroHash) && sameHex(onChain.anchor, ZeroAddress)) return '';
  if (!sameHex(onChain.root, target.root) || onChain.count !== BigInt(target.count) || !sameHex(onChain.anchor, anchor)) {
    throw new Error('链上批次与待确认批次不一致，请核对钱包的交付链 RPC。');
  }
  const filter = contract.filters.BatchAnchored(target.batchId, target.root, null, anchor);
  const startBlock = Number(deploymentBlock ?? 0);
  let match = null;
  const latestBlockNum = await contract.runner?.provider?.getBlockNumber?.().catch?.(() => null)
    ?? await contract.runner?.getBlockNumber?.().catch?.(() => null);
  if (Number.isInteger(latestBlockNum) && latestBlockNum >= startBlock) {
    const windowSize = 2000;
    for (let to = latestBlockNum; to >= startBlock; to -= windowSize) {
      const from = Math.max(startBlock, to - windowSize + 1);
      const events = await contract.queryFilter(filter, from, to);
      const found = events.find((event) => event.args?.count === BigInt(target.count));
      if (found) {
        match = found;
        break;
      }
    }
  } else {
    const events = await contract.queryFilter(filter, startBlock, 'latest');
    match = events.find((event) => event.args?.count === BigInt(target.count));
  }
  if (!isHexString(match?.transactionHash, 32)) {
    throw new Error('批次已上链，但 RPC 未返回登记事件。可粘贴钱包中的交易哈希进行确认。');
  }
  return match.transactionHash;
}

export async function inspectAnchorTransaction(provider, contract, target, deployment, hash) {
  const anchoredHash = await findAnchoredTransaction(contract, target, deployment);
  if (anchoredHash) return { state: 'anchored', hash: anchoredHash };
  if (!hash) return { state: 'none' };
  if (!isHexString(hash, 32)) throw new Error('本地交易哈希无效，请核对钱包的交易记录。');

  const [receipt, transaction] = await Promise.all([
    provider.getTransactionReceipt(hash),
    provider.getTransaction(hash)
  ]);
  if (receipt === null && transaction === null) return { state: 'missing' };
  if ((receipt !== null && !sameHex(receipt?.hash, hash)) || (transaction !== null && !sameHex(transaction?.hash, hash))) {
    throw new Error('钱包 RPC 返回了与本地哈希不一致的交易数据。');
  }
  if (transaction && (receipt === null || transaction.blockNumber === null)) return { state: 'pending' };
  if (receipt?.status === 0) return { state: 'failed' };
  return { state: 'unverified' };
}
