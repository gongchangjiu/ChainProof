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
let nodeProcess = null;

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

function stopNode() {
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

  log("启动 Hardhat 本地链（此窗口保持运行，Ctrl+C 停止）...");
  nodeProcess = spawn("npx", ["hardhat", "node"], {
    cwd: root,
    stdio: "inherit",
    shell: isWindows
  });

  try {
    await waitForRpc("http://127.0.0.1:8545");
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
