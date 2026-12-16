const { execFileSync } = require('node:child_process');
const { randomBytes } = require('node:crypto');
const { readFileSync, writeFileSync } = require('node:fs');
const path = require('node:path');

const root = path.resolve(__dirname, '..');
const rpcUrl = 'http://127.0.0.1:18545';
const manifest = path.join(root, 'handover-deployments', 'handoverLocal.json');
const sender = '0x3C44CdDdB6a900fa2b585dd299e03d12FA4293BC';
const receiver = '0x90F79bf6EB2c4f870365E785982E1f101E93b906';

function prepare() {
  // GoLand starts this entry point as an npm run configuration.
  const npm = process.env.npm_execpath;
  if (!npm) throw new Error('请通过 GoLand 的 Handover 2 - Prepare 或 npm run demo:handover:prepare 启动。');
  const run = (script) => execFileSync(process.execPath, [npm, 'run', script], {
    cwd: root,
    stdio: 'inherit',
    env: {
      ...process.env,
      HANDOVER_RPC_URL: rpcUrl,
      HANDOVER_DEPLOYMENT_FILE: manifest,
      HANDOVER_ADMIN_ADDRESS: '',
      HANDOVER_ANCHOR_ADDRESS: '',
    },
  });
  run('deploy:handover');
  run('build');

  const deployment = JSON.parse(readFileSync(manifest, 'utf8'));
  writeFileSync(path.join(path.dirname(manifest), 'PublicationRegistry.abi'), JSON.stringify(deployment.abi, null, 2) + '\n');
  writeFileSync(path.join(path.dirname(manifest), 'trust-demo.json'), JSON.stringify({ ...deployment, sender, receiver }, null, 2) + '\n');

  const settings = [
    'HTTP_PORT=8080',
    'DATABASE_URL=./data/chainproof-handover-demo.db',
    `JWT_SECRET=${randomBytes(32).toString('hex')}`,
    'HANDOVER_DEPLOYMENT_FILE=../handover-deployments/handoverLocal.json',
    `HANDOVER_RPC_URL=${rpcUrl}`,
    `HANDOVER_SENDER_ADDRESS=${sender}`,
    `HANDOVER_RECEIVER_ADDRESS=${receiver}`,
    `CHAIN_RPC_URL=${rpcUrl}`,
    'INDEXER_ENABLED=false',
    'WEB_ENABLED=true',
    'WEB_DIR=../dist',
  ];
  try {
    writeFileSync(path.join(root, 'backend', '.env'), settings.join('\n') + '\n', { flag: 'wx', mode: 0o600 });
    console.log('已生成科研交接演示的本地配置。');
  } catch (error) {
    if (error.code !== 'EEXIST') throw error;
    console.log('已保留现有 backend/.env，请核对手册中的科研交接配置。');
  }
  console.log(`Remix 合约地址 ${deployment.address}，ABI 在 handover-deployments/PublicationRegistry.abi`);
  console.log('使用默认演示钱包时，独立核验可选 handover-deployments/trust-demo.json。');
  console.log('请保持节点运行，在 GoLand 启动 Handover 3 - Backend。');
}

try {
  prepare();
} catch (error) {
  console.error(`准备科研交接演示失败：${error.message}`);
  process.exitCode = error.status || 1;
}
