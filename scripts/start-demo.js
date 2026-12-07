/**
 * 一键启动本地演示环境：
 * 1. 启动 Hardhat 本地链（保持运行）
 * 2. 部署合约、写入演示数据
 * 3. 构建前端静态文件（由 Go 后端托管）
 *
 * 用法：npm run demo
 */
const { spawn, spawnSync } = require("child_process");
const path = require("path");

const root = path.resolve(__dirname, "..");
const isWindows = process.platform === "win32";
const rpcUrl = "http://127.0.0.1:8545";
let nodeProcess = null;
let stopping = false;

function log(message) {
  console.log(`[demo] ${message}`);
}

function runNpmScript(script, label) {
  log(label);
  // 直接通过当前 Node 执行 npm-cli，避免 Windows + Node 24 下
  // spawn({ shell: true }) 退出时触发 libuv 断言并误判部署失败。
  const npmCli = process.env.npm_execpath;
  const result = npmCli
    ? spawnSync(process.execPath, [npmCli, "run", script], {
        cwd: root,
        stdio: "inherit"
      })
    : spawnSync("npm", ["run", script], {
        cwd: root,
        stdio: "inherit",
        shell: isWindows
      });
  if (result.status !== 0) {
    throw new Error(`${label.replace(/\.\.\.$/, "")}失败，退出码 ${result.status}`);
  }
}

function isConnectionRefused(error) {
  const cause = error && error.cause;
  const codes = [cause && cause.code];
  if (cause && Array.isArray(cause.errors)) {
    codes.push(...cause.errors.map((item) => item && item.code));
  }
  return codes.includes("ECONNREFUSED");
}

// 8545 已有监听时直接失败：否则新节点会静默退出，脚本继续连旧链并二次部署。
async function assertPortFree(url) {
  try {
    await fetch(url, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
      signal: AbortSignal.timeout(2000)
    });
  } catch (error) {
    if (isConnectionRefused(error)) {
      return; // 端口无人监听
    }
    throw new Error(
      `检查 ${url} 失败（${(error.cause && error.cause.code) || error.message}），` +
        "无法确认 8545 是否被占用，请先排查端口"
    );
  }
  throw new Error("8545 已被占用：请先结束旧 Hardhat 节点（或换端口），避免连到旧链并重复部署");
}

async function waitForRpc(url, timeoutMs = 90000) {
  const startedAt = Date.now();
  while (Date.now() - startedAt < timeoutMs) {
    try {
      const response = await fetch(url, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          jsonrpc: "2.0",
          id: 1,
          method: "eth_chainId",
          params: []
        })
      });
      if (response.ok) return;
    } catch {
      // 节点尚未就绪，继续等待
    }
    await new Promise((resolve) => setTimeout(resolve, 500));
  }
  throw new Error("等待本地链启动超时，请检查 8545 端口是否被占用");
}

function startNode() {
  // 与 runNpmScript 同理：直接由当前 Node 执行 Hardhat CLI，避免 Windows 下 shell 差异。
  try {
    const hardhatCli = require.resolve("hardhat/internal/cli/cli.js");
    return spawn(process.execPath, [hardhatCli, "node"], {
      cwd: root,
      stdio: "inherit"
    });
  } catch {
    return spawn("npx", ["hardhat", "node"], {
      cwd: root,
      stdio: "inherit",
      shell: isWindows
    });
  }
}

function stopNode() {
  stopping = true;
  if (!nodeProcess) return;
  const pid = nodeProcess.pid;
  nodeProcess = null;
  if (!pid) return;

  if (isWindows) {
    spawnSync("taskkill", ["/pid", String(pid), "/T", "/F"], { stdio: "ignore" });
  } else {
    try {
      process.kill(pid, "SIGTERM");
    } catch {
      // 进程已退出
    }
  }
}

async function main() {
  if (process.argv.includes("--help")) {
    console.log("用法：npm run demo");
    console.log("启动本地链、部署合约、写入演示数据并构建前端静态文件。");
    return;
  }

  log("检查 8545 端口...");
  try {
    await assertPortFree(rpcUrl);
  } catch (error) {
    console.error(`[demo] ${error.message}`);
    process.exit(1);
  }

  try {
    log("启动 Hardhat 本地链（此窗口保持运行，Ctrl+C 停止）...");
    nodeProcess = startNode();
    nodeProcess.once("error", (error) => {
      if (stopping) return;
      console.error(`[demo] 无法启动 hardhat node：${error.message}`);
      process.exit(1);
    });
    nodeProcess.once("exit", (code, signal) => {
      if (stopping) return;
      nodeProcess = null;
      console.error(
        `[demo] hardhat node 意外退出（code=${code}, signal=${signal || "-"}），已停止后续部署`
      );
      process.exit(1);
    });

    await waitForRpc(rpcUrl);
    log("本地链已就绪：http://127.0.0.1:8545");

    runNpmScript("deploy:local", "部署合约...");
    runNpmScript("seed:local", "写入演示数据...");
    runNpmScript("build", "构建前端静态文件...");

    log("启动完成。");
    log("下一步：在 GoLand 运行后端，然后访问 http://127.0.0.1:8080");
    log("（前端静态文件由后端托管；修改前端后重新执行 npm run build）");
  } catch (error) {
    console.error(`[demo] ${error.message}`);
    stopNode();
    process.exit(1);
  }
}

process.on("SIGINT", () => {
  log("正在停止本地链...");
  stopNode();
  process.exit(0);
});

process.on("SIGTERM", () => {
  stopNode();
  process.exit(0);
});

process.on("exit", stopNode);

main();
