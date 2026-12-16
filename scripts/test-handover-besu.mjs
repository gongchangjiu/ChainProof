import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { Contract, FetchRequest, JsonRpcProvider, keccak256, toQuantity } from 'ethers';
import { startQBFT, waitFor, withDeadline } from './handover-qbft.mjs';

const project = fileURLToPath(new URL('../', import.meta.url));
const hardhat = join(project, 'node_modules', 'hardhat', 'internal', 'cli', 'bootstrap.js');

function run(args, env) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, args, { cwd: project, env, stdio: 'inherit', windowsHide: true });
    child.once('error', reject);
    child.once('close', (code) => code === 0 ? resolve() : reject(new Error(`命令退出码 ${code}: ${args.at(0)}`)));
  });
}

const network = await startQBFT();
const clients = network.urls.map((url) => {
  const request = new FetchRequest(url);
  request.timeout = 5000;
  return new JsonRpcProvider(request, undefined, { cacheTimeout: -1 });
});
const nodeIndexes = clients.map((_, index) => index);
const survivors = nodeIndexes.slice(1);
const getBlock = (index, height, signal) => network.rpc(index, 'eth_getBlockByNumber', [height, false], signal);
const getReceipt = (index, hash, signal) => network.rpc(index, 'eth_getTransactionReceipt', [hash], signal);
let transactionHash;
let stage = '合约部署和批次 1 流程';
try {
  const { administrator, anchor, sender, receiver } = network.wallets;
  const manifest = join(network.directory, 'deployment.json');
  await run([hardhat, 'run', 'scripts/deploy-handover.js', '--network', 'handoverBesu'], {
    ...process.env,
    HANDOVER_RPC_URL: network.urls[0],
    HANDOVER_CHAIN_ID: network.chainId.toString(),
    HANDOVER_DEPLOYMENT_FILE: manifest,
    HANDOVER_DEPLOYER_KEY: administrator.privateKey,
    HANDOVER_ADMIN_ADDRESS: administrator.address,
    HANDOVER_ANCHOR_ADDRESS: anchor.address,
  });
  await run(['scripts/test-handover-flow.mjs'], {
    ...process.env,
    HANDOVER_E2E_RPC: network.urls[0],
    HANDOVER_E2E_VERIFY_RPC: network.urls[1],
    HANDOVER_E2E_DEPLOYMENT: manifest,
    HANDOVER_E2E_SENDER_KEY: sender.privateKey,
    HANDOVER_E2E_RECEIVER_KEY: receiver.privateKey,
    HANDOVER_E2E_ANCHOR_KEY: anchor.privateKey,
  });
  const deployment = JSON.parse(await readFile(manifest, 'utf8'));
  const readers = clients.map((rpc) => new Contract(deployment.address, deployment.abi, rpc));
  const first = await readers[0].getBatch(1);
  const [event] = await readers[0].queryFilter(readers[0].filters.BatchAnchored(1), deployment.deploymentBlock);
  assert(first.count === 2n && event, 'first batch was not committed');
  transactionHash = event.transactionHash;
  stage = '四节点核对批次 1';
  await withDeadline(stage, network.startupTimeoutMs, (signal) => waitFor(async () => {
    const blocks = await Promise.all(nodeIndexes.map((index) => getBlock(index, toQuantity(event.blockNumber), signal)));
    if (!blocks.every((block) => block?.hash === event.blockHash)) return false;
    const batches = await Promise.all(readers.map((reader) => reader.getBatch(1)));
    return batches.every((batch) => batch.root === first.root);
  }, signal));
  console.log(`四节点核对批次 1：区块 ${event.blockNumber} ${event.blockHash}，根 ${first.root}`);

  const fixture = JSON.parse(await readFile(join(project, 'test/fixtures/handover-v1.json'), 'utf8'));
  transactionHash = undefined;
  await withDeadline('停机恢复和批次 2 确认', network.recoveryTimeoutMs, async (signal) => {
    stage = '停止节点 1';
    await network.stop(0);
    await assert.rejects(network.rpc(0, 'eth_blockNumber', [], signal));

    stage = '等待三个存活节点在停机后共同出块';
    const startingHeight = await waitFor(async () => {
      const heights = await Promise.all(survivors.map(async (index) =>
        BigInt(await network.rpc(index, 'eth_blockNumber', [], signal))));
      return heights.reduce((highest, height) => height > highest ? height : highest);
    }, signal);
    const recoveryHeight = startingHeight + 1n;
    const recoveredBlock = await waitFor(async () => {
      const blocks = await Promise.all(survivors.map((index) => getBlock(index, toQuantity(recoveryHeight), signal)));
      const hash = blocks[0]?.hash;
      return hash && blocks.every((block) => block?.hash === hash) && blocks[0];
    }, signal);
    console.log(`节点 1 已停止，节点 2–4 共同出块 ${recoveryHeight} ${recoveredBlock.hash}`);

    stage = '通过节点 2 提交批次 2';
    const signer = anchor.connect(clients[1]);
    const request = await readers[1].anchorBatch.populateTransaction(2, fixture.root, 2, { type: 0 });
    const rawTransaction = await signer.signTransaction(await signer.populateTransaction(request));
    signal.throwIfAborted();
    transactionHash = keccak256(rawTransaction);
    const submittedHash = await network.rpc(1, 'eth_sendRawTransaction', [rawTransaction], signal);
    assert.equal(submittedHash, transactionHash);

    stage = '等待节点 2 的批次 2 回执';
    const receipt = await waitFor(() => getReceipt(1, transactionHash, signal), signal);
    assert.equal(receipt.status, '0x1', '批次 2 登记交易执行失败');
    assert(BigInt(receipt.blockNumber) > recoveryHeight, '批次 2 未登记在恢复后的新区块');

    stage = '核对三个存活节点的批次 2 回执、区块和合约状态';
    await waitFor(async () => {
      const confirmations = await Promise.all(survivors.map(async (index) => {
        const [localReceipt, block] = await Promise.all([
          getReceipt(index, transactionHash, signal), getBlock(index, receipt.blockNumber, signal),
        ]);
        if (localReceipt?.status !== '0x1' || localReceipt.blockHash !== receipt.blockHash ||
          localReceipt.blockNumber !== receipt.blockNumber || block?.hash !== receipt.blockHash) return false;
        const [batch, proof] = await Promise.all([
          readers[index].getBatch(2), readers[index].verifyBatchProof(2, fixture.versions[1].leaf, fixture.versions[1].proof),
        ]);
        return batch.root === fixture.root && batch.count === 2n && batch.anchor === anchor.address && proof;
      }));
      return confirmations.every(Boolean);
    }, signal);
    console.log(`停止节点 1 后，节点 2–4 确认批次 2：${transactionHash} · 区块 ${BigInt(receipt.blockNumber)} ${receipt.blockHash}`);
  });
} catch (error) {
  console.error(`Besu 测试失败阶段：${stage}`);
  await network.reportFailure(transactionHash);
  throw error;
} finally {
  for (const client of clients) client.destroy();
  await network.close();
}
