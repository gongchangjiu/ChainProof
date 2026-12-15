import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { Wallet, encodeRlp, toQuantity, zeroPadValue } from 'ethers';

async function reservePorts(count) {
  const servers = Array.from({ length: count }, () => createServer().listen(0, '127.0.0.1'));
  try {
    await Promise.all(servers.map((server) => once(server, 'listening')));
    return servers.map((server) => server.address().port);
  } finally {
    await Promise.all(servers.map((server) => new Promise((done) => server.close(done))));
  }
}

function startNode(java, home, args) {
  const child = spawn(java, [
    '-Xmx512m', '-XX:ActiveProcessorCount=2', '-Dvertx.disableFileCPResolving=true', `-Dbesu.home=${home}`,
    '-Djava.util.logging.manager=org.apache.logging.log4j.jul.LogManager',
    '--add-opens=java.base/sun.security.provider=ALL-UNNAMED', '--add-opens=java.base/java.util=ALL-UNNAMED',
    '--add-opens=java.base/java.nio=ALL-UNNAMED', '--add-exports=java.base/jdk.internal.misc=ALL-UNNAMED',
    '-cp', join(home, 'lib', '*'), 'org.hyperledger.besu.Besu', ...args,
  ], { windowsHide: true, stdio: ['ignore', 'pipe', 'pipe'] });
  let log = '';
  for (const stream of [child.stdout, child.stderr]) {
    stream.on('data', (chunk) => { log = (log + chunk).slice(-18000); });
  }
  const exited = new Promise((done) => {
    child.once('error', (error) => { log += `\n${error.message}`; done(); });
    child.once('close', done);
  });
  return {
    log: () => log,
    async stop() {
      if (child.exitCode === null && child.signalCode === null) child.kill();
      await exited;
    },
  };
}

async function rpc(url, method, params = []) {
  const response = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ jsonrpc: '2.0', id: 1, method, params }), signal: AbortSignal.timeout(1500) });
  const result = await response.json();
  if (result.error) throw new Error(result.error.message);
  return result.result;
}

async function waitFor(check, label) {
  for (let attempt = 0; attempt < 60; attempt++) {
    try { if (await check()) return; } catch { /* Connections and state can lag during startup. */ }
    await delay(650);
  }
  throw new Error(`未完成 ${label}`);
}

export async function startQBFT() {
  if (!process.env.BESU_HOME) throw new Error('请将 BESU_HOME 设置为已解压的 Besu 安装目录。');
  const home = resolve(process.env.BESU_HOME);
  const java = process.env.JAVA_HOME
    ? join(process.env.JAVA_HOME, 'bin', process.platform === 'win32' ? 'java.exe' : 'java') : 'java';
  const directory = await mkdtemp(join(tmpdir(), 'chainproof-qbft-'));
  const nodes = [];
  const reportFailure = () => {
    nodes.forEach((node, index) => console.error(`Besu 节点 ${index + 1} 日志末尾\n${node.log()}`));
  };
  const close = async () => {
    await Promise.all(nodes.map((node) => node.stop()));
    await rm(directory, { recursive: true, force: true, maxRetries: 8 });
  };
  try {
    const chainId = 13371;
    const [administrator, anchor, sender, receiver] = Array.from({ length: 4 }, () => Wallet.createRandom());
    const wallets = { administrator, anchor, sender, receiver };
    const validators = Array.from({ length: 4 }, () => Wallet.createRandom());
    const ports = await reservePorts(8);
    const urls = ports.slice(0, 4).map((port) => `http://127.0.0.1:${port}`);
    const peers = validators.map((validator, index) =>
      `enode://${validator.signingKey.publicKey.slice(4)}@127.0.0.1:${ports[index + 4]}`);
    const genesis = {
      config: { chainid: chainId, berlinBlock: 0, qbft: { blockperiodseconds: 1, requesttimeoutseconds: 3, epochlength: 30000 } },
      nonce: '0x0', timestamp: '0x0', gasLimit: '0x1c9c380', difficulty: '0x1',
      mixHash: '0x63746963616c2062797a616e74696e65206661756c7420746f6c6572616e6365',
      coinbase: '0x0000000000000000000000000000000000000000',
      extraData: encodeRlp([zeroPadValue('0x', 32), validators.map((wallet) => wallet.address.toLowerCase()).sort(), [], '0x', []]),
      alloc: Object.fromEntries(Object.values(wallets).map((wallet) => [wallet.address.slice(2).toLowerCase(), { balance: toQuantity(100n * 10n ** 18n) }])),
    };
    const genesisPath = join(directory, 'genesis.json');
    const permissionPath = join(directory, 'permissions_config.toml');
    await writeFile(genesisPath, JSON.stringify(genesis));
    await writeFile(permissionPath, `nodes-allowlist=${JSON.stringify(peers)}\n`);
    for (let index = 0; index < validators.length; index++) {
      const data = join(directory, `node-${index + 1}`);
      const key = join(data, 'key');
      await mkdir(data);
      await writeFile(key, validators[index].privateKey.slice(2), { mode: 0o600, flag: 'wx' });
      await writeFile(join(data, 'static-nodes.json'), JSON.stringify(peers.filter((_, peer) => index !== peer)));
      nodes.push(startNode(java, home, [
        `--data-path=${data}`, `--node-private-key-file=${key}`, `--genesis-file=${genesisPath}`,
        `--p2p-port=${ports[index + 4]}`, '--p2p-host=127.0.0.1', '--p2p-interface=127.0.0.1', '--nat-method=NONE', '--discovery-enabled=false',
        '--permissions-nodes-config-file-enabled=true', `--permissions-nodes-config-file=${permissionPath}`,
        '--rpc-http-enabled=true', '--rpc-http-host=127.0.0.1', `--rpc-http-port=${ports[index]}`, '--rpc-http-api=ETH,NET,QBFT',
        '--host-allowlist=localhost,127.0.0.1', '--rpc-http-cors-origins=http://localhost:5174,http://127.0.0.1:5174',
      ]));
    }
    await waitFor(async () => {
      const states = await Promise.all(urls.map(async (url) => ({
        height: BigInt(await rpc(url, 'eth_blockNumber')),
        peers: BigInt(await rpc(url, 'net_peerCount')),
        validators: await rpc(url, 'qbft_getValidatorsByBlockNumber', ['latest']),
      })));
      return states.every((state) => state.height >= 2n && state.peers === 3n && state.validators.length === 4);
    }, '四节点就绪和完整的验证者集合');
    console.log(`Besu QBFT 四验证节点就绪，链 ID ${chainId}，四个节点均接入三个对等节点`);
    return { directory, chainId, urls, wallets, stop: (index) => nodes[index].stop(), close, waitFor, reportFailure };
  } catch (error) {
    reportFailure();
    await close();
    throw error;
  }
}
