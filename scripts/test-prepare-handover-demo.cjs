const { test } = require('node:test');
const assert = require('node:assert/strict');
const { mkdtempSync, rmSync, writeFileSync } = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {
  demoEnvSettings,
  envValue,
  mergeEnv,
  prepare,
  reusableHandover,
  reusableLegacy,
} = require('./prepare-handover-demo.js');

const handoverAddress = '0x8A791620dd6260079BF849Dc5567aDC3F2FdC318';
const legacyAddress = '0x9fE46736679d2D9a65F0992F2272dE9f3c7fa6e0';
const genesisHash = '0x1111111111111111111111111111111111111111111111111111111111111111';

function withManifest(value, run) {
  const directory = mkdtempSync(path.join(os.tmpdir(), 'chainproof-prepare-'));
  const file = path.join(directory, 'deployment.json');
  writeFileSync(file, JSON.stringify(value));
  return Promise.resolve().then(() => run(file)).finally(() => rmSync(directory, { recursive: true, force: true }));
}

test('演示配置保留已有数据库地址与凭据，并刷新登记网络设置', () => {
  const existing = [
    'DATABASE_URL=./data/my-research.db',
    'JWT_SECRET=existing-long-term-local-secret',
    'CUSTOM_SETTING=keep-me',
    'CHAIN_RPC_URL=http://127.0.0.1:8545',
    'WEB_ENABLED=false',
    '',
  ].join('\n');
  const merged = mergeEnv(existing, demoEnvSettings(existing));
  assert.equal(envValue(merged, 'DATABASE_URL'), './data/my-research.db');
  assert.equal(envValue(merged, 'JWT_SECRET'), 'existing-long-term-local-secret');
  assert.equal(envValue(merged, 'CUSTOM_SETTING'), 'keep-me');
  assert.equal(envValue(merged, 'CHAIN_RPC_URL'), 'http://127.0.0.1:18545');
  assert.equal(envValue(merged, 'WEB_ENABLED'), 'true');
  assert.equal(envValue(merged, 'HTTP_PORT'), '18080');
  assert.equal(merged.match(/^DATABASE_URL=/gm).length, 1);
  assert.equal(merged.match(/^JWT_SECRET=/gm).length, 1);
  assert.equal(merged.match(/^CUSTOM_SETTING=keep-me$/gm).length, 1);
});

test('首次准备生成独立随机 JWT 密钥和默认数据库地址', () => {
  const first = mergeEnv('', demoEnvSettings(''));
  const second = mergeEnv('', demoEnvSettings(''));
  assert.equal(envValue(first, 'DATABASE_URL'), './data/chainproof-handover-demo.db');
  assert.match(envValue(first, 'JWT_SECRET'), /^[0-9a-f]{64}$/);
  assert.notEqual(envValue(first, 'JWT_SECRET'), envValue(second, 'JWT_SECRET'));
});

test('演示配置支持隔离的 RPC、后端端口与部署清单，并继续保留既有凭据', () => {
  const existing = [
    'DATABASE_URL=./data/my-research.db',
    'JWT_SECRET=existing-long-term-local-secret',
    'CUSTOM_SETTING=keep-me',
    'HTTP_PORT=8080',
    'HANDOVER_DEPLOYMENT_FILE=../handover-deployments/handoverLocal.json',
    '',
  ].join('\n');
  const deploymentFile = path.join('C:\\', 'temp', 'chainproof-smoke', 'handoverLocal.json');
  const merged = mergeEnv(existing, demoEnvSettings(existing, {
    rpcUrl: 'http://127.0.0.1:28545',
    httpPort: '28080',
    deploymentFile,
  }));
  assert.equal(envValue(merged, 'HTTP_PORT'), '28080');
  assert.equal(envValue(merged, 'HANDOVER_RPC_URL'), 'http://127.0.0.1:28545');
  assert.equal(envValue(merged, 'CHAIN_RPC_URL'), 'http://127.0.0.1:28545');
  assert.equal(envValue(merged, 'HANDOVER_DEPLOYMENT_FILE'), deploymentFile);
  assert.equal(envValue(merged, 'DATABASE_URL'), './data/my-research.db');
  assert.equal(envValue(merged, 'JWT_SECRET'), 'existing-long-term-local-secret');
  assert.equal(envValue(merged, 'CUSTOM_SETTING'), 'keep-me');
  assert.equal(merged.match(/^HTTP_PORT=/gm).length, 1);
  assert.equal(merged.match(/^HANDOVER_RPC_URL=/gm).length, 1);
  assert.equal(merged.match(/^CHAIN_RPC_URL=/gm).length, 1);
  assert.equal(merged.match(/^HANDOVER_DEPLOYMENT_FILE=/gm).length, 1);
});

test('十六进制 chainId、同创世哈希与现存字节码可幂等复用版本登记合约', async () => {
  const manifest = { address: handoverAddress, chainId: 31337, genesisHash };
  await withManifest(manifest, async (file) => {
    const calls = [];
    const reused = await reusableHandover(file, genesisHash, '0x7a69', async (method, params) => {
      calls.push([method, params]);
      return '0x6000';
    });
    assert.deepEqual(reused, manifest);
    assert.deepEqual(calls, [['eth_getCode', [handoverAddress, 'latest']]]);
  });
});

test('节点重启后创世哈希或 chainId 不同不复用旧地址', async () => {
  await withManifest({ address: handoverAddress, chainId: 31337, genesisHash }, async (file) => {
    let called = false;
    const rpcCall = async () => { called = true; return '0x6000'; };
    assert.equal(await reusableHandover(file, '0x2222', '0x7a69', rpcCall), null);
    assert.equal(await reusableHandover(file, genesisHash, '0x7a6a', rpcCall), null);
    assert.equal(called, false);
  });
});

test('旧单方合约与版本登记合约不同地址、匹配同一 RPC 且确有 getStats 才复用', async () => {
  const manifest = {
    address: legacyAddress,
    rpcUrl: 'http://127.0.0.1:18545',
    chainId: 31337,
    abi: [{ type: 'function', name: 'getStats' }],
  };
  await withManifest(manifest, async (file) => {
    assert.deepEqual(await reusableLegacy(file, handoverAddress, '0x7a69', async () => '0x6000'), manifest);
    assert.equal(await reusableLegacy(file, legacyAddress, '0x7a69', async () => '0x6000'), null);
    assert.equal(await reusableLegacy(file, handoverAddress, '0x7a69', async () => '0x'), null);
  });
  await withManifest({ ...manifest, rpcUrl: 'http://127.0.0.1:8545' }, async (file) => {
    assert.equal(await reusableLegacy(file, handoverAddress, '0x7a69', async () => '0x6000'), null);
  });
  await withManifest({ ...manifest, abi: [] }, async (file) => {
    assert.equal(await reusableLegacy(file, handoverAddress, '0x7a69', async () => '0x6000'), null);
  });
});

test('prepare 在两套合约都落盘后再执行前端 build（闭环 KI-13）', async () => {
  const { mkdirSync, readFileSync } = require('node:fs');
  const tmpDir = mkdtempSync(path.join(os.tmpdir(), 'chainproof-prepare-order-'));
  try {
    mkdirSync(path.join(tmpDir, 'handover-deployments'), { recursive: true });
    mkdirSync(path.join(tmpDir, 'src'), { recursive: true });
    mkdirSync(path.join(tmpDir, 'backend'), { recursive: true });

    const manifestFile = path.join(tmpDir, 'handover-deployments', 'handoverLocal.json');
    const legacyManifestFile = path.join(tmpDir, 'src', 'deployment.json');
    const envFile = path.join(tmpDir, 'backend', '.env');
    const order = [];
    let legacyVisibleAtBuild = null;

    await prepare({
      rootDir: tmpDir,
      manifestFile,
      legacyManifestFile,
      envFile,
      log: () => {},
      rpcCall: async (method) => {
        if (method === 'eth_chainId') return '0x7a69';
        if (method === 'eth_getBlockByNumber') return { hash: genesisHash };
        return '0x';
      },
      runScript: (script) => {
        order.push(script);
        if (script === 'deploy:handover') {
          writeFileSync(
            manifestFile,
            JSON.stringify({ address: handoverAddress, chainId: 31337, genesisHash, abi: [] }),
          );
        } else if (script === 'deploy:legacy:handover') {
          writeFileSync(
            legacyManifestFile,
            JSON.stringify({
              address: legacyAddress,
              rpcUrl: 'http://127.0.0.1:18545',
              chainId: 31337,
              abi: [{ type: 'function', name: 'getStats' }],
            }),
          );
        } else if (script === 'build') {
          legacyVisibleAtBuild = JSON.parse(readFileSync(legacyManifestFile, 'utf8'));
        }
      },
    });

    assert.deepEqual(order, ['deploy:handover', 'deploy:legacy:handover', 'build']);
    assert.equal(legacyVisibleAtBuild?.address, legacyAddress);
    assert.equal(legacyVisibleAtBuild?.rpcUrl, 'http://127.0.0.1:18545');
  } finally {
    rmSync(tmpDir, { recursive: true, force: true });
  }
});
