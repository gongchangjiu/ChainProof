import fs from "node:fs";
import path from "node:path";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

function normalizeFilePath(filePath) {
  const resolved = path.resolve(filePath).replace(/\\/g, "/");
  return process.platform === "win32" ? resolved.toLowerCase() : resolved;
}

// 拦截前端对 src/deployment.json 的导入：仅注入元数据（剔除冗余大型 JSON ABI），
// 磁盘上的 src/deployment.json 仍保持完整供 Go 后端与脚本读取，同时支持 dev 热重载。
export function stripDeploymentAbiPlugin() {
  let deploymentFile = path.resolve(process.cwd(), "src", "deployment.json");
  let normalizedDeploymentFile = normalizeFilePath(deploymentFile);

  return {
    name: "chainproof-strip-deployment-abi",
    enforce: "pre",
    configResolved(config) {
      deploymentFile = path.resolve(config.root || process.cwd(), "src", "deployment.json");
      normalizedDeploymentFile = normalizeFilePath(deploymentFile);
    },
    load(id) {
      const cleanId = id.split("?")[0];
      if (normalizeFilePath(cleanId) !== normalizedDeploymentFile) return null;
      this.addWatchFile(deploymentFile);
      const raw = JSON.parse(fs.readFileSync(deploymentFile, "utf8"));
      const { abi: _ignored, ...meta } = raw;
      return JSON.stringify(meta);
    },
    handleHotUpdate(ctx) {
      if (normalizeFilePath(ctx.file) !== normalizedDeploymentFile) return;
      const modules = ctx.server.moduleGraph.getModulesByFile(ctx.file);
      if (modules) {
        for (const mod of modules) {
          ctx.server.moduleGraph.invalidateModule(mod);
        }
      }
    }
  };
}

export default defineConfig({
  plugins: [stripDeploymentAbiPlugin(), react()],
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    proxy: {
      "/api": {
        target: "http://127.0.0.1:18080",
        changeOrigin: true
      }
    }
  },
  build: {
    outDir: "dist",
    rollupOptions: {
      output: {
        manualChunks(id) {
          const normalized = id.replace(/\\/g, "/");
          if (
            normalized.includes("/node_modules/react/") ||
            normalized.includes("/node_modules/react-dom/") ||
            normalized.includes("/node_modules/scheduler/")
          ) {
            return "vendor-react";
          }
          if (
            normalized.includes("/node_modules/ethers/") ||
            normalized.includes("/node_modules/@noble/") ||
            normalized.includes("/node_modules/@scure/")
          ) {
            return "vendor-ethers";
          }
          return undefined;
        }
      }
    }
  }
});
