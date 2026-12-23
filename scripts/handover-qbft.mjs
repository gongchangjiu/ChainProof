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

const rpcTimeoutMs = 1500;

function readTimeout(name, fallback) {
  const value = Number(process.env[name] ?? fallback);
  if (!Number.isInteger(value) || value < 1 || value > 2_147_483_647) {
    throw new Error(`${name} 必须是 1 至 2147483647 之间的毫秒数。`);
  }
  return value;
}

async function rpc(url, method, params = [], signal) {
  const timeout = AbortSignal.timeout(rpcTimeoutMs);
  const response = await fetch(url, { method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ jsonrpc: '2.0', id: 1, method, params }),
    signal: signal ? AbortSignal.any([signal, timeout]) : timeout });
  const result = await response.json();
  if (result.error) throw new Error(result.error.message);
  return result.result;
}

export async function withDeadline(label, timeoutMs, task) {
  const controller = new AbortController();
  const timeoutError = new Error(`${label} 超过 ${timeoutMs} ms`);
  let timer;
  const expiration = new Promise((_, reject) => {
    timer = setTimeout(() => {
      reject(timeoutError);
      controller.abort(timeoutError);
    }, timeoutMs);
  });
  try {
    return await Promise.race([task(controller.signal), expiration]);
  } finally {
    clearTimeout(timer);
  }
}

export async function waitFor(check, signal) {
  while (true) {
    signal.throwIfAborted();
    try {
      const state = await check();
      if (state) return state;
    } catch { /* RPC connections and chain state can lag during a poll. */ }
    await delay(500, undefined, { signal });
  }
}

function quantitySummary(probe) {
  if (probe.status !== 'fulfilled' || !/^0x[\da-f]+$/i.test(probe.value)) return '不可用';
  return BigInt(probe.value).toString();
}

function transactionSummary(transactionHash, transaction, receipt) {
  if (!transactionHash) return '未记录交易哈希';
  if (receipt.status === 'fulfilled' && receipt.value) {
    const { status, blockNumber } = receipt.value;
    const outcome = status === '0x1' ? '成功' : status === '0x0' ? '回滚' : '状态未知';
    return `${transactionHash} 已上链（${outcome}，高度 ${quantitySummary({ status: 'fulfilled', value: blockNumber })}）`;
  }
  if (transaction.status === 'fulfilled' && transaction.value) {
    return `${transactionHash} ${transaction.value.blockNumber ? '已发现区块，回执暂不可用' : '待确认'}`;
  }
  const missing = transaction.status === 'fulfilled' && receipt.status === 'fulfilled';
  return `${transactionHash} ${missing ? '未找到' : '查询不可用'}`;
}

async function reportNodeFailure(node, index, url, transactionHash) {
  const probes = [rpc(url, 'eth_blockNumber'), rpc(url, 'net_peerCount')];
  if (transactionHash) {
    probes.push(rpc(url, 'eth_getTransactionByHash', [transactionHash]),
      rpc(url, 'eth_getTransactionReceipt', [transactionHash]));
  }
  const [height, peers, transaction, receipt] = await Promise.allSettled(probes);
  // Besu has access to generated 32-byte private keys. Mask 32-byte log values before printing.
  const log = node.log().replace(/\b(?:0x)?[\da-f]{64}\b/gi, '[已隐去 32 字节值]');
  console.error(`Besu 节点 ${index + 1}：高度 ${quantitySummary(height)}，对等节点 ${quantitySummary(peers)}，交易 ${transactionSummary(transactionHash, transaction, receipt)}\n日志末尾\n${log || '暂无日志'}`);
}

export async function startQBFT() {
  if (!process.env.BESU_HOME) throw new Error('请将 BESU_HOME 设置为已解压的 Besu 安装目录。');
  const startupTimeoutMs = readTimeout('HANDOVER_BESU_STARTUP_TIMEOUT_MS', 90_000);
  const recoveryTimeoutMs = readTimeout('HANDOVER_BESU_RECOVERY_TIMEOUT_MS', 120_000);
  const home = resolve(process.env.BESU_HOME);
  const java = process.env.JAVA_HOME
    ? join(process.env.JAVA_HOME, 'bin', process.platform === 'win32' ? 'java.exe' : 'java') : 'java';
  const directory = await mkdtemp(join(tmpdir(), 'chainproof-qbft-'));
  const nodes = [];
  let urls = [];
  const reportFailure = (transactionHash) => Promise.all(nodes.map((node, index) =>
    reportNodeFailure(node, index, urls[index], transactionHash)));
  const close = async () => {
    await Promise.all(nodes.map((node) => node.stop()));
    await rm(directory, { recursive: true, force: true, maxRetries: 8 });
  };
  try {
    const chainId = 13371;
    const [administrator, anchor, sender, receiver] = Array.from({ length: 4 }, () => Wallet.createRandom());
    const wallets = { administrator, anchor, sender, receiver };
    const validators = Array.from({ length: 4 }, () => Wallet.createRandom());
    const validatorAddresses = validators.map((wallet) => wallet.address.toLowerCase()).sort();
    const ports = await reservePorts(8);
    urls = ports.slice(0, 4).map((port) => `http://127.0.0.1:${port}`);
    const peers = validators.map((validator, index) =>
      `enode://${validator.signingKey.publicKey.slice(4)}@127.0.0.1:${ports[index + 4]}`);
    const genesis = {
      config: { chainid: chainId, berlinBlock: 0, qbft: { blockperiodseconds: 1, requesttimeoutseconds: 3, epochlength: 30000 } },
      nonce: '0x0', timestamp: '0x0', gasLimit: '0x1c9c380', difficulty: '0x1',
      mixHash: '0x63746963616c2062797a616e74696e65206661756c7420746f6c6572616e6365',
      coinbase: '0x0000000000000000000000000000000000000000',
      extraData: encodeRlp([zeroPadValue('0x', 32), validatorAddresses, [], '0x', []]),
      alloc: Object.fromEntries(Object.values(wallets).map((wallet) => [wallet.address.slice(2).toLowerCase(), { balance: toQuantity(100n * 10n ** 18n) }])),
    };
    const genesisPath = join(directory, 'genesis.json');
    const permissionPath = join(directory, 'permissions_config.toml');
    await writeFile(genesisPath, JSON.stringify(genesis));
    await writeFile(permissionPath, `nodes-allowlist=${JSON.stringify(peers)}\n`);
    const nodeArgs = [];
    for (let index = 0; index < validators.length; index++) {
      const data = join(directory, `node-${index + 1}`);
      const key = join(data, 'key');
      await mkdir(data);
      await writeFile(key, validators[index].privateKey.slice(2), { mode: 0o600, flag: 'wx' });
      await writeFile(join(data, 'static-nodes.json'), JSON.stringify(peers.filter((_, peer) => index !== peer)));
      nodeArgs.push([
        `--data-path=${data}`, `--node-private-key-file=${key}`, `--genesis-file=${genesisPath}`,
        `--p2p-port=${ports[index + 4]}`, '--p2p-host=127.0.0.1', '--p2p-interface=127.0.0.1', '--nat-method=NONE', '--discovery-enabled=false',
        '--permissions-nodes-config-file-enabled=true', `--permissions-nodes-config-file=${permissionPath}`,
        '--rpc-http-enabled=true', '--rpc-http-host=127.0.0.1', `--rpc-http-port=${ports[index]}`, '--rpc-http-api=ETH,NET,QBFT',
        '--host-allowlist=localhost,127.0.0.1', '--rpc-http-cors-origins=http://localhost:5174,http://127.0.0.1:5174',
      ]);
    }
    const ready = await withDeadline('Besu QBFT 四节点就绪', startupTimeoutMs, (signal) => {
      for (const args of nodeArgs) nodes.push(startNode(java, home, args));
      return waitFor(async () => {
        const states = await Promise.all(urls.map(async (url) => {
          const [block, peerCount, addresses] = await Promise.all([
            rpc(url, 'eth_getBlockByNumber', ['0x2', false], signal),
            rpc(url, 'net_peerCount', [], signal),
            rpc(url, 'qbft_getValidatorsByBlockNumber', ['0x2'], signal),
          ]);
          return { hash: block?.hash, peers: BigInt(peerCount), validators: addresses?.map((address) => address.toLowerCase()).sort() };
        }));
        const hash = states[0].hash;
        return hash && states.every((state) => state.hash === hash && state.peers > 0n &&
          state.validators?.length === validatorAddresses.length &&
          state.validators.every((address, index) => address === validatorAddresses[index])) && states;
      }, signal);
    });
    console.log(`Besu QBFT 四验证节点就绪，链 ID ${chainId}，共同区块 2 ${ready[0].hash}，各节点对等连接数 ${ready.map((state) => state.peers).join('/')}`);
    console.log(`四个节点报告同一验证者集合：${validatorAddresses.join(', ')}`);
    return { directory, chainId, urls, wallets, startupTimeoutMs, recoveryTimeoutMs, close, reportFailure,
      stop: (index) => nodes[index].stop(), rpc: (index, method, params, signal) => rpc(urls[index], method, params, signal) };
  } catch (error) {
    await reportFailure();
    await close();
    throw error;
  }
}
