"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const http = require("node:http");
const net = require("node:net");
const os = require("node:os");
const path = require("node:path");
const test = require("node:test");

const {
  assertPortsFree,
  checkRpc,
  isPortListening,
  parseArgs,
  resolvePorts,
  runDemo,
  waitForBackend,
  waitForRpc
} = require("./start-handover-demo");

const FIXTURE_SOURCE = [
  '"use strict";',
  'const fs = require("node:fs");',
  'const http = require("node:http");',
  "const role = process.argv[2];",
  "const port = Number(role === 'backend' ? process.env.HTTP_PORT : process.argv[3]);",
  "if (process.env.FAKE_LOG) {",
  "  const picked = {};",
  "  for (const key of ['HANDOVER_RPC_URL','HANDOVER_DEMO_HTTP_PORT','HANDOVER_DEPLOYMENT_FILE','HTTP_PORT','CHAIN_ID','CHAIN_RPC_URL','INDEXER_ENABLED','WEB_ENABLED','WEB_DIR','FAKE_PREPARE_FAIL','FAKE_BACKEND_CRASH']) {",
  "    if (process.env[key] !== undefined) picked[key] = process.env[key];",
  "  }",
  "  fs.appendFileSync(process.env.FAKE_LOG, JSON.stringify({ role, event: 'start', pid: process.pid, cwd: process.cwd(), args: process.argv.slice(2), env: picked }) + '\\n');",
  "}",
  "if (role === 'prepare') {",
  "  console.log('fake prepare');",
  "  process.exit(process.env.FAKE_PREPARE_FAIL === '1' ? 3 : 0);",
  "}",
  "const server = http.createServer((req, res) => {",
  "  if (role === 'chain') {",
  "    let body = '';",
  "    req.on('data', (chunk) => { body += chunk; });",
  "    req.on('end', () => {",
  "      const request = JSON.parse(body || '{}');",
  "      res.setHeader('content-type', 'application/json');",
  "      res.end(JSON.stringify({ jsonrpc: '2.0', id: request.id, result: '0x7a69' }));",
  "    });",
  "    return;",
  "  }",
  "  if (role === 'backend' && req.url === '/health') {",
  "    res.setHeader('content-type', 'application/json');",
  "    res.end(JSON.stringify({ code: 0, message: 'ok', data: { status: 'ok', database: 'ok', chain: 'ok', chainId: 31337 } }));",
  "    return;",
  "  }",
  "  if (role === 'verifier') {",
  "    res.end('ok');",
  "    return;",
  "  }",
  "  res.statusCode = 404;",
  "  res.end('not found');",
  "});",
  "server.listen(port, '127.0.0.1', () => console.log('fake ' + role + ' listening on ' + port));",
  "if (process.env.FAKE_BACKEND_CRASH === '1' && role === 'backend') {",
  "  setTimeout(() => { console.log('fake backend crash'); process.exit(2); }, 350);",
  "}",
  "const stop = () => {",
  "  if (process.env.FAKE_LOG) fs.appendFileSync(process.env.FAKE_LOG, JSON.stringify({ role, event: 'stop', pid: process.pid }) + '\\n');",
  "  server.close(() => process.exit(0));",
  "  setTimeout(() => process.exit(0), 300).unref();",
  "};",
  "process.on('SIGTERM', stop);",
  "process.on('SIGINT', stop);"
].join("\n");

async function listen(server) {
  await new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  return server.address().port;
}

async function closeServer(server) {
  await new Promise((resolve) => server.close(resolve));
}

async function freePorts(count) {
  const servers = Array.from({ length: count }, () => net.createServer());
  const ports = [];
  for (const server of servers) ports.push(await listen(server));
  await Promise.all(servers.map(closeServer));
  return ports;
}

function readEvents(logFile) {
  if (!fs.existsSync(logFile)) return [];
  return fs
    .readFileSync(logFile, "utf8")
    .trim()
    .split(/\r?\n/)
    .filter(Boolean)
    .map((line) => JSON.parse(line));
}

async function waitClosed(port, timeoutMs = 3000) {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    if (!(await isPortListening(port, "127.0.0.1", 300))) return;
    if (Date.now() >= deadline) throw new Error(`端口 ${port} 在停止后仍在监听`);
    await new Promise((resolve) => setTimeout(resolve, 40));
  }
}

function stackFixture() {
  const fixtureDir = fs.mkdtempSync(path.join(os.tmpdir(), "chainproof-demo-test-"));
  const fixtureFile = path.join(fixtureDir, "fixture-stack.js");
  const logFile = path.join(fixtureDir, "events.jsonl");
  fs.mkdirSync(path.join(fixtureDir, "backend"), { recursive: true });
  fs.writeFileSync(fixtureFile, FIXTURE_SOURCE, "utf8");
  return { fixtureDir, fixtureFile, logFile };
}

function stackDeps({ fixtureDir, fixtureFile, logFile, ports, extraEnv = {}, logs, signal }) {
  return {
    root: fixtureDir,
    platform: process.platform,
    env: { ...process.env, FAKE_LOG: logFile, ...extraEnv },
    installExitHook: false,
    signal,
    log: (line) => logs.push(line),
    fetch: (...args) => fetch(...args),
    sleep: (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
    buildBackend: () => ({ command: process.execPath, args: [fixtureFile, "backend"] }),
    chainCommand: () => ({ command: process.execPath, args: [fixtureFile, "chain", String(ports.rpc)] }),
    prepareCommand: () => ({ command: process.execPath, args: [fixtureFile, "prepare"] }),
    verifierCommand: () => ({ command: process.execPath, args: [fixtureFile, "verifier", String(ports.verifier)] })
  };
}

test("端口默认值、环境覆盖与参数解析", () => {
  assert.deepEqual(resolvePorts({}), { rpc: 18545, http: 18080, verifier: 5174 });
  assert.deepEqual(
    resolvePorts({
      HANDOVER_DEMO_RPC_PORT: "28545",
      HANDOVER_DEMO_HTTP_PORT: "28080",
      HANDOVER_DEMO_VERIFIER_PORT: "15174"
    }),
    { rpc: 28545, http: 28080, verifier: 15174 }
  );
  assert.throws(() => resolvePorts({ HANDOVER_DEMO_RPC_PORT: "0" }), /1-65535/);
  assert.throws(() => resolvePorts({ HANDOVER_DEMO_RPC_PORT: "12.5" }), /1-65535/);
  assert.throws(
    () => resolvePorts({ HANDOVER_DEMO_RPC_PORT: "18080", HANDOVER_DEMO_HTTP_PORT: "18080" }),
    /互不相同/
  );
  assert.deepEqual(parseArgs([]), { withVerifier: false, help: false });
  assert.deepEqual(parseArgs(["--with-verifier"]), { withVerifier: true, help: false });
  assert.deepEqual(parseArgs(["--help"]), { withVerifier: false, help: true });
  assert.throws(() => parseArgs(["--unknown"]), /未知参数/);
});

test("端口预检拒绝已在监听的本机服务", async () => {
  const occupied = net.createServer();
  const occupiedPort = await listen(occupied);
  const [httpPort, verifierPort] = await freePorts(2);
  try {
    await assert.rejects(
      assertPortsFree({ rpc: occupiedPort, http: httpPort, verifier: verifierPort }, false, {
        timeoutMs: 500
      }),
      new RegExp(`RPC端口 ${occupiedPort}`)
    );
    await assert.rejects(
      assertPortsFree({ rpc: httpPort, http: verifierPort, verifier: occupiedPort }, true, {
        timeoutMs: 500
      }),
      new RegExp(`核验页端口 ${occupiedPort}`)
    );
    await assert.doesNotReject(assertPortsFree({ rpc: httpPort, http: verifierPort }, false, { timeoutMs: 500 }));
  } finally {
    await closeServer(occupied);
  }
});

test("RPC 检查验证链 ID，并区分未就绪、超时与致命错误", async () => {
  let attempts = 0;
  const rpcUrl = "http://127.0.0.1:18545";
  const chainId = await waitForRpc(rpcUrl, {
    timeoutMs: 1000,
    pollIntervalMs: 50,
    fetchImpl: async () => {
      attempts += 1;
      if (attempts === 1) throw new TypeError("fetch failed");
      return { ok: true, json: async () => ({ jsonrpc: "2.0", id: 1, result: "0x7a69" }) };
    },
    now: () => 0,
    sleep: async () => {}
  });
  assert.deepEqual(chainId, { chainId: 31337 });
  assert.equal(attempts, 2);

  let rpcAttempts = 0;
  let clock = 0;
  await assert.rejects(
    waitForRpc(rpcUrl, {
      timeoutMs: 500,
      pollIntervalMs: 200,
      fetchImpl: async () => {
        rpcAttempts += 1;
        throw new TypeError("fetch failed");
      },
      now: () => clock,
      sleep: async (ms) => {
        clock += ms;
      }
    }),
    /等待本地链 RPC .* 就绪超时（0\.5 秒）：fetch failed/
  );
  assert.equal(rpcAttempts, 4);

  let wrongChainAttempts = 0;
  await assert.rejects(
    waitForRpc(rpcUrl, {
      timeoutMs: 1000,
      pollIntervalMs: 50,
      fetchImpl: async () => {
        wrongChainAttempts += 1;
        return { ok: true, json: async () => ({ jsonrpc: "2.0", id: 1, result: "0x7a6a" }) };
      },
      now: () => 0,
      sleep: async () => {}
    }),
    /链 ID 31338 与本地演示要求的 31337 不一致/
  );
  assert.equal(wrongChainAttempts, 1);

  await assert.rejects(
    checkRpc(rpcUrl, async () => ({
      ok: true,
      json: async () => ({ jsonrpc: "2.0", id: 1, error: { code: -32601, message: "method not found" } })
    })),
    /返回错误：method not found/
  );
});

test("后端健康检查等待 status、database、chain 全部 ok", async () => {
  const healthUrl = "http://127.0.0.1:8080/health";
  let calls = 0;
  let clock = 0;
  const health = await waitForBackend(healthUrl, {
    timeoutMs: 1000,
    pollIntervalMs: 100,
    now: () => clock,
    sleep: async (ms) => {
      clock += ms;
    },
    fetchImpl: async () => {
      calls += 1;
      if (calls === 1) return { ok: false, status: 503 };
      if (calls === 2) {
        return {
          ok: true,
          json: async () => ({ code: 0, data: { status: "ok", database: "ok", chain: "degraded" } })
        };
      }
      return {
        ok: true,
        json: async () => ({ code: 0, data: { status: "ok", database: "ok", chain: "ok", chainId: 31337 } })
      };
    }
  });
  assert.deepEqual(health, { status: "ok", database: "ok", chain: "ok", chainId: 31337 });
  assert.equal(calls, 3);
  assert.equal(clock, 200);

  let timeoutClock = 0;
  let degradedCalls = 0;
  await assert.rejects(
    waitForBackend(healthUrl, {
      timeoutMs: 500,
      pollIntervalMs: 300,
      now: () => timeoutClock,
      sleep: async (ms) => {
        timeoutClock += ms;
      },
      fetchImpl: async () => {
        degradedCalls += 1;
        return {
          ok: true,
          json: async () => ({ code: 0, data: { status: "degraded", database: "ok", chain: "ok" } })
        };
      }
    }),
    /等待 Go 后端就绪超时（0\.5 秒）：.*status=degraded，database=ok，chain=ok/
  );
  assert.equal(degradedCalls, 3);
});

test("runDemo 按顺序启动全栈并透传隔离端口与配置", { timeout: 20000 }, async () => {
  const { fixtureDir, fixtureFile, logFile } = stackFixture();
  const [rpc, httpPort, verifier] = await freePorts(3);
  const ports = { rpc, http: httpPort, verifier };
  const logs = [];
  const controller = new AbortController();
  const deps = stackDeps({
    fixtureDir,
    fixtureFile,
    logFile,
    ports,
    logs,
    signal: controller.signal,
    extraEnv: { HANDOVER_DEPLOYMENT_FILE: "C:\\stale\\handover.json" }
  });
  let readyInfo = null;
  try {
    const result = await runDemo(
      {
        ports,
        withVerifier: true,
        rpcTimeoutMs: 5000,
        backendTimeoutMs: 5000,
        verifierTimeoutMs: 5000,
        stopTimeoutMs: 1000,
        pollIntervalMs: 30,
        async onReady(info) {
          readyInfo = info;
          assert.equal(info.rpcUrl, `http://127.0.0.1:${rpc}`);
          assert.equal(info.webUrl, `http://127.0.0.1:${httpPort}`);
          assert.equal(info.verifierUrl, `http://127.0.0.1:${verifier}`);
          assert.equal(info.healthUrl, `http://127.0.0.1:${httpPort}/health`);
          assert.equal(info.chainId, 31337);
          assert.deepEqual(info.ports, ports);
          assert.equal(await isPortListening(rpc, "127.0.0.1", 1000), true);
          assert.equal(await isPortListening(httpPort, "127.0.0.1", 1000), true);
          assert.equal(await isPortListening(verifier, "127.0.0.1", 1000), true);
          controller.abort();
        }
      },
      deps
    );
    assert.equal(result.stopped, true);
    assert.equal(result.info, readyInfo);
    assert.ok(readyInfo);
    await Promise.all(Object.values(ports).map((port) => waitClosed(port)));

    const events = readEvents(logFile);
    assert.deepEqual(
      events.filter((event) => event.event === "start").map((event) => event.role),
      ["chain", "prepare", "backend", "verifier"]
    );
    const prepare = events.find((event) => event.role === "prepare");
    assert.equal(prepare.env.HANDOVER_RPC_URL, `http://127.0.0.1:${rpc}`);
    assert.equal(prepare.env.HANDOVER_DEMO_HTTP_PORT, String(httpPort));
    assert.equal(prepare.env.HANDOVER_DEPLOYMENT_FILE, undefined);
    assert.equal(prepare.cwd, fixtureDir);

    const backend = events.find((event) => event.role === "backend" && event.event === "start");
    assert.equal(backend.cwd, path.join(fixtureDir, "backend"));
    assert.equal(backend.env.HTTP_PORT, String(httpPort));
    assert.equal(backend.env.CHAIN_ID, "31337");
    assert.equal(backend.env.CHAIN_RPC_URL, `http://127.0.0.1:${rpc}`);
    assert.equal(backend.env.HANDOVER_RPC_URL, `http://127.0.0.1:${rpc}`);
    assert.equal(backend.env.HANDOVER_DEPLOYMENT_FILE, path.join(fixtureDir, "handover-deployments", "handoverLocal.json"));
    assert.equal(backend.env.INDEXER_ENABLED, "true");
    assert.equal(backend.env.WEB_ENABLED, "true");
    assert.equal(backend.env.WEB_DIR, path.join(fixtureDir, "dist"));

    const verifierEvent = events.find((event) => event.role === "verifier" && event.event === "start");
    assert.deepEqual(verifierEvent.args, ["verifier", String(verifier)]);
    assert.match(logs.join("\n"), /\[chain\] fake chain listening/);
    assert.match(logs.join("\n"), /\[prepare\] fake prepare/);
    assert.match(logs.join("\n"), /\[verifier\] fake verifier listening/);
    assert.match(logs.join("\n"), /演示环境已就绪/);
  } finally {
    fs.rmSync(fixtureDir, { recursive: true, force: true });
  }
});

test("统一准备失败时关闭已启动的本地链并返回错误", { timeout: 20000 }, async () => {
  const { fixtureDir, fixtureFile, logFile } = stackFixture();
  const [rpc, httpPort, verifier] = await freePorts(3);
  const ports = { rpc, http: httpPort, verifier };
  const logs = [];
  const deps = stackDeps({
    fixtureDir,
    fixtureFile,
    logFile,
    ports,
    logs,
    extraEnv: { FAKE_PREPARE_FAIL: "1" }
  });
  try {
    await assert.rejects(
      runDemo(
        {
          ports,
          rpcTimeoutMs: 5000,
          backendTimeoutMs: 5000,
          stopTimeoutMs: 1000,
          pollIntervalMs: 30
        },
        deps
      ),
      /统一准备失败（code=3，signal=-）/
    );
    await waitClosed(rpc);
    assert.deepEqual(
      readEvents(logFile)
        .filter((event) => event.event === "start")
        .map((event) => event.role),
      ["chain", "prepare"]
    );
    assert.match(logs.join("\n"), /\[prepare\] fake prepare/);
  } finally {
    fs.rmSync(fixtureDir, { recursive: true, force: true });
  }
});

test("运行中的后端异常退出会让总控失败并清理本地链", { timeout: 20000 }, async () => {
  const { fixtureDir, fixtureFile, logFile } = stackFixture();
  const [rpc, httpPort, verifier] = await freePorts(3);
  const ports = { rpc, http: httpPort, verifier };
  const logs = [];
  const deps = stackDeps({
    fixtureDir,
    fixtureFile,
    logFile,
    ports,
    logs,
    extraEnv: { FAKE_BACKEND_CRASH: "1" }
  });
  try {
    await assert.rejects(
      runDemo(
        {
          ports,
          rpcTimeoutMs: 5000,
          backendTimeoutMs: 5000,
          stopTimeoutMs: 1000,
          pollIntervalMs: 30
        },
        deps
      ),
      /backend 意外退出（code=2，signal=-）/
    );
    await Promise.all([waitClosed(rpc), waitClosed(httpPort)]);
    assert.deepEqual(
      readEvents(logFile)
        .filter((event) => event.event === "start")
        .map((event) => event.role),
      ["chain", "prepare", "backend"]
    );
    assert.match(logs.join("\n"), /fake backend crash/);
  } finally {
    fs.rmSync(fixtureDir, { recursive: true, force: true });
  }
});

test("后台 Go 编译失败时快速中止并清理本地链，不继续跑完统一准备", { timeout: 20000 }, async () => {
  const { fixtureDir, fixtureFile, logFile } = stackFixture();
  const [rpc, httpPort, verifier] = await freePorts(3);
  const ports = { rpc, http: httpPort, verifier };
  const logs = [];
  const deps = {
    ...stackDeps({ fixtureDir, fixtureFile, logFile, ports, logs }),
    buildBackend: async () => {
      await new Promise((resolve) => setTimeout(resolve, 20));
      throw new Error("构建 Go 后端失败（模拟编译错误）");
    }
  };
  try {
    await assert.rejects(
      runDemo(
        {
          ports,
          rpcTimeoutMs: 5000,
          backendTimeoutMs: 5000,
          stopTimeoutMs: 1000,
          pollIntervalMs: 30
        },
        deps
      ),
      /构建 Go 后端失败（模拟编译错误）/
    );
    await waitClosed(rpc);
    const startedRoles = readEvents(logFile)
      .filter((event) => event.event === "start")
      .map((event) => event.role);
    assert.ok(!startedRoles.includes("backend"), "backend should never start after build failure");
  } finally {
    fs.rmSync(fixtureDir, { recursive: true, force: true });
  }
});
