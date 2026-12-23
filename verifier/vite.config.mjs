import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

const root = fileURLToPath(new URL(".", import.meta.url));
const sharedLibrary = fileURLToPath(new URL("../src/lib/", import.meta.url));
const dependencies = fileURLToPath(new URL("../node_modules/", import.meta.url));

export default defineConfig({
  root,
  base: "./",
  server: {
    host: "127.0.0.1",
    port: 5174,
    strictPort: true,
    fs: { allow: [root, sharedLibrary, dependencies] }
  },
  build: {
    outDir: fileURLToPath(new URL("../dist/verifier/", import.meta.url)),
    emptyOutDir: true
  }
});
