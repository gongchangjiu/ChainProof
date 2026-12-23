import assert from "node:assert/strict";
import test from "node:test";
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";

import { pdfHash, pdfHashAsync } from "../src/lib/handover.mjs";
import { verifyHandover } from "../src/lib/handover-verifier.mjs";

const require = createRequire(import.meta.url);
const esbuild = require("esbuild");
const Module = require("node:module");
const vectors = require("../test/fixtures/handover-v1.json");
const { Interface, toBeHex } = require("ethers");

// 仓库 package.json 声明 "type": "commonjs"，Node 原生 loader 会把 .js 视作 CJS；
// 复用 Vite 自带的 esbuild 将前端 ESM 源码内存编译为 CJS 在内存加载，零额外依赖、不落盘临时文件。
function loadFrontendEsm(relPath, transform = (src) => src) {
  const fullPath = path.resolve(process.cwd(), relPath);
  const src = transform(fs.readFileSync(fullPath, "utf8"));
  const compiled = esbuild.transformSync(src, {
    loader: "js",
    format: "cjs",
    sourcefile: fullPath
  });
  const mod = new Module(fullPath);
  mod.filename = fullPath;
  mod.paths = Module._nodeModulePaths(path.dirname(fullPath));
  mod._compile(compiled.code, fullPath);
  return mod.exports;
}

const {
  buildMerkleTree,
  getProof,
  submissionLeaf,
  verifyBatchManifestLocal
} = loadFrontendEsm("src/lib/merkle.js");
const { stripDeploymentAbiPlugin } = loadFrontendEsm("vite.config.js");

test("verifyBatchManifestLocal validates intact manifest and rejects tampered cases (KI-15)", () => {
  const submissions = [
    {
      id: 1,
      assignmentId: 10,
      fileName: "a.pdf",
      fileHash: "0x" + "11".repeat(32),
      submitter: "0x70997970C51812dc3A010C7d01b50e0d17dc79C8",
      timestamp: 1700000001
    },
    {
      id: 2,
      assignmentId: 10,
      fileName: "b.pdf",
      fileHash: "0x" + "22".repeat(32),
      submitter: "0x3C44CdDdB6a900fa2b585dd299e03d12FA4293BC",
      timestamp: 1700000002
    }
  ];
  const leaves = submissions.map(submissionLeaf);
  const { root, layers } = buildMerkleTree(leaves);
  const manifest = {
    version: 1,
    batchId: 1,
    root,
    count: 2,
    entries: submissions.map((s, idx) => ({
      submissionId: s.id,
      assignmentId: s.assignmentId,
      fileName: s.fileName,
      fileHash: s.fileHash,
      submitter: s.submitter,
      timestamp: s.timestamp,
      leaf: leaves[idx],
      proof: getProof(layers, idx)
    }))
  };
  const chainBatch = { id: 1, root, count: 2 };

  // 正常清单应通过
  const ok = verifyBatchManifestLocal(manifest, chainBatch);
  assert.equal(ok.ok, true);
  assert.equal(ok.passed, 2);

  // 篡改 fileHash 但保留原 leaf/proof -> 必须被重算叶子识破
  const tamperedHash = structuredClone(manifest);
  tamperedHash.entries[0].fileHash = "0x" + "99".repeat(32);
  assert.equal(verifyBatchManifestLocal(tamperedHash, chainBatch).ok, false);

  // 少条 -> 必须拒绝
  const missingEntry = structuredClone(manifest);
  missingEntry.entries = [missingEntry.entries[0]];
  assert.equal(verifyBatchManifestLocal(missingEntry, chainBatch).ok, false);

  // 重复 submissionId -> 必须拒绝
  const dupId = structuredClone(manifest);
  dupId.entries[1] = structuredClone(dupId.entries[0]);
  assert.equal(verifyBatchManifestLocal(dupId, chainBatch).ok, false);

  // 空 proof 对多叶批次 -> 必须拒绝（KI-23）
  const emptyProof = structuredClone(manifest);
  emptyProof.entries[0].proof = [];
  assert.equal(verifyBatchManifestLocal(emptyProof, chainBatch).ok, false);

  // 篡改顶层 manifest.root -> 必须拒绝
  const tamperedTopRoot = structuredClone(manifest);
  tamperedTopRoot.root = "0x" + "ff".repeat(32);
  assert.equal(verifyBatchManifestLocal(tamperedTopRoot, chainBatch).ok, false);

  // 篡改顶层 manifest.count -> 必须拒绝
  const tamperedTopCount = structuredClone(manifest);
  tamperedTopCount.count = 999;
  assert.equal(verifyBatchManifestLocal(tamperedTopCount, chainBatch).ok, false);

  // 篡改顶层 manifest.batchId -> 必须拒绝
  const tamperedTopBatchId = structuredClone(manifest);
  tamperedTopBatchId.batchId = 99;
  assert.equal(verifyBatchManifestLocal(tamperedTopBatchId, chainBatch).ok, false);
});

test("pdfHashAsync matches sync pdfHash and falls back when crypto.subtle is unavailable", async () => {
  const bytes = new TextEncoder().encode("ChainProof handover fallback test payload");
  const expected = pdfHash(bytes);
  assert.equal(await pdfHashAsync(bytes), expected);

  const originalCrypto = Object.getOwnPropertyDescriptor(globalThis, "crypto");
  Object.defineProperty(globalThis, "crypto", {
    value: undefined,
    configurable: true,
    writable: true
  });
  try {
    assert.equal(await pdfHashAsync(bytes), expected);
  } finally {
    if (originalCrypto) {
      Object.defineProperty(globalThis, "crypto", originalCrypto);
    }
  }
});

test("verifyHandover deduplicates identical RPC calls within a single v2 verification", async () => {
  const hash = (number) => toBeHex(number, 32);
  const trust = {
    schemaVersion: 1,
    chainId: vectors.domain.chainId,
    address: vectors.domain.verifyingContract,
    genesisHash: hash(10),
    deploymentTxHash: hash(11),
    deploymentBlock: 1,
    deploymentBlockHash: hash(12),
    sender: vectors.versions[0].message.sender,
    receiver: vectors.versions[0].message.receiver
  };
  const anchor = "0x" + "55".repeat(20);
  const contract = new Interface([
    "event BatchAnchored(uint256 indexed batchId, bytes32 indexed root, uint32 count, address indexed anchor)",
    "function getBatch(uint256) view returns (bytes32 root, uint32 count, address anchor)"
  ]);
  const credentials = vectors.versions.map((v) => ({
    schemaVersion: 1,
    domain: vectors.domain,
    delivery: v.message,
    genesisHash: trust.genesisHash,
    senderSignature: v.senderSignature,
    receiverSignature: v.receiverSignature,
    title: v.title,
    changeNote: v.changeNote,
    versionCommitment: v.commitment,
    leaf: v.leaf,
    proof: v.proof,
    batchId: "1",
    root: vectors.root,
    count: 2,
    txHash: hash(13),
    blockHash: hash(14),
    blockNumber: "2",
    blockTimestamp: 1700000002,
    logIndex: 0,
    anchor
  }));
  const c = credentials[1];

  let rpcCalls = 0;
  const rpc = async (method, params) => {
    rpcCalls += 1;
    switch (method) {
      case "eth_chainId":
        return "0x7a69";
      case "eth_getBlockByNumber": {
        const height = BigInt(params[0]);
        return {
          hash:
            height === 0n
              ? trust.genesisHash
              : height === 1n
                ? trust.deploymentBlockHash
                : c.blockHash,
          number: params[0],
          timestamp: toBeHex(c.blockTimestamp)
        };
      }
      case "eth_getTransactionReceipt": {
        if (params[0] === trust.deploymentTxHash) {
          return {
            status: "0x1",
            transactionHash: trust.deploymentTxHash,
            contractAddress: trust.address,
            blockNumber: "0x1",
            blockHash: trust.deploymentBlockHash
          };
        }
        const encoded = contract.encodeEventLog(contract.getEvent("BatchAnchored"), [
          c.batchId,
          c.root,
          c.count,
          anchor
        ]);
        return {
          status: "0x1",
          transactionHash: c.txHash,
          blockNumber: toBeHex(c.blockNumber),
          blockHash: c.blockHash,
          logs: [
            {
              ...encoded,
              address: trust.address,
              blockHash: c.blockHash,
              transactionHash: c.txHash,
              logIndex: "0x0",
              blockNumber: toBeHex(c.blockNumber)
            }
          ]
        };
      }
      case "eth_call":
        return contract.encodeFunctionResult("getBatch", [c.root, c.count, anchor]);
      default:
        throw new Error(`Unexpected RPC ${method}`);
    }
  };

  const report = await verifyHandover({
    pdf: new TextEncoder().encode(vectors.versions[1].pdf),
    credential: c,
    trust,
    parentCredential: credentials[0],
    rpc
  });
  assert.equal(report.status, "verified");
  // 原实现 v2+parent 需要 12 次 RPC，去重后应精确压缩到 7 次以内（chainId + 3 blocks + 2 receipts + 1 call = 7）
  assert.ok(rpcCalls <= 7, `expected deduplicated rpcCalls <= 7, got ${rpcCalls}`);

  // 篡改 blockHash 且 eth_call 对未知块返回 RPC 错误时，仍必须先以回执不匹配归类为 mismatch 而非 unavailable
  const tampered = { ...c, blockHash: hash(999) };
  const strictRpc = async (method, params) => {
    if (method === "eth_call" && params[1]?.blockHash === tampered.blockHash) {
      throw new Error("block not found");
    }
    return rpc(method, params);
  };
  const tamperedReport = await verifyHandover({
    pdf: new TextEncoder().encode(vectors.versions[1].pdf),
    credential: tampered,
    trust,
    parentCredential: credentials[0],
    rpc: strictRpc
  });
  assert.equal(tamperedReport.status, "mismatch");
  assert.equal(tamperedReport.checks.anchor.status, "mismatch");
});

test("stripDeploymentAbiPlugin removes abi, matches POSIX/Windows paths, and invalidates HMR modules", () => {
  const plugin = stripDeploymentAbiPlugin();
  plugin.configResolved({ root: process.cwd() });
  const target = path.resolve(process.cwd(), "src", "deployment.json");
  const posixTarget = target.replace(/\\/g, "/");
  const disk = JSON.parse(fs.readFileSync(target, "utf8"));
  const watched = [];
  const loaded = plugin.load.call({ addWatchFile: (f) => watched.push(f) }, posixTarget);
  assert.ok(loaded, "plugin should intercept src/deployment.json with POSIX separators");
  const parsed = JSON.parse(loaded);
  assert.equal(parsed.abi, undefined);
  assert.equal(parsed.address, disk.address);
  assert.equal(parsed.rpcUrl, disk.rpcUrl);
  assert.equal(watched.length, 1);

  const fakeMod = { id: posixTarget };
  const invalidated = [];
  plugin.handleHotUpdate({
    file: posixTarget,
    server: {
      moduleGraph: {
        getModulesByFile: (file) => (file === posixTarget ? new Set([fakeMod]) : new Set()),
        invalidateModule: (mod) => invalidated.push(mod)
      }
    }
  });
  assert.deepEqual(invalidated, [fakeMod]);
});

test("api.js skips redundant /auth/me, coalesces concurrent 401 reauth, retries FormData upload, and guards account switches", async () => {
  const originalFetch = globalThis.fetch;
  let tokenSeq = 0;
  let authMeCalls = 0;
  let nonceCalls = 0;
  let loginCalls = 0;
  let expiredOnce = false;
  let uploadAttempts = 0;

  const api = loadFrontendEsm("src/lib/api.js", (src) =>
    src.replace('import.meta.env.VITE_API_BASE || "/api/v1"', '"http://127.0.0.1:18080/api/v1"')
  );

  globalThis.fetch = async (url, init = {}) => {
    const u = String(url);
    const authHeader = init.headers?.Authorization || "";

    if (u.endsWith("/auth/nonce")) {
      nonceCalls += 1;
      return new Response(
        JSON.stringify({ code: 0, data: { nonce: `n-${nonceCalls}`, message: `sign-${nonceCalls}` } }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      );
    }
    if (u.endsWith("/auth/login")) {
      loginCalls += 1;
      tokenSeq += 1;
      const body = JSON.parse(init.body);
      return new Response(
        JSON.stringify({
          code: 0,
          data: {
            token: `tok-${tokenSeq}`,
            expiresIn: 3600,
            user: { id: tokenSeq, walletAddress: body.address, role: "teacher" }
          }
        }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      );
    }
    if (u.endsWith("/auth/me")) {
      authMeCalls += 1;
      return new Response(
        JSON.stringify({ code: 0, data: { id: 1, role: "teacher" } }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      );
    }
    if (u.endsWith("/courses")) {
      if (expiredOnce && authHeader === "Bearer tok-1") {
        return new Response(
          JSON.stringify({ code: 40101, message: "expired" }),
          { status: 401, headers: { "Content-Type": "application/json" } }
        );
      }
      return new Response(JSON.stringify({ code: 0, data: [{ id: 1 }] }), {
        status: 200,
        headers: { "Content-Type": "application/json" }
      });
    }
    if (u.endsWith("/files")) {
      uploadAttempts += 1;
      assert.ok(init.body instanceof FormData, "upload body must be fresh FormData");
      if (uploadAttempts === 1) {
        return new Response(JSON.stringify({ code: 40101, message: "expired" }), {
          status: 401,
          headers: { "Content-Type": "application/json" }
        });
      }
      return new Response(JSON.stringify({ code: 0, data: { fileId: 9 } }), {
        status: 201,
        headers: { "Content-Type": "application/json" }
      });
    }
    throw new Error(`Unexpected fetch URL: ${u}`);
  };

  try {
    const walletA = {
      account: "0x70997970C51812dc3A010C7d01b50e0d17dc79C8",
      signer: { signMessage: async (msg) => `sig:${msg}` }
    };

    // 1. 首次请求登录，连续调用 3 次 fetchCourses 不应发任何 /auth/me
    await api.fetchCourses(walletA);
    await api.fetchCourses(walletA);
    await api.fetchCourses(walletA);
    assert.equal(loginCalls, 1);
    assert.equal(authMeCalls, 0);

    // 2. 令牌过期后 3 个并发请求同时遇 401 -> singleflight 合并为 1 次重登
    expiredOnce = true;
    const batchResults = await Promise.all([
      api.fetchCourses(walletA),
      api.fetchCourses(walletA),
      api.fetchCourses(walletA)
    ]);
    assert.equal(batchResults.length, 3);
    assert.equal(loginCalls, 2, "concurrent 401 should coalesce into one re-login");

    // 3. 文件上传遇 401 后重新构造 FormData 重试成功
    const fakeFile = new File(["hello"], "demo.txt", { type: "text/plain" });
    const uploaded = await api.uploadFileToServer(walletA, fakeFile, "0x" + "aa".repeat(32));
    assert.equal(uploaded.fileId, 9);
    assert.equal(uploadAttempts, 2);

    // 4. 切号（clearApiToken）拦截在途旧签名与 /auth/login 写回并阻止跨号发出请求（KI-16）
    api.clearApiToken();
    let resolveSign;
    const slowWallet = {
      account: "0x3C44CdDdB6a900fa2b585dd299e03d12FA4293BC",
      signer: {
        signMessage: () =>
          new Promise((resolve) => {
            resolveSign = resolve;
          })
      }
    };
    const pendingLogin = api.ensureApiLogin(slowWallet).catch((err) => err);
    await new Promise((r) => setTimeout(r, 15));
    api.clearApiToken(); // 模拟用户在弹窗期间切号
    resolveSign("sig:stale");
    const outcome = await pendingLogin;
    assert.ok(outcome instanceof Error);
    assert.equal(api.getApiToken(), "", "stale login must not write back token after account switch");

    // 5. 导出的 withApiAuth 可供 Handover 等模块透明处理服务端 401 失效
    let handoverAttempts = 0;
    const handoverResult = await api.withApiAuth(walletA, async () => {
      handoverAttempts += 1;
      if (handoverAttempts === 1) {
        throw Object.assign(new Error("token revoked"), { status: 401 });
      }
      return { ok: true, token: api.getApiToken() };
    });
    assert.equal(handoverAttempts, 2);
    assert.equal(handoverResult.ok, true);

    // 6. 401 重登弹窗期间有新请求进入 ensureApiLogin，必须共享同一单飞锁而非并发二次弹签顶掉 nonce
    let releaseReauthSign;
    let reauthSignCount = 0;
    const slowReauthWallet = {
      account: walletA.account,
      signer: {
        signMessage: (msg) => {
          reauthSignCount += 1;
          return new Promise((resolve) => {
            releaseReauthSign = () => resolve(`sig:${msg}`);
          });
        }
      }
    };
    const beforeReauthNonceCalls = nonceCalls;
    let first401Sent = false;
    const req401 = api.withApiAuth(slowReauthWallet, async () => {
      if (!first401Sent) {
        first401Sent = true;
        throw Object.assign(new Error("expired"), { status: 401 });
      }
      return "recovered";
    });
    // 等待 req401 进入 reauthAfter401 并阻塞在 signMessage
    await new Promise((r) => setTimeout(r, 15));
    const concurrentEnsure = api.ensureApiLogin(slowReauthWallet);
    await new Promise((r) => setTimeout(r, 15));
    assert.equal(reauthSignCount, 1, "ensureApiLogin during 401 reauth must reuse singleflight lock");
    assert.equal(nonceCalls - beforeReauthNonceCalls, 1, "must not fetch a second nonce during 401 reauth");
    releaseReauthSign();
    assert.equal(await req401, "recovered");
    assert.ok(await concurrentEnsure);

    // 7. fetchServerManifests 在遇到用户拒签（ACTION_REJECTED）时立即中止全部 worker，不循环反复弹窗
    api.clearApiToken();
    const prevFetch = globalThis.fetch;
    let rejectPromptCount = 0;
    const rejectingWallet = {
      account: "0x90F79bf6EB2c4f870365E785982E1f101E93b906",
      signer: {
        signMessage: async (msg) => {
          if (msg === "sign-reject-after-first") {
            rejectPromptCount += 1;
            const err = new Error("user rejected signing");
            err.code = "ACTION_REJECTED";
            throw err;
          }
          return `sig:${msg}`;
        }
      }
    };
    let manifestReauthNonce = false;
    globalThis.fetch = async (url, init = {}) => {
      const u = String(url);
      if (u.endsWith("/auth/nonce")) {
        const message = manifestReauthNonce ? "sign-reject-after-first" : "sign-initial";
        return new Response(JSON.stringify({ code: 0, data: { nonce: "n", message } }), {
          status: 200,
          headers: { "Content-Type": "application/json" }
        });
      }
      if (u.endsWith("/auth/login")) {
        return new Response(
          JSON.stringify({
            code: 0,
            data: { token: "tok-m1", expiresIn: 3600, user: { id: 99, role: "teacher" } }
          }),
          { status: 200, headers: { "Content-Type": "application/json" } }
        );
      }
      if (u.endsWith("/batches")) {
        manifestReauthNonce = true;
        return new Response(
          JSON.stringify({
            code: 0,
            data: {
              items: Array.from({ length: 12 }, (_, i) => ({
                hasManifest: true,
                batch: { id: i + 1 }
              }))
            }
          }),
          { status: 200, headers: { "Content-Type": "application/json" } }
        );
      }
      if (u.includes("/manifest")) {
        return new Response(JSON.stringify({ code: 40101, message: "expired" }), {
          status: 401,
          headers: { "Content-Type": "application/json" }
        });
      }
      return prevFetch(url, init);
    };
    await assert.rejects(() => api.fetchServerManifests(rejectingWallet), { code: "ACTION_REJECTED" });
    assert.equal(rejectPromptCount, 1, "wallet rejection must abort all manifest workers immediately");

    // 8. fetchServerManifests 在初始 /batches 请求期间发生登出/切号，后续 worker 不得重登旧钱包或清掉新会话
    api.clearApiToken();
    let oldNonceCount = 0;
    let oldLoginCount = 0;
    let releaseBatches;
    const batchesInFlight = new Promise((resolve) => {
      releaseBatches = resolve;
    });
    const oldWallet = {
      account: "0x15d34AAf54267DB7D7c367839AAf71A00a2C6A65",
      signer: { signMessage: async (msg) => `sig:${msg}` }
    };
    const newWallet = {
      account: "0x9965507D1a55bcC2695C58ba16FB37d819B0A4dc",
      signer: { signMessage: async (msg) => `sig:${msg}` }
    };
    globalThis.fetch = async (url, init = {}) => {
      const u = String(url);
      if (u.endsWith("/auth/nonce")) {
        const body = JSON.parse(init.body);
        if (body.address.toLowerCase() === oldWallet.account.toLowerCase()) oldNonceCount += 1;
        return new Response(JSON.stringify({ code: 0, data: { nonce: "n", message: `msg-${body.address}` } }), {
          status: 200,
          headers: { "Content-Type": "application/json" }
        });
      }
      if (u.endsWith("/auth/login")) {
        const body = JSON.parse(init.body);
        const isOld = body.address.toLowerCase() === oldWallet.account.toLowerCase();
        if (isOld) oldLoginCount += 1;
        return new Response(
          JSON.stringify({
            code: 0,
            data: {
              token: isOld ? "tok-old" : "tok-new",
              expiresIn: 3600,
              user: { id: isOld ? 1 : 2, walletAddress: body.address, role: "teacher" }
            }
          }),
          { status: 200, headers: { "Content-Type": "application/json" } }
        );
      }
      if (u.endsWith("/batches")) {
        await batchesInFlight;
        return new Response(
          JSON.stringify({
            code: 0,
            data: { items: [{ hasManifest: true, batch: { id: 1 } }] }
          }),
          { status: 200, headers: { "Content-Type": "application/json" } }
        );
      }
      if (u.includes("/manifest")) {
        throw new Error("stale worker must never call /manifest after logout/account switch");
      }
      return prevFetch(url, init);
    };

    const staleManifestTask = api.fetchServerManifests(oldWallet);
    await new Promise((r) => setTimeout(r, 15));
    // 模拟用户在 /batches 尚未返回时登出并切到新账号登录
    api.clearApiToken();
    await api.ensureApiLogin(newWallet);
    assert.equal(api.getApiToken(), "tok-new");
    releaseBatches();
    const staleResult = await staleManifestTask;
    assert.deepEqual(staleResult, []);
    assert.equal(oldNonceCount, 1, "stale fetchServerManifests must not request a second nonce for old wallet");
    assert.equal(oldLoginCount, 1, "stale fetchServerManifests must not re-login old wallet");
    assert.equal(api.getApiToken(), "tok-new", "stale fetchServerManifests must not clear or overwrite new account token");
  } finally {
    globalThis.fetch = originalFetch;
    api.clearApiToken();
  }
});

test("similarity.js counts Unicode code points accurately for non-BMP characters", async () => {
  const { compareTextFiles } = loadFrontendEsm("src/lib/similarity.js");
  // 10 个不同非 BMP 码点（每个占 2 个 UTF-16 code units，共 20 code units，但仅 10 个 Unicode 码点）
  const text = "𐐷𐐸𐐹𐐺𐐻𐐼𐐽𐐾𐐿𐑀";
  const fakeFile = { text: async () => text };
  const result = await compareTextFiles(fakeFile, fakeFile);
  assert.equal(result.charCountA, 10, "charCountA must count Unicode code points, not UTF-16 length");
  assert.equal(result.charCountB, 10);
  assert.equal(result.identical, true);
  assert.equal(result.shingleCountA, 10 - 5 + 1);
});
