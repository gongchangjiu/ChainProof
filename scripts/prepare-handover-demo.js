const { execFileSync } = require('node:child_process');
const { randomBytes } = require('node:crypto');
const { readFileSync, writeFileSync } = require('node:fs');
const path = require('node:path');

const root = path.resolve(__dirname, '..');
const rpcUrl = (process.env.HANDOVER_RPC_URL || 'http://127.0.0.1:18545').replace(/\/+$/, '');
const manifest = process.env.HANDOVER_DEPLOYMENT_FILE
  ? path.resolve(root, process.env.HANDOVER_DEPLOYMENT_FILE)
  : path.join(root, 'handover-deployments', 'handoverLocal.json');
const httpPort = process.env.HANDOVER_DEMO_HTTP_PORT || '18080';
const deploymentSetting = process.env.HANDOVER_DEPLOYMENT_FILE
  ? manifest
  : '../handover-deployments/handoverLocal.json';
const sender = '0x3C44CdDdB6a900fa2b585dd299e03d12FA4293BC';
const receiver = '0x90F79bf6EB2c4f870365E785982E1f101E93b906';

async function rpc(method, params = []) {
  let response;
  try {
    response = await fetch(rpcUrl, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ jsonrpc: '2.0', id: 1, method, params }),
      signal: AbortSignal.timeout(10000),
    });
  } catch (error) {
    throw new Error(`无法连接本地链节点 ${rpcUrl}。请先在 GoLand 启动 Handover 1 - Chain。(${error.message})`);
  }
  if (!response.ok) throw new Error(`RPC HTTP ${response.status}`);
  const body = await response.json();
  if (body.error) throw new Error(`${method}: ${body.error.message}`);
  return body.result;
}

function readJson(file) {
  try {
    return JSON.parse(readFileSync(file, 'utf8'));
  } catch {
    return null;
  }
}

async function reusableHandover(manifestFile, genesisHash, chainId, rpcCall = rpc) {
  const previous = readJson(manifestFile);
  if (!previous?.address || previous.genesisHash !== genesisHash || Number(previous.chainId) !== Number(chainId)) return null;
  const code = await rpcCall('eth_getCode', [previous.address, 'latest']);
  return code && code !== '0x' ? previous : null;
}

async function reusableLegacy(manifestFile, handoverAddress, chainId, rpcCall = rpc) {
  const previous = readJson(manifestFile);
  if (!previous?.address || previous.address.toLowerCase() === handoverAddress.toLowerCase()) return null;
  if (previous.rpcUrl !== rpcUrl || Number(previous.chainId) !== Number(chainId)) return null;
  if (!Array.isArray(previous.abi) || !previous.abi.some((item) => item.type === 'function' && item.name === 'getStats')) return null;
  const code = await rpcCall('eth_getCode', [previous.address, 'latest']);
  return code && code !== '0x' ? previous : null;
}

function envValue(existing, key) {
  const match = existing.match(new RegExp(`^${key}=(.*)$`, 'm'));
  return match?.[1]?.trim() || '';
}

function mergeEnv(existing, settings) {
  const managed = new Map(settings.map((line) => {
    const index = line.indexOf('=');
    return [line.slice(0, index), line];
  }));
  const seen = new Set();
  const lines = existing.split(/\r?\n/).filter((line) => line.length > 0).map((line) => {
    const match = line.match(/^([A-Z0-9_]+)=/);
    if (!match || !managed.has(match[1])) return line;
    seen.add(match[1]);
    return managed.get(match[1]);
  });
  for (const [key, line] of managed) {
    if (!seen.has(key)) lines.push(line);
  }
  return lines.join('\n') + '\n';
}

function demoEnvSettings(existing, overrides = {}) {
  const configuredRpc = overrides.rpcUrl || rpcUrl;
  const configuredHttpPort = overrides.httpPort || httpPort;
  const configuredDeployment = overrides.deploymentFile || deploymentSetting;
  return [
    `HTTP_PORT=${configuredHttpPort}`,
    `DATABASE_URL=${envValue(existing, 'DATABASE_URL') || './data/chainproof-handover-demo.db'}`,
    `JWT_SECRET=${envValue(existing, 'JWT_SECRET') || randomBytes(32).toString('hex')}`,
    `HANDOVER_DEPLOYMENT_FILE=${configuredDeployment}`,
    `HANDOVER_RPC_URL=${configuredRpc}`,
    `HANDOVER_SENDER_ADDRESS=${sender}`,
    `HANDOVER_RECEIVER_ADDRESS=${receiver}`,
    `CHAIN_RPC_URL=${configuredRpc}`,
    'INDEXER_ENABLED=true',
    'WEB_ENABLED=true',
    'WEB_DIR=../dist',
  ];
}

async function prepare(deps = {}) {
  const rootDir = deps.rootDir || root;
  const manifestFile = deps.manifestFile || manifest;
  const legacyManifest = deps.legacyManifestFile || path.join(rootDir, 'src', 'deployment.json');
  const envFile = deps.envFile || path.join(rootDir, 'backend', '.env');
  const rpcCall = deps.rpcCall || rpc;
  const log = deps.log || ((message) => console.log(message));
  const npm = deps.npmExecpath ?? process.env.npm_execpath;
  if (!deps.runScript && !npm) {
    throw new Error('请通过 GoLand 的 Handover 2 - Prepare 或 npm run demo:handover:prepare 启动。');
  }
  const run = deps.runScript || ((script) => execFileSync(process.execPath, [npm, 'run', script], {
    cwd: rootDir,
    stdio: 'inherit',
    env: {
      ...process.env,
      HANDOVER_RPC_URL: rpcUrl,
      HANDOVER_DEPLOYMENT_FILE: manifestFile,
      HANDOVER_ADMIN_ADDRESS: '',
      HANDOVER_ANCHOR_ADDRESS: '',
      CHAIN_NAME: 'ChainProof 本地联合网络',
    },
  }));

  const [chainId, genesis] = await Promise.all([
    rpcCall('eth_chainId'),
    rpcCall('eth_getBlockByNumber', ['0x0', false]),
  ]);
  if (!genesis?.hash) throw new Error('无法读取本地链创世区块。');

  let deployment = await reusableHandover(manifestFile, genesis.hash, chainId, rpcCall);
  if (deployment) {
    log(`复用本次链上已部署的 PublicationRegistry：${deployment.address}`);
  } else {
    run('deploy:handover');
    deployment = JSON.parse(readFileSync(manifestFile, 'utf8'));
  }

  writeFileSync(path.join(path.dirname(manifestFile), 'PublicationRegistry.abi'), JSON.stringify(deployment.abi, null, 2) + '\n');
  writeFileSync(path.join(path.dirname(manifestFile), 'trust-demo.json'), JSON.stringify({ ...deployment, sender, receiver }, null, 2) + '\n');

  // 同一节点也部署单方成果留证模块，默认总览与版本交接共享一个 RPC 和本地后端。
  // 必须在前端 build 之前完成两套合约部署与 src/deployment.json 落盘（闭环 KI-13），
  // 确保首次构建出的 dist 已内嵌最新合约地址与 RPC。
  let legacy = await reusableLegacy(legacyManifest, deployment.address, chainId, rpcCall);
  if (legacy) {
    log(`复用本次链上已部署的成果留证合约：${legacy.address}`);
  } else {
    run('deploy:legacy:handover');
    legacy = JSON.parse(readFileSync(legacyManifest, 'utf8'));
  }

  run('build');

  let existing = '';
  try { existing = readFileSync(envFile, 'utf8'); } catch {}
  writeFileSync(envFile, mergeEnv(existing, demoEnvSettings(existing)), { mode: 0o600 });
  log('已准备统一的本地演示配置，保留已有数据库地址和 JWT 密钥。');
  log(`统一 RPC：${rpcUrl} · 成果留证合约：${legacy.address} · 版本交接合约：${deployment.address}`);
  log('Remix 可选版本合约 ABI：handover-deployments/PublicationRegistry.abi');
  log('使用默认演示钱包时，独立核验可选 handover-deployments/trust-demo.json。');
  log('请保持节点运行，在 GoLand 启动 Handover 3 - Backend。');
}

module.exports = { demoEnvSettings, envValue, mergeEnv, prepare, reusableHandover, reusableLegacy };

if (require.main === module) {
  prepare().catch((error) => {
    console.error(`准备科研交接演示失败：${error.message}`);
    process.exitCode = error.status || 1;
  });
}
