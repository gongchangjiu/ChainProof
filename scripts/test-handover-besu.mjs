import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { Contract, JsonRpcProvider } from 'ethers';
import { startQBFT } from './handover-qbft.mjs';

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
const clients = network.urls.map((url) => new JsonRpcProvider(url, undefined, { cacheTimeout: -1 }));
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
  await network.waitFor(async () => {
    const blocks = await Promise.all(clients.map((rpc) => rpc.getBlock(event.blockNumber)));
    return blocks.every((block) => block?.hash === event.blockHash);
  }, '四节点查询同一高度的区块哈希');
  for (const reader of readers) assert.equal((await reader.getBatch(1)).root, first.root);
  console.log(`四节点核对批次 1：区块 ${event.blockNumber} ${event.blockHash}，根 ${first.root}`);

  await network.stop(0);
  await assert.rejects(fetch(network.urls[0], { signal: AbortSignal.timeout(1500) }));
  const fixture = JSON.parse(await readFile(join(project, 'test/fixtures/handover-v1.json'), 'utf8'));
  const next = await readers[1].connect(anchor.connect(clients[1])).anchorBatch(2, fixture.root, 2, { type: 0 });
  const receipt = await next.wait(1, 55000);
  assert.equal(receipt?.status, 1);
  await network.waitFor(async () => {
    const blocks = await Promise.all(clients.slice(1).map((rpc) => rpc.getBlock(receipt.blockNumber)));
    return blocks.every((block) => block?.hash === receipt.blockHash);
  }, '三个存活节点同步停机后的登记区块');
  for (const reader of readers.slice(1)) {
    assert.equal((await reader.getBatch(2)).root, fixture.root);
    assert(await reader.verifyBatchProof(2, fixture.versions[1].leaf, fixture.versions[1].proof));
  }
  console.log(`停止节点 1 后，节点 2–4 确认批次 2：${next.hash} · 区块 ${receipt.blockNumber} ${receipt.blockHash}`);
} catch (error) {
  await network.reportFailure();
  throw error;
} finally {
  for (const client of clients) client.destroy();
  await network.close();
}
