"use strict";

/**
 * 科研交接演示总控：一条命令（或 GoLand 的 Handover 0 - All）启动完整本地栈。
 * 1. 检查端口，编译临时 Go 后端（不向仓库写可执行文件）
 * 2. 启动 Hardhat 本地链并等待 RPC 就绪
 * 3. 执行统一准备：部署或复用两套合约、构建前端、补全 backend/.env
 * 4. 启动 Go 后端并等待 /health 通过；需要时再启动独立核验页
 * 5. 任一子进程异常时关闭整组；Ctrl+C 或 GoLand 停止按钮关闭本次启动的全部子进程
 */

const { spawn, spawnSync } = require("node:child_process");
const fs = require("node:fs");
const net = require("node:net");
const os = require("node:os");
const path = require("node:path");
const readline = require("node:readline");

const root = path.resolve(__dirname, "..");
const HARDHAT_CHAIN_ID = 31337;
const RPC_CHAIN_ID_HEX = "0x7a69";

class StopRequested extends Error {}

function defaultSleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function waitWithTimeout(promise, ms) {
  let timer = null;
  const timeoutPromise = new Promise((resolve) => {
    timer = setTimeout(() => resolve(false), ms);
    if (typeof timer.unref === "function") timer.unref();
  });
  return Promise.race([
    promise.then(() => true),
    timeoutPromise
  ]).finally(() => {
    if (timer !== null) clearTimeout(timer);
  });
}

function readPort(env, key, fallback) {
  const raw = env[key];
  if (raw === undefined || raw === "") return fallback;
  const port = Number(raw);
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    throw new Error(`${key} 必须是 1-65535 的整数端口号，当前值为 ${raw}`);
  }
  return port;
}

function resolvePorts(env = process.env) {
  const ports = {
    rpc: readPort(env, "HANDOVER_DEMO_RPC_PORT", 18545),
    // 避开常用开发端口 8080：Windows 上 Steam 的 CEF 调试服务会占用
    // 127.0.0.1:8080，而 Go 的 ":8080" 监听可同时落在 [::]:8080，造成同一端口
    // 的 IPv4 与 IPv6 请求被不同程序接收。工作台使用独立的 18080。
    http: readPort(env, "HANDOVER_DEMO_HTTP_PORT", 18080),
    verifier: readPort(env, "HANDOVER_DEMO_VERIFIER_PORT", 5174)
  };
  if (new Set(Object.values(ports)).size !== 3) {
    throw new Error("本地链、Go 后端和独立核验页的端口必须互不相同");
  }
  return ports;
}

function parseArgs(argv) {
  let withVerifier = false;
  let help = false;
  for (const arg of argv) {
    if (arg === "--with-verifier") withVerifier = true;
    else if (arg === "--help" || arg === "-h") help = true;
    else throw new Error(`未知参数：${arg}。可用参数：--with-verifier、--help。`);
  }
  return { withVerifier, help };
}

function helpText() {
  return [
    "用法：npm run demo:handover [-- --with-verifier]",
    "      或在 GoLand 运行共享配置 “Handover 0 - All”",
    "",
    "默认依次启动：Hardhat 本地链（127.0.0.1:18545）、统一准备（部署/复用合约、构建前端、写 backend/.env）、",
    "Go 后端（http://127.0.0.1:18080，托管统一工作台）。",
    "",
    "  --with-verifier  同时启动独立核验页（http://127.0.0.1:5174）；也可用 npm run demo:handover:all",
    "  -h, --help       显示本帮助",
    "",
    "端口可用环境变量调整：HANDOVER_DEMO_RPC_PORT、HANDOVER_DEMO_HTTP_PORT、HANDOVER_DEMO_VERIFIER_PORT。",
    "停止：在运行窗口按 Ctrl+C，脚本会关闭本次启动的全部子进程；已在运行的链或后端不会被本脚本终止。"
  ].join("\n");
}

function isPortListening(port, host = "127.0.0.1", timeoutMs = 1500) {
  return new Promise((resolve, reject) => {
    const socket = net.connect({ port, host });
    let settled = false;
    const finish = (error, listening) => {
      if (settled) return;
      settled = true;
      socket.destroy();
      if (error) reject(error);
      else resolve(listening);
    };
    socket.setTimeout(timeoutMs, () => finish(new Error("连接超时")));
    socket.once("connect", () => finish(null, true));
    socket.once("error", (error) => {
      if (error.code === "ECONNREFUSED") finish(null, false);
      else finish(error);
    });
  });
}

async function assertPortsFree(ports, withVerifier, options = {}) {
  const checks = [
    { port: ports.rpc, label: "本地链 RPC" },
    { port: ports.http, label: "Go 后端" }
  ];
  if (withVerifier) checks.push({ port: ports.verifier, label: "独立核验页" });

  const timeoutMs = options.timeoutMs || 1500;
  const results = await Promise.all(
    checks.map(async (item) => {
      try {
        const listening = await isPortListening(item.port, "127.0.0.1", timeoutMs);
        return { ...item, listening, error: null };
      } catch (error) {
        return { ...item, listening: false, error };
      }
    })
  );

  for (const { port, label, listening, error } of results) {
    if (error) {
      throw new Error(`无法确认${label}端口 ${port} 是否可用：${error.message}`);
    }
    if (listening) {
      throw new Error(
        `${label}端口 ${port} 已被占用。请先停止占用该端口的程序` +
          "（例如之前启动的 Chain/Backend 配置、上一次演示进程或别的服务），再重新启动；本脚本不会终止已有进程。"
      );
    }
  }
}

function timeoutSignal(ms) {
  return AbortSignal.timeout(ms);
}

async function checkRpc(rpcUrl, fetchImpl = fetch) {
  let response;
  try {
    response = await fetchImpl(rpcUrl, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "eth_chainId", params: [] }),
      signal: timeoutSignal(2000)
    });
  } catch (error) {
    return { ready: false, detail: error.message };
  }
  if (!response.ok) return { ready: false, detail: `HTTP ${response.status}` };

  let body;
  try {
    body = await response.json();
  } catch {
    return { ready: false, detail: "响应不是 JSON" };
  }
  if (body && body.error) {
    const error = new Error(`RPC ${rpcUrl} 返回错误：${body.error.message || "未知错误"}`);
    error.fatal = true;
    throw error;
  }
  if (!body || typeof body.result !== "string" || !/^0x[0-9a-f]+$/i.test(body.result)) {
    return { ready: false, detail: "尚未返回有效的 eth_chainId" };
  }
  const chainId = Number.parseInt(body.result, 16);
  if (chainId !== HARDHAT_CHAIN_ID) {
    const error = new Error(
      `RPC ${rpcUrl} 的链 ID ${chainId} 与本地演示要求的 ${HARDHAT_CHAIN_ID} 不一致，请确认端口没有连到别的链`
    );
    error.fatal = true;
    throw error;
  }
  return { ready: true, chainId };
}

function formatSeconds(ms) {
  const seconds = ms / 1000;
  return Number.isInteger(seconds) ? `${seconds} 秒` : `${seconds.toFixed(1)} 秒`;
}

async function waitForRpc(rpcUrl, options = {}) {
  const {
    timeoutMs = 90000,
    fetchImpl = fetch,
    sleep = defaultSleep,
    onTick = () => {},
    now = Date.now,
    pollIntervalMs = 250
  } = options;
  const deadline = now() + timeoutMs;
  let last = "尚未收到响应";
  for (;;) {
    onTick();
    let result;
    try {
      result = await checkRpc(rpcUrl, fetchImpl);
    } catch (error) {
      if (error.fatal) throw error;
      result = { ready: false, detail: error.message };
    }
    if (result.ready) return { chainId: result.chainId };
    if (result.detail) last = result.detail;
    if (now() >= deadline) {
      throw new Error(`等待本地链 RPC ${rpcUrl} 就绪超时（${formatSeconds(timeoutMs)}）：${last}`);
    }
    await sleep(pollIntervalMs);
  }
}

async function checkBackendHealth(healthUrl, fetchImpl = fetch) {
  let response;
  try {
    response = await fetchImpl(healthUrl, {
      headers: { accept: "application/json" },
      cache: "no-store",
      signal: timeoutSignal(2000)
    });
  } catch (error) {
    return { ready: false, detail: error.message };
  }
  if (!response.ok) return { ready: false, detail: `HTTP ${response.status}` };

  let body;
  try {
    body = await response.json();
  } catch {
    return { ready: false, detail: "健康检查响应不是 JSON" };
  }
  const data = body && typeof body === "object" ? (body.data && typeof body.data === "object" ? body.data : body) : null;
  if (!data) return { ready: false, detail: "健康检查响应缺少 data" };
  if (data.status === "ok" && data.database === "ok" && data.chain === "ok") {
    return { ready: true, health: data };
  }
  return {
    ready: false,
    detail: `status=${data.status ?? "?"}，database=${data.database ?? "?"}，chain=${data.chain ?? "?"}`
  };
}

async function waitForBackend(healthUrl, options = {}) {
  const {
    timeoutMs = 60000,
    fetchImpl = fetch,
    sleep = defaultSleep,
    onTick = () => {},
    now = Date.now,
    pollIntervalMs = 250
  } = options;
  const deadline = now() + timeoutMs;
  let last = "尚未收到响应";
  for (;;) {
    onTick();
    const result = await checkBackendHealth(healthUrl, fetchImpl);
    if (result.ready) return result.health;
    if (result.detail) last = result.detail;
    if (now() >= deadline) {
      throw new Error(`等待 Go 后端就绪超时（${formatSeconds(timeoutMs)}）：${healthUrl}（${last}）`);
    }
    await sleep(pollIntervalMs);
  }
}

async function checkVerifier(url, fetchImpl = fetch) {
  try {
    const response = await fetchImpl(url, { signal: timeoutSignal(2000) });
    if (!response.ok) return { ready: false, detail: `HTTP ${response.status}` };
    await response.arrayBuffer();
    return { ready: true };
  } catch (error) {
    return { ready: false, detail: error.message };
  }
}

async function waitForVerifier(url, options = {}) {
  const {
    timeoutMs = 30000,
    fetchImpl = fetch,
    sleep = defaultSleep,
    onTick = () => {},
    now = Date.now,
    pollIntervalMs = 250
  } = options;
  const deadline = now() + timeoutMs;
  let last = "尚未收到响应";
  for (;;) {
    onTick();
    const result = await checkVerifier(url, fetchImpl);
    if (result.ready) return;
    if (result.detail) last = result.detail;
    if (now() >= deadline) {
      throw new Error(`等待独立核验页就绪超时（${formatSeconds(timeoutMs)}）：${url}（${last}）`);
    }
    await sleep(pollIntervalMs);
  }
}

function buildGoBackend({ root: rootDir, tempDir, env, platform, spawnSyncImpl }) {
  const binary = path.join(tempDir, platform === "win32" ? "chainproof-demo-server.exe" : "chainproof-demo-server");
  const result = spawnSyncImpl("go", ["build", "-o", binary, "./cmd/server"], {
    cwd: path.join(rootDir, "backend"),
    env,
    stdio: "inherit",
    windowsHide: true
  });
  if (result.error) {
    throw new Error(`无法运行 go build（${result.error.message}）。请确认已安装 Go 1.25 并在 PATH 中。`);
  }
  if (result.status !== 0) {
    throw new Error(`构建 Go 后端失败（退出码 ${result.status ?? "未知"}）`);
  }
  return { command: binary, args: [] };
}

function buildGoBackendAsync({ root: rootDir, tempDir, env, platform, spawnImpl, onChild }) {
  const binary = path.join(tempDir, platform === "win32" ? "chainproof-demo-server.exe" : "chainproof-demo-server");
  return new Promise((resolve, reject) => {
    const child = spawnImpl("go", ["build", "-o", binary, "./cmd/server"], {
      cwd: path.join(rootDir, "backend"),
      env,
      stdio: "inherit",
      windowsHide: true,
      detached: platform !== "win32"
    });
    if (onChild) onChild(child);
    child.once("error", (error) => {
      reject(new Error(`无法运行 go build（${error.message}）。请确认已安装 Go 1.25 并在 PATH 中。`));
    });
    child.once("exit", (code, signal) => {
      if (code === 0) {
        resolve({ command: binary, args: [] });
      } else {
        reject(new Error(`构建 Go 后端失败（退出码 ${code ?? signal ?? "未知"}）`));
      }
    });
  });
}

function npmPrepareCommand(env, platform) {
  if (env.npm_execpath) {
    return { command: process.execPath, args: [env.npm_execpath, "run", "demo:handover:prepare"] };
  }
  return { command: "npm", args: ["run", "demo:handover:prepare"], shell: platform === "win32" };
}

function resolveChainCommand(rootDir, ports, platform) {
  const cli = path.join(rootDir, "node_modules", "hardhat", "internal", "cli", "cli.js");
  const args = ["node", "--hostname", "127.0.0.1", "--port", String(ports.rpc)];
  if (fs.existsSync(cli)) return { command: process.execPath, args: [cli, ...args] };
  return { command: "npx", args: ["hardhat", ...args], shell: platform === "win32" };
}

function resolveVerifierCommand(rootDir, ports, platform) {
  const cli = path.join(rootDir, "node_modules", "vite", "bin", "vite.js");
  const args = [
    "--config",
    "verifier/vite.config.mjs",
    "--host",
    "127.0.0.1",
    "--port",
    String(ports.verifier)
  ];
  if (fs.existsSync(cli)) return { command: process.execPath, args: [cli, ...args] };
  return { command: "npx", args: ["vite", ...args], shell: platform === "win32" };
}

async function runDemo(options = {}, deps = {}) {
  const rootDir = deps.root || root;
  const platform = deps.platform || process.platform;
  const env = deps.env || process.env;
  const spawnImpl = deps.spawn || spawn;
  const spawnSyncImpl = deps.spawnSync || spawnSync;
  const fetchImpl = deps.fetch || ((...args) => fetch(...args));
  const sleep = deps.sleep || defaultSleep;
  const log = deps.log || ((message) => console.log(message));
  const demoLog = (message) => log(`[demo] ${message}`);
  const ports = options.ports || resolvePorts(env);
  const withVerifier = Boolean(options.withVerifier);
  const rpcUrl = `http://127.0.0.1:${ports.rpc}`;
  const webUrl = `http://127.0.0.1:${ports.http}`;
  const verifierUrl = `http://127.0.0.1:${ports.verifier}`;
  const timeouts = {
    rpc: options.rpcTimeoutMs ?? 90000,
    backend: options.backendTimeoutMs ?? 60000,
    verifier: options.verifierTimeoutMs ?? 30000,
    portProbe: options.portProbeTimeoutMs ?? 1500,
    stop: options.stopTimeoutMs ?? 3000
  };
  const pollIntervalMs = options.pollIntervalMs ?? 250;

  let stopping = false;
  let fatalError = null;
  let resolveStop;
  const stopPromise = new Promise((resolve) => {
    resolveStop = resolve;
  });
  let rejectFatal;
  const fatalPromise = new Promise((_, reject) => {
    rejectFatal = reject;
  });
  fatalPromise.catch(() => {});

  const fail = (error) => {
    if (stopping || fatalError) return;
    fatalError = error;
    rejectFatal(error);
  };
  const requestStop = () => {
    if (stopping) return;
    stopping = true;
    resolveStop();
  };
  const checkRunning = () => {
    if (fatalError) throw fatalError;
    if (stopping) throw new StopRequested();
  };

  const children = [];
  let tempDir = null;
  const hasExited = (child) => child.exitCode !== null || child.signalCode !== null;

  const abortSignal = deps.signal || null;
  const onAbort = () => requestStop();
  if (abortSignal) {
    if (abortSignal.aborted) requestStop();
    else abortSignal.addEventListener("abort", onAbort, { once: true });
  }

  const killEntry = (entry, force = false) => {
    const child = entry.child;
    if (!child || !child.pid || entry.exited || hasExited(child)) return;
    if (platform === "win32") {
      const result = spawnSyncImpl("taskkill", ["/PID", String(child.pid), "/T", "/F"], {
        stdio: "ignore",
        windowsHide: true
      });
      if (result.error || result.status !== 0) {
        try {
          child.kill();
        } catch {
          // 进程可能已退出
        }
      }
    } else {
      try {
        process.kill(-child.pid, force ? "SIGKILL" : "SIGTERM");
      } catch {
        try {
          child.kill(force ? "SIGKILL" : "SIGTERM");
        } catch {
          // 进程可能已退出
        }
      }
    }
  };

  const start = (name, spec, spawnOptions = {}) => {
    const shortLived = Boolean(spawnOptions.shortLived);
    const child = spawnImpl(spec.command, spec.args || [], {
      cwd: spawnOptions.cwd || rootDir,
      env: spawnOptions.env || env,
      stdio: ["ignore", "pipe", "pipe"],
      windowsHide: true,
      shell: Boolean(spec.shell ?? spawnOptions.shell),
      detached: platform !== "win32"
    });
    const entry = { name, child, shortLived, expected: false, exited: false, exitInfo: null, exitedPromise: null };
    entry.exitedPromise = new Promise((resolve) => {
      child.once("exit", (code, signal) => {
        entry.exited = true;
        entry.exitInfo = { code, signal };
        resolve(entry.exitInfo);
        if (entry.expected || shortLived || stopping) return;
        fail(new Error(`${name} 意外退出（code=${code ?? "-"}，signal=${signal ?? "-"}）`));
      });
    });
    child.once("error", (error) => {
      if (entry.expected || stopping) return;
      fail(new Error(`${name} 启动失败：${error.message}`));
    });
    for (const stream of [child.stdout, child.stderr]) {
      if (!stream) continue;
      const lines = readline.createInterface({ input: stream, crlfDelay: Infinity });
      lines.on("line", (line) => log(`[${name}] ${line}`));
    }
    children.push(entry);
    return entry;
  };

  const emergencyCleanup = () => {
    stopping = true;
    for (const entry of [...children].reverse()) {
      entry.expected = true;
      const child = entry.child;
      if (!child || !child.pid || entry.exited || hasExited(child)) continue;
      if (platform === "win32") {
        spawnSyncImpl("taskkill", ["/PID", String(child.pid), "/T", "/F"], {
          stdio: "ignore",
          windowsHide: true
        });
      } else {
        try {
          process.kill(-child.pid, "SIGKILL");
        } catch {
          try {
            child.kill("SIGKILL");
          } catch {
            // 进程可能已退出
          }
        }
      }
    }
    if (tempDir) {
      try {
        fs.rmSync(tempDir, { recursive: true, force: true });
      } catch {
        // 退出阶段尽力清理
      }
      tempDir = null;
    }
  };
  const installExitHook = deps.installExitHook !== false;
  if (installExitHook) process.once("exit", emergencyCleanup);

  const cleanup = async () => {
    if (abortSignal) abortSignal.removeEventListener("abort", onAbort);
    if (installExitHook) process.removeListener("exit", emergencyCleanup);
    const activeEntries = [...children].reverse().filter((entry) => {
      entry.expected = true;
      const child = entry.child;
      return !entry.exited && child && child.pid && !hasExited(child);
    });
    await Promise.all(
      activeEntries.map(async (entry) => {
        const child = entry.child;
        killEntry(entry, false);
        if (platform !== "win32") {
          const finished = await waitWithTimeout(entry.exitedPromise, timeouts.stop);
          if (!finished && !hasExited(child)) {
            killEntry(entry, true);
            await waitWithTimeout(entry.exitedPromise, timeouts.stop);
          }
        } else {
          await waitWithTimeout(entry.exitedPromise, timeouts.stop);
        }
      })
    );
    if (tempDir) {
      try {
        fs.rmSync(tempDir, { recursive: true, force: true });
      } catch (error) {
        demoLog(`临时目录清理失败：${error.message}`);
      }
      tempDir = null;
    }
  };

  let info = null;
  try {
    checkRunning();
    demoLog(
      `检查端口：RPC ${ports.rpc}、后端 ${ports.http}${withVerifier ? `、核验页 ${ports.verifier}` : ""}...`
    );
    await assertPortsFree(ports, withVerifier, { timeoutMs: timeouts.portProbe });
    checkRunning();

    tempDir = fs.mkdtempSync(path.join(deps.tempRoot || os.tmpdir(), "chainproof-demo-"));

    // 并行编译 Go 后端与启动 Hardhat 本地链 + 统一准备，缩短冷启动串行链路；
    // 仍严格维持 chain -> prepare -> backend -> verifier 的启动顺序契约。
    const startBackendBuild = () => {
      if (deps.buildBackend) {
        return Promise.resolve().then(() =>
          deps.buildBackend({
            root: rootDir,
            tempDir,
            env,
            platform,
            spawnSyncImpl
          })
        );
      }
      if (deps.spawnSync && !deps.spawn) {
        return Promise.resolve().then(() =>
          buildGoBackend({
            root: rootDir,
            tempDir,
            env,
            platform,
            spawnSyncImpl
          })
        );
      }
      return buildGoBackendAsync({
        root: rootDir,
        tempDir,
        env,
        platform,
        spawnImpl,
        onChild(child) {
          const buildEntry = {
            name: "go-build",
            child,
            shortLived: true,
            expected: true,
            exited: false,
            exitInfo: null,
            exitedPromise: null
          };
          buildEntry.exitedPromise = new Promise((resolve) => {
            child.once("exit", (code, signal) => {
              buildEntry.exited = true;
              buildEntry.exitInfo = { code, signal };
              resolve(buildEntry.exitInfo);
            });
          });
          children.push(buildEntry);
        }
      });
    };

    const backendBuildPromise = startBackendBuild();
    backendBuildPromise.catch((error) => fail(error));

    const chainSpec = (deps.chainCommand || (() => resolveChainCommand(rootDir, ports, platform)))();
    demoLog("启动 Hardhat 本地链（同时后台编译 Go 后端）...");
    start("chain", chainSpec);
    await waitForRpc(rpcUrl, {
      timeoutMs: timeouts.rpc,
      fetchImpl,
      sleep,
      onTick: checkRunning,
      pollIntervalMs
    });
    checkRunning();
    demoLog(`本地链已就绪：${rpcUrl}（chainId ${HARDHAT_CHAIN_ID}）`);

    const prepareSpec = (deps.prepareCommand || (() => npmPrepareCommand(env, platform)))();
    const prepareEnv = {
      ...env,
      HANDOVER_RPC_URL: rpcUrl,
      HANDOVER_DEMO_HTTP_PORT: String(ports.http)
    };
    // 清单固定使用当前工作树内的默认位置，避免外部遗留的覆盖变量把部署写去别处。
    delete prepareEnv.HANDOVER_DEPLOYMENT_FILE;
    demoLog("运行统一准备：部署或复用两套合约、构建前端、写入本地配置...");
    const prepareEntry = start("prepare", prepareSpec, { env: prepareEnv, shortLived: true });
    const prepareResult = await Promise.race([
      prepareEntry.exitedPromise,
      stopPromise.then(() => {
        throw new StopRequested();
      }),
      fatalPromise
    ]);
    if (prepareResult.code !== 0) {
      throw new Error(
        `统一准备失败（code=${prepareResult.code ?? "-"}，signal=${prepareResult.signal ?? "-"}）。已停止本地链，请查看 [prepare] 日志。`
      );
    }
    checkRunning();
    demoLog("统一准备完成。");

    const builtBackend = await Promise.race([
      backendBuildPromise,
      stopPromise.then(() => {
        throw new StopRequested();
      }),
      fatalPromise
    ]);
    checkRunning();
    demoLog("Go 后端构建完成（临时二进制，不写入仓库）。");

    const backendEnv = {
      ...env,
      HTTP_PORT: String(ports.http),
      CHAIN_ID: String(HARDHAT_CHAIN_ID),
      CHAIN_RPC_URL: rpcUrl,
      HANDOVER_RPC_URL: rpcUrl,
      HANDOVER_DEPLOYMENT_FILE: path.join(rootDir, "handover-deployments", "handoverLocal.json"),
      INDEXER_ENABLED: "true",
      WEB_ENABLED: "true",
      WEB_DIR: path.join(rootDir, "dist")
    };
    demoLog("启动 Go 后端...");
    start("backend", builtBackend, { cwd: path.join(rootDir, "backend"), env: backendEnv });
    await waitForBackend(`${webUrl}/health`, {
      timeoutMs: timeouts.backend,
      fetchImpl,
      sleep,
      onTick: checkRunning,
      pollIntervalMs
    });
    demoLog(`Go 后端已就绪：${webUrl}/health`);

    if (withVerifier) {
      const verifierSpec = (
        deps.verifierCommand || (() => resolveVerifierCommand(rootDir, ports, platform))
      )();
      demoLog("启动独立核验页...");
      start("verifier", verifierSpec, { env: { ...env, BROWSER: "none" } });
      await waitForVerifier(verifierUrl, {
        timeoutMs: timeouts.verifier,
        fetchImpl,
        sleep,
        onTick: checkRunning,
        pollIntervalMs
      });
      demoLog(`独立核验页已就绪：${verifierUrl}`);
    }

    info = {
      root: rootDir,
      rpcUrl,
      webUrl,
      healthUrl: `${webUrl}/health`,
      verifierUrl: withVerifier ? verifierUrl : null,
      chainId: HARDHAT_CHAIN_ID,
      ports: { ...ports }
    };
    demoLog("演示环境已就绪：");
    demoLog(`  统一工作台：${webUrl}`);
    if (withVerifier) demoLog(`  独立核验页：${verifierUrl}`);
    demoLog(`  版本登记 RPC：${rpcUrl}（chain ID ${HARDHAT_CHAIN_ID}）`);
    demoLog("按 Ctrl+C 或 GoLand 的停止按钮，将关闭本次启动的全部进程。");

    if (options.onReady) await options.onReady(info);
    await Promise.race([stopPromise, fatalPromise]);
    return { stopped: true, info };
  } catch (error) {
    if (error instanceof StopRequested || (stopping && !fatalError)) {
      return { stopped: true, info };
    }
    throw error;
  } finally {
    requestStop();
    await cleanup();
  }
}

async function main() {
  let options;
  try {
    options = parseArgs(process.argv.slice(2));
  } catch (error) {
    console.error(`[demo] ${error.message}`);
    process.exitCode = 1;
    return;
  }
  if (options.help) {
    console.log(helpText());
    return;
  }

  const controller = new AbortController();
  const signals = process.platform === "win32" ? ["SIGINT", "SIGTERM", "SIGBREAK"] : ["SIGINT", "SIGTERM", "SIGHUP"];
  const onSignal = () => {
    if (controller.signal.aborted) return;
    console.log("[demo] 收到停止信号，正在关闭本次启动的全部进程...");
    controller.abort();
  };
  for (const signal of signals) process.on(signal, onSignal);
  try {
    await runDemo(options, { signal: controller.signal });
  } catch (error) {
    console.error(`[demo] ${error.message}`);
    process.exitCode = 1;
  } finally {
    for (const signal of signals) process.removeListener(signal, onSignal);
  }
}

module.exports = {
  assertPortsFree,
  checkBackendHealth,
  checkRpc,
  helpText,
  isPortListening,
  parseArgs,
  resolvePorts,
  runDemo,
  waitForBackend,
  waitForRpc,
  waitForVerifier
};

if (require.main === module) {
  main();
}
