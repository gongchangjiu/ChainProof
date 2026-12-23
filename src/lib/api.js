const API_BASE = import.meta.env.VITE_API_BASE || "/api/v1";
const TOKEN_KEY = "chainproof_jwt";
const ADDRESS_KEY = "chainproof_jwt_address";
const EXPIRY_KEY = "chainproof_jwt_expires_at";

let memoryToken = "";
let memoryAddress = "";
let memoryExpiresAt = 0;
let memoryUser = null;
let authGeneration = 0;
let loginPromise = null;
let loginPromiseAddress = "";

try {
  memoryToken = sessionStorage.getItem(TOKEN_KEY) || "";
  memoryAddress = sessionStorage.getItem(ADDRESS_KEY) || "";
  memoryExpiresAt = Number(sessionStorage.getItem(EXPIRY_KEY)) || 0;
} catch {
  memoryToken = "";
  memoryAddress = "";
  memoryExpiresAt = 0;
}

export function getApiToken() {
  return memoryToken;
}

export function getCachedApiUser(wallet) {
  const currentAddress = String(wallet?.account || "").toLowerCase();
  if (
    !currentAddress ||
    !memoryToken ||
    !memoryUser ||
    memoryAddress !== currentAddress
  ) {
    return null;
  }
  if (memoryExpiresAt && memoryExpiresAt - Date.now() < 60 * 1000) {
    return null;
  }
  return memoryUser;
}

function clearTokenFieldsOnly() {
  memoryToken = "";
  memoryAddress = "";
  memoryExpiresAt = 0;
  memoryUser = null;
  try {
    sessionStorage.removeItem(TOKEN_KEY);
    sessionStorage.removeItem(ADDRESS_KEY);
    sessionStorage.removeItem(EXPIRY_KEY);
  } catch {
    // ignore storage errors
  }
}

export function clearApiToken() {
  authGeneration += 1;
  clearTokenFieldsOnly();
  loginPromise = null;
  loginPromiseAddress = "";
}

async function parseResponse(response) {
  let payload = null;
  try {
    payload = await response.json();
  } catch {
    payload = null;
  }
  if (!response.ok || (payload && payload.code !== undefined && payload.code !== 0)) {
    const error = new Error(payload?.message || `请求失败（${response.status}）`);
    error.code = payload?.code;
    error.status = response.status;
    throw error;
  }
  return payload;
}

export async function apiRequest(path, { method = "GET", body, auth = true } = {}) {
  const headers = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (auth && memoryToken) headers.Authorization = `Bearer ${memoryToken}`;

  const response = await fetch(`${API_BASE}${path}`, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body)
  });
  const payload = await parseResponse(response);
  return payload?.data ?? payload;
}

export async function apiRequestRaw(path) {
  const headers = {};
  if (memoryToken) headers.Authorization = `Bearer ${memoryToken}`;
  const response = await fetch(`${API_BASE}${path}`, { headers });
  if (!response.ok) {
    const error = new Error(`请求失败（${response.status}）`);
    error.status = response.status;
    throw error;
  }
  return response.json();
}

export async function apiUpload(path, formData) {
  const headers = {};
  if (memoryToken) headers.Authorization = `Bearer ${memoryToken}`;

  const response = await fetch(`${API_BASE}${path}`, {
    method: "POST",
    headers,
    body: formData
  });
  const payload = await parseResponse(response);
  return payload?.data ?? payload;
}

export async function apiDownload(path) {
  const headers = {};
  if (memoryToken) headers.Authorization = `Bearer ${memoryToken}`;

  const response = await fetch(`${API_BASE}${path}`, { headers });
  if (!response.ok) {
    let message = `下载失败（${response.status}）`;
    try {
      const payload = await response.json();
      if (payload?.message) message = payload.message;
    } catch {
      // 非 JSON 错误响应，保留默认提示
    }
    const error = new Error(message);
    error.status = response.status;
    throw error;
  }

  const blob = await response.blob();
  const disposition = response.headers.get("Content-Disposition") || "";

  let filename = "";
  const encoded = /filename\*=UTF-8''([^;]+)/i.exec(disposition);
  if (encoded) {
    try {
      filename = decodeURIComponent(encoded[1].trim());
    } catch {
      filename = "";
    }
  }
  if (!filename) {
    const match = /filename="?([^";]+)"?/i.exec(disposition);
    filename = match?.[1] || "";
  }
  return {
    blob,
    filename: filename || "chainproof-export.csv"
  };
}

function storeSession(session, wallet, generation) {
  // 若请求在途期间发生切号或登出（generation 变更），拒绝把旧账号会话写回。
  if (generation !== authGeneration) return;
  memoryToken = session.token;
  memoryAddress = String(wallet.account).toLowerCase();
  memoryExpiresAt = Date.now() + Number(session.expiresIn || 0) * 1000;
  memoryUser = session.user || null;
  try {
    sessionStorage.setItem(TOKEN_KEY, memoryToken);
    sessionStorage.setItem(ADDRESS_KEY, memoryAddress);
    sessionStorage.setItem(EXPIRY_KEY, String(memoryExpiresAt));
  } catch {
    // memory token is still valid for this page session
  }
}

async function refreshApiToken(generation) {
  const session = await apiRequest("/auth/refresh", { method: "POST" });
  if (generation !== authGeneration) {
    throw Object.assign(new Error("会话已切换，请重试"), { status: 401 });
  }
  memoryToken = session.token;
  memoryExpiresAt = Date.now() + Number(session.expiresIn || 0) * 1000;
  if (session.user) memoryUser = session.user;
  try {
    sessionStorage.setItem(TOKEN_KEY, memoryToken);
    sessionStorage.setItem(EXPIRY_KEY, String(memoryExpiresAt));
  } catch {
    // memory token is still valid for this page session
  }
  return session.user || memoryUser;
}

export async function loginWithWallet(wallet, generation = authGeneration) {
  if (!wallet?.account || !wallet?.signer) {
    throw new Error("请先连接钱包");
  }

  const nonce = await apiRequest("/auth/nonce", {
    method: "POST",
    auth: false,
    body: { address: wallet.account }
  });
  if (generation !== authGeneration) {
    throw Object.assign(new Error("会话已切换，请重试"), { status: 401 });
  }
  const signature = await wallet.signer.signMessage(nonce.message);
  if (generation !== authGeneration) {
    throw Object.assign(new Error("会话已切换，请重试"), { status: 401 });
  }
  const session = await apiRequest("/auth/login", {
    method: "POST",
    auth: false,
    body: { address: wallet.account, signature }
  });
  if (generation !== authGeneration) {
    throw Object.assign(new Error("会话已切换，请重试"), { status: 401 });
  }

  storeSession(session, wallet, generation);
  return session.user;
}

export function ensureApiLogin(wallet) {
  const currentAddress = String(wallet?.account || "").toLowerCase();

  // 热路径：已有当前地址有效令牌与缓存用户对象且距过期 >60s，直接跳过 /auth/me。
  if (
    currentAddress &&
    memoryToken &&
    memoryUser &&
    memoryAddress === currentAddress &&
    (!memoryExpiresAt || memoryExpiresAt - Date.now() >= 60 * 1000)
  ) {
    return Promise.resolve(memoryUser);
  }

  // 并发请求（如统计页同时拉总览/成果任务/研究者）共享同一个登录 Promise，避免多次弹签名。
  if (loginPromise && loginPromiseAddress === currentAddress) {
    return loginPromise;
  }

  const generation = authGeneration;
  loginPromiseAddress = currentAddress;
  loginPromise = ensureApiLoginInternal(wallet, generation).finally(() => {
    if (loginPromiseAddress === currentAddress && generation === authGeneration) {
      loginPromise = null;
      loginPromiseAddress = "";
    }
  });
  return loginPromise;
}

async function ensureApiLoginInternal(wallet, generation) {
  const currentAddress = String(wallet?.account || "").toLowerCase();
  if (memoryToken && memoryAddress === currentAddress) {
    if (memoryExpiresAt && memoryExpiresAt - Date.now() < 60 * 1000) {
      try {
        return await refreshApiToken(generation);
      } catch (error) {
        if (error.status !== 401) throw error;
        if (generation === authGeneration) clearTokenFieldsOnly();
      }
    } else if (!memoryUser) {
      // 页面刷新后从 sessionStorage 恢复 token：仅首次初始化拉一次 /auth/me 填充 memoryUser。
      try {
        const user = await apiRequest("/auth/me");
        if (generation !== authGeneration) {
          throw Object.assign(new Error("会话已切换，请重试"), { status: 401 });
        }
        memoryUser = user;
        return user;
      } catch (error) {
        if (error.status !== 401 || generation !== authGeneration) throw error;
        clearTokenFieldsOnly();
      }
    } else {
      return memoryUser;
    }
  } else if (memoryToken) {
    clearTokenFieldsOnly();
  }
  return loginWithWallet(wallet, generation);
}

// 并发请求同时遇到 401 时，与 ensureApiLogin 共用同一单飞锁 loginPromise 合并为单次重新登录，防止并发顶掉 nonce。
async function reauthAfter401(wallet, failedToken, generation) {
  const currentAddress = String(wallet?.account || "").toLowerCase();
  if (generation !== authGeneration) {
    throw Object.assign(new Error("会话已切换，请重试"), { status: 401 });
  }
  // 如果已有其他并发请求刷新出了新 token，直接使用新 token 重试。
  if (memoryToken && memoryToken !== failedToken && memoryAddress === currentAddress) {
    return memoryUser;
  }
  if (loginPromise && loginPromiseAddress === currentAddress) {
    return loginPromise;
  }
  loginPromiseAddress = currentAddress;
  loginPromise = (async () => {
    if (generation !== authGeneration) {
      throw Object.assign(new Error("会话已切换，请重试"), { status: 401 });
    }
    clearTokenFieldsOnly();
    return loginWithWallet(wallet, generation);
  })().finally(() => {
    if (loginPromiseAddress === currentAddress && generation === authGeneration) {
      loginPromise = null;
      loginPromiseAddress = "";
    }
  });
  return loginPromise;
}

// 统一封装鉴权请求：透明处理过期 401 并最多自动重试 1 次，且全程受 authGeneration 守卫防跨号错带令牌。
export async function withApiAuth(wallet, requestFn, { expectedGeneration } = {}) {
  const generation = expectedGeneration === undefined ? authGeneration : expectedGeneration;
  if (generation !== authGeneration) {
    throw Object.assign(new Error("会话已切换，请重试"), { status: 401 });
  }
  const user = await ensureApiLogin(wallet);
  if (generation !== authGeneration) {
    throw Object.assign(new Error("会话已切换，请重试"), { status: 401 });
  }
  const usedToken = memoryToken;
  try {
    return await requestFn(user);
  } catch (error) {
    if (error?.status !== 401 || !wallet?.account || !wallet?.signer || generation !== authGeneration) {
      throw error;
    }
    const nextUser = await reauthAfter401(wallet, usedToken, generation);
    if (generation !== authGeneration) {
      throw Object.assign(new Error("会话已切换，请重试"), { status: 401 });
    }
    return requestFn(nextUser);
  }
}

export async function confirmBatchOnServer(wallet, manifest) {
  return withApiAuth(wallet, () =>
    apiRequest("/batches/confirm", {
      method: "POST",
      body: {
        txHash: manifest.txHash,
        root: manifest.root,
        manifest
      }
    })
  );
}

export async function uploadFileToServer(wallet, file, sha256) {
  return withApiAuth(wallet, () => {
    // 每次尝试（含 401 重试）重新构造 FormData，保证大文件流可安全重发。
    const form = new FormData();
    form.append("file", file, file.name);
    if (sha256) form.append("sha256", sha256);
    return apiUpload("/files", form);
  });
}

export async function confirmSubmissionOnServer(wallet, txHash, fileId) {
  return withApiAuth(wallet, () =>
    apiRequest("/submissions/confirm", {
      method: "POST",
      body: { txHash, fileId }
    })
  );
}

export async function fetchAuditLogs(wallet, { page = 1, pageSize = 20, action = "" } = {}) {
  const params = new URLSearchParams({
    page: String(page),
    pageSize: String(pageSize)
  });
  if (action) params.set("action", action);
  return withApiAuth(wallet, () => apiRequest(`/admin/audit-logs?${params.toString()}`));
}

export async function exportReportCsv(wallet, { chainAssignmentId = "", from = "", to = "" } = {}) {
  const params = new URLSearchParams();
  if (chainAssignmentId) params.set("chainAssignmentId", chainAssignmentId);
  if (from) params.set("from", from);
  if (to) params.set("to", to);
  return withApiAuth(wallet, () => apiDownload(`/reports/export?${params.toString()}`));
}

export async function fetchMyProfile(wallet) {
  return withApiAuth(wallet, async () => {
    const user = await apiRequest("/auth/me");
    if (user && String(wallet?.account || "").toLowerCase() === memoryAddress) {
      memoryUser = user;
    }
    return user;
  });
}

export async function updateMyProfile(wallet, profile) {
  return withApiAuth(wallet, async () => {
    const updated = await apiRequest("/users/me", { method: "PATCH", body: profile });
    if (updated && String(wallet?.account || "").toLowerCase() === memoryAddress) {
      memoryUser = updated;
    }
    return updated;
  });
}

export async function fetchAssignmentsOnServer(wallet) {
  return withApiAuth(wallet, () => apiRequest("/assignments"));
}

export async function updateAssignmentMeta(wallet, assignmentId, payload) {
  return withApiAuth(wallet, () =>
    apiRequest(`/assignments/${assignmentId}`, { method: "PATCH", body: payload })
  );
}

export async function fetchReceiptForChainSubmission(wallet, chainSubmissionId) {
  return withApiAuth(wallet, () => apiRequest(`/chain-submissions/${chainSubmissionId}/receipt`));
}

export async function fetchStatsOverview(wallet) {
  return withApiAuth(wallet, () => apiRequest("/stats/overview"));
}

export async function fetchAssignmentStats(wallet, assignmentId) {
  return withApiAuth(wallet, () => apiRequest(`/stats/assignments/${assignmentId}`));
}

export async function fetchStudentStats(wallet, userId) {
  return withApiAuth(wallet, () => apiRequest(`/stats/students/${userId}`));
}

export async function createAppeal(wallet, payload) {
  return withApiAuth(wallet, () => apiRequest("/appeals", { method: "POST", body: payload }));
}

export async function fetchAppeals(wallet, { page = 1, pageSize = 20, status = "" } = {}) {
  const params = new URLSearchParams({
    page: String(page),
    pageSize: String(pageSize)
  });
  if (status) params.set("status", status);
  return withApiAuth(wallet, () => apiRequest(`/appeals?${params.toString()}`));
}

export async function resolveAppeal(wallet, appealId, payload) {
  return withApiAuth(wallet, () =>
    apiRequest(`/appeals/${appealId}/resolve`, { method: "POST", body: payload })
  );
}

export async function fetchNotifications(wallet, { page = 1, pageSize = 20 } = {}) {
  const params = new URLSearchParams({
    page: String(page),
    pageSize: String(pageSize)
  });
  return withApiAuth(wallet, () => apiRequest(`/notifications?${params.toString()}`));
}

export async function markNotificationRead(wallet, notificationId) {
  return withApiAuth(wallet, () =>
    apiRequest(`/notification/${notificationId}/read`, { method: "POST" })
  );
}

export async function markAllNotificationsRead(wallet) {
  return withApiAuth(wallet, () => apiRequest("/notifications/read-all", { method: "POST" }));
}

export async function compareSimilarityOnServer(wallet, fileIdA, fileIdB) {
  return withApiAuth(wallet, () =>
    apiRequest("/similarity/compare", {
      method: "POST",
      body: { fileIdA, fileIdB }
    })
  );
}

export async function fetchFiles(wallet, { page = 1, pageSize = 20, keyword = "" } = {}) {
  const params = new URLSearchParams({
    page: String(page),
    pageSize: String(pageSize)
  });
  if (keyword) params.set("keyword", keyword);
  return withApiAuth(wallet, async (user) => {
    const data = await apiRequest(`/files?${params.toString()}`);
    return { ...data, currentUser: user };
  });
}

export async function downloadServerFile(wallet, fileId) {
  return withApiAuth(wallet, () => apiDownload(`/files/${fileId}`));
}

export async function deleteServerFile(wallet, fileId) {
  return withApiAuth(wallet, () => apiRequest(`/files/${fileId}`, { method: "DELETE" }));
}

export async function saveStudentProfile(wallet, profile) {
  return withApiAuth(wallet, () => apiRequest("/students/profile", { method: "POST", body: profile }));
}

export async function fetchStudents(wallet) {
  return withApiAuth(wallet, () => apiRequest("/users?role=student&pageSize=100"));
}

export async function fetchCourses(wallet) {
  return withApiAuth(wallet, () => apiRequest("/courses"));
}

export async function createCourseOnServer(wallet, course) {
  return withApiAuth(wallet, () => apiRequest("/courses", { method: "POST", body: course }));
}

export async function updateCourseOnServer(wallet, courseId, course) {
  return withApiAuth(wallet, () =>
    apiRequest(`/courses/${courseId}`, { method: "PATCH", body: course })
  );
}

export async function deleteCourseOnServer(wallet, courseId) {
  return withApiAuth(wallet, () => apiRequest(`/courses/${courseId}`, { method: "DELETE" }));
}

export async function fetchServerManifests(wallet) {
  if (!wallet) return [];
  const generation = authGeneration;
  const data = await withApiAuth(wallet, () => apiRequest("/batches"), {
    expectedGeneration: generation
  });
  if (generation !== authGeneration) return [];
  const items = Array.isArray(data?.items)
    ? data.items.filter((item) => item?.hasManifest && item?.batch?.id)
    : [];
  if (items.length === 0) return [];

  const concurrency = Math.min(6, items.length);
  const results = new Array(items.length).fill(null);
  let cursor = 0;
  let fatalError = null;

  async function worker() {
    while (cursor < items.length && !fatalError && generation === authGeneration) {
      const idx = cursor;
      cursor += 1;
      const item = items[idx];
      try {
        const manifest = await withApiAuth(
          wallet,
          () => apiRequestRaw(`/batches/${item.batch.id}/manifest`),
          { expectedGeneration: generation }
        );
        if (generation !== authGeneration) return;
        if (manifest && Array.isArray(manifest.entries) && manifest.entries.length > 0) {
          results[idx] = manifest;
        }
      } catch (error) {
        if (generation !== authGeneration) return;
        if (
          error?.status === 401 ||
          error?.code === "ACTION_REJECTED" ||
          error?.code === 4001 ||
          error?.info?.error?.code === 4001 ||
          !getApiToken()
        ) {
          fatalError = error;
          return;
        }
      }
    }
  }

  await Promise.all(Array.from({ length: concurrency }, () => worker()));
  if (generation !== authGeneration) return [];
  if (fatalError) throw fatalError;
  return results.filter(Boolean);
}
