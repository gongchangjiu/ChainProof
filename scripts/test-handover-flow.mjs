import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { setTimeout as delay } from 'node:timers/promises';
import { Contract, JsonRpcProvider } from 'ethers';
import { deliveryDigest, pdfHash, proofRoot, verifyVersion } from '../src/lib/handover.mjs';

const project = fileURLToPath(new URL('../', import.meta.url));
const backend = join(project, 'backend');
const hardhat = join(project, 'node_modules', 'hardhat', 'internal', 'cli', 'bootstrap.js');
const deliveryTypes = { Delivery: [
  ['workId', 'bytes32'], ['versionNo', 'uint256'], ['parentCommitment', 'bytes32'], ['pdfSha256', 'bytes32'],
  ['metadataHash', 'bytes32'], ['sender', 'address'], ['receiver', 'address'],
].map(([name, type]) => ({ name, type })) };
const receiptTypes = { Receipt: [{ name: 'deliveryDigest', type: 'bytes32' }] };

async function freePort() {
  const server = createServer().listen(0, '127.0.0.1');
  await once(server, 'listening');
  const { port } = server.address();
  server.close();
  await once(server, 'close');
  return port;
}

function start(command, args, options) {
  const child = spawn(command, args, { ...options, stdio: ['ignore', 'pipe', 'pipe'], windowsHide: true });
  let output = '';
  for (const stream of [child.stdout, child.stderr]) {
    stream.on('data', (chunk) => { output = (output + chunk).slice(-18000); });
  }
  const done = new Promise((resolve) => {
    child.once('error', (error) => resolve({ code: -1, output: `${output}\n${error.message}` }));
    child.once('close', (code) => resolve({ code, output }));
  });
  return { child, done, output: () => output };
}

async function run(command, args, options) {
  const { code, output } = await start(command, args, options).done;
  assert.equal(code, 0, `${command} ${args.join(' ')}\n${output}`);
  return output.trim();
}

async function stop(process) {
  if (!process) return;
  if (process.child.exitCode === null && process.child.signalCode === null) process.child.kill();
  await process.done;
}

async function waitFor(url, process, posted) {
  for (let attempt = 0; attempt < 60; attempt++) {
    if (process.child.exitCode !== null) throw new Error(process.output());
    try {
      const response = await fetch(url, { ...posted, signal: AbortSignal.timeout(800) });
      if (response.ok) return;
    } catch {
      // The child has not opened the listening socket yet.
    }
    await delay(150);
  }
  throw new Error(`Service did not become ready at ${url}\n${process.output()}`);
}

const directory = await mkdtemp(join(tmpdir(), 'chainproof-handover-flow-'));
const nodePort = await freePort();
const httpPort = await freePort();
const rpcURL = `http://127.0.0.1:${nodePort}`;
const apiURL = `http://127.0.0.1:${httpPort}/api/v1`;
const manifest = join(directory, 'deployment.json');
const executable = join(directory, process.platform === 'win32' ? 'chainproof.exe' : 'chainproof');
const rpc = new JsonRpcProvider(rpcURL);
let node;
let app;

async function request(path, { token, body, form, status = 200 } = {}) {
  const headers = token ? { Authorization: `Bearer ${token}` } : {};
  if (body) headers['Content-Type'] = 'application/json';
  const response = await fetch(`${apiURL}${path}`, {
    method: body || form ? 'POST' : 'GET', headers, body: form || (body && JSON.stringify(body)),
    signal: AbortSignal.timeout(12000),
  });
  const content = Buffer.from(await response.arrayBuffer());
  assert.equal(response.status, status, `${path}: ${content.toString()}`);
  if (response.headers.get('Content-Type').includes('application/pdf')) return content;
  const json = JSON.parse(content.toString());
  return json.data ?? json;
}

async function login(wallet) {
  const { address } = wallet;
  const { message } = await request('/auth/nonce', { body: { address } });
  return (await request('/auth/login', { body: { address, signature: await wallet.signMessage(message) } })).token;
}

async function upload(token, bytes, workId) {
  const form = new FormData();
  form.set('title', '联合课题交付演示');
  form.set('changeNote', workId ? '修订实验表格' : '首版');
  form.set('file', new Blob([bytes], { type: 'application/pdf' }), 'paper.pdf');
  if (workId) form.set('workId', workId);
  return request('/handover/versions', { token, form, status: 201 });
}

try {
  await run('go', ['build', '-o', executable, './cmd/server'], { cwd: backend });
  node = start(process.execPath, [hardhat, 'node', '--hostname', '127.0.0.1', '--port', String(nodePort)], { cwd: project });
  await waitFor(rpcURL, node, { method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: '{"jsonrpc":"2.0","id":1,"method":"eth_chainId","params":[]}' });
  await run(process.execPath, [hardhat, 'run', 'scripts/deploy-handover.js', '--network', 'handoverLocal'], {
    cwd: project, env: { ...process.env, HANDOVER_RPC_URL: rpcURL, HANDOVER_DEPLOYMENT_FILE: manifest,
      HANDOVER_ADMIN_ADDRESS: '', HANDOVER_ANCHOR_ADDRESS: '' },
  });
  const deployment = JSON.parse(await readFile(manifest, 'utf8'));
  const sender = await rpc.getSigner(2);
  const receiver = await rpc.getSigner(3);
  const anchor = await rpc.getSigner(deployment.anchor);
  app = start(executable, [], { cwd: directory, env: {
    ...process.env, HTTP_PORT: String(httpPort), DATABASE_URL: join(directory, 'handover.db'), CHAIN_RPC_URL: rpcURL,
    CONTRACT_ABI_PATH: join(project, 'src', 'deployment.json'), INDEXER_ENABLED: 'false', REDIS_ADDR: '', WEB_ENABLED: 'false',
    HANDOVER_DEPLOYMENT_FILE: manifest, HANDOVER_RPC_URL: rpcURL, HANDOVER_SENDER_ADDRESS: sender.address,
    HANDOVER_RECEIVER_ADDRESS: receiver.address, JWT_SECRET: 'local-isolated-test-only',
  } });
  await waitFor(`${apiURL}/health`, app);
  const senderToken = await login(sender);
  const receiverToken = await login(receiver);
  const anchorToken = await login(anchor);
  const { domain } = await request('/handover', { token: senderToken });
  const fixture = JSON.parse(await readFile(join(project, 'test', 'fixtures', 'handover-v1.json'), 'utf8'));
  const original = Buffer.from(fixture.versions[0].pdf);
  const revision = Buffer.from(fixture.versions[1].pdf);
  const v1 = await upload(senderToken, original);
  const v1Path = `/handover/versions/${v1.id}`;
  const send1 = await sender.signTypedData(domain, deliveryTypes, v1.delivery);
  const v1Sent = await request(`${v1Path}/delivery`, { token: senderToken, body: { signature: send1 } });
  const v2 = await upload(senderToken, revision, v1.delivery.workId);
  assert.equal(v2.delivery.parentCommitment, v1Sent.commitment);
  const v2Path = `/handover/versions/${v2.id}`;
  const send2 = await sender.signTypedData(domain, deliveryTypes, v2.delivery);
  await request(`${v2Path}/delivery`, { token: senderToken, body: { signature: send2 } });
  const received = await request(`${v2Path}/file`, { token: receiverToken });
  assert.equal(pdfHash(received), v2.delivery.pdfSha256);
  const receipt = await receiver.signTypedData(domain, receiptTypes, { deliveryDigest: deliveryDigest(domain, v2.delivery) });
  await request(`${v2Path}/receipt`, { token: receiverToken, body: { signature: receipt } });
  const batch = await request('/handover/batches', { token: anchorToken, body: { versionIds: [v1.id, v2.id] } });
  const registry = new Contract(deployment.address, deployment.abi, anchor);
  const tx = await registry.anchorBatch(batch.batchId, batch.root, batch.count);
  await tx.wait();
  const confirm = `/handover/batches/${batch.batchId}/confirm`;
  await request(confirm, { token: anchorToken, body: { txHash: tx.hash } });
  await request(confirm, { token: anchorToken, body: { txHash: tx.hash } });
  const credentials = await Promise.all([v1Path, v2Path].map((path) =>
    request(`${path}/credential`, { token: receiverToken })));
  for (const credential of credentials) {
    const result = verifyVersion(credential.domain, credential.delivery, credential.senderSignature, credential.receiverSignature);
    assert.equal(result.commitment, credential.versionCommitment);
    assert.equal(proofRoot(result.leaf, credential.proof), batch.root);
    assert.equal(await registry.verifyBatchProof(batch.batchId, result.leaf, credential.proof), true);
  }
  assert.equal(credentials[0].receiverSignature, null);
  assert.equal(credentials[1].receiverSignature, receipt);
  console.log(`交付两版、签收 v2、登记批次、幂等确认、导出两份凭证：通过 · ${tx.hash}`);
} catch (error) {
  if (app) console.error(app.output());
  throw error;
} finally {
  rpc.destroy();
  await stop(app);
  await stop(node);
  await rm(directory, { recursive: true, force: true, maxRetries: 5 });
}
