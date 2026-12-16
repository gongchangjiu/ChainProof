const API_BASE = import.meta.env.VITE_API_BASE || "/api/v1";
const TOKEN_KEY = "chainproof_jwt";
const ADDRESS_KEY = "chainproof_jwt_address";
const EXPIRY_KEY = "chainproof_jwt_expires_at";

let memoryToken = "";
let memoryAddress = "";
let memoryExpiresAt = 0;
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

export function clearApiToken() {
  memoryToken = "";
  memoryAddress = "";
  memoryExpiresAt = 0;
  loginPromise = null;
  loginPromiseAddress = "";
  try {
    sessionStorage.removeItem(TOKEN_KEY);
    sessionStorage.removeItem(ADDRESS_KEY);
    sessionStorage.removeItem(EXPIRY_KEY);
  } catch {
    // ignore storage errors
  }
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

function storeSession(session, wallet) {
  memoryToken = session.token;
  memoryAddress = String(wallet.account).toLowerCase();
  memoryExpiresAt = Date.now() + Number(session.expiresIn || 0) * 1000;
  try {
    sessionStorage.setItem(TOKEN_KEY, memoryToken);
    sessionStorage.setItem(ADDRESS_KEY, memoryAddress);
    sessionStorage.setItem(EXPIRY_KEY, String(memoryExpiresAt));
  } catch {
    // memory token is still valid for this page session
  }
}

async function refreshApiToken() {
  const session = await apiRequest("/auth/refresh", { method: "POST" });
  memoryToken = session.token;
  memoryExpiresAt = Date.now() + Number(session.expiresIn || 0) * 1000;
  try {
    sessionStorage.setItem(TOKEN_KEY, memoryToken);
    sessionStorage.setItem(EXPIRY_KEY, String(memoryExpiresAt));
  } catch {
    // memory token is still valid for this page session
  }
  return session.user;
}

export async function loginWithWallet(wallet) {
  if (!wallet?.account || !wallet?.signer) {
    throw new Error("请先连接钱包");
  }

  const nonce = await apiRequest("/auth/nonce", {
    method: "POST",
    auth: false,
    body: { address: wallet.account }
  });
  const signature = await wallet.signer.signMessage(nonce.message);
  const session = await apiRequest("/auth/login", {
    method: "POST",
    auth: false,
    body: { address: wallet.account, signature }
  });

  storeSession(session, wallet);
  return session.user;
}

export function ensureApiLogin(wallet) {
  const currentAddress = String(wallet?.account || "").toLowerCase();
  // 并发请求（如统计页同时拉总览/成果任务/研究者）共享同一个登录 Promise，避免多次弹签名。
  if (loginPromise && loginPromiseAddress === currentAddress) {
    return loginPromise;
  }

  loginPromiseAddress = currentAddress;
  loginPromise = ensureApiLoginInternal(wallet).finally(() => {
    if (loginPromiseAddress === currentAddress) {
      loginPromise = null;
      loginPromiseAddress = "";
    }
  });
  return loginPromise;
}

async function ensureApiLoginInternal(wallet) {
  const currentAddress = String(wallet?.account || "").toLowerCase();
  if (memoryToken && memoryAddress === currentAddress) {
    if (memoryExpiresAt && memoryExpiresAt - Date.now() < 60 * 1000) {
      try {
        return await refreshApiToken();
      } catch (error) {
        if (error.status !== 401) throw error;
        clearApiToken();
      }
    } else {
      try {
        return await apiRequest("/auth/me");
      } catch (error) {
        if (error.status !== 401) throw error;
        clearApiToken();
      }
    }
  } else if (memoryToken) {
    clearApiToken();
  }
  return loginWithWallet(wallet);
}

export async function confirmBatchOnServer(wallet, manifest) {
  await ensureApiLogin(wallet);
  return apiRequest("/batches/confirm", {
    method: "POST",
    body: {
      txHash: manifest.txHash,
      root: manifest.root,
      manifest
    }
  });
}

export async function uploadFileToServer(wallet, file, sha256) {
  await ensureApiLogin(wallet);

  const form = new FormData();
  form.append("file", file, file.name);
  if (sha256) form.append("sha256", sha256);
  return apiUpload("/files", form);
}

export async function confirmSubmissionOnServer(wallet, txHash, fileId) {
  await ensureApiLogin(wallet);
  return apiRequest("/submissions/confirm", {
    method: "POST",
    body: { txHash, fileId }
  });
}

export async function fetchAuditLogs(wallet, { page = 1, pageSize = 20, action = "" } = {}) {
  await ensureApiLogin(wallet);
  const params = new URLSearchParams({
    page: String(page),
    pageSize: String(pageSize)
  });
  if (action) params.set("action", action);
  return apiRequest(`/admin/audit-logs?${params.toString()}`);
}

export async function exportReportCsv(wallet, { chainAssignmentId = "", from = "", to = "" } = {}) {
  await ensureApiLogin(wallet);
  const params = new URLSearchParams();
  if (chainAssignmentId) params.set("chainAssignmentId", chainAssignmentId);
  if (from) params.set("from", from);
  if (to) params.set("to", to);
  return apiDownload(`/reports/export?${params.toString()}`);
}

export async function fetchMyProfile(wallet) {
  await ensureApiLogin(wallet);
  return apiRequest("/auth/me");
}

export async function updateMyProfile(wallet, profile) {
  await ensureApiLogin(wallet);
  return apiRequest("/users/me", { method: "PATCH", body: profile });
}

export async function fetchAssignmentsOnServer(wallet) {
  await ensureApiLogin(wallet);
  return apiRequest("/assignments");
}

export async function updateAssignmentMeta(wallet, assignmentId, payload) {
  await ensureApiLogin(wallet);
  return apiRequest(`/assignments/${assignmentId}`, { method: "PATCH", body: payload });
}

export async function fetchReceiptForChainSubmission(wallet, chainSubmissionId) {
  await ensureApiLogin(wallet);
  return apiRequest(`/chain-submissions/${chainSubmissionId}/receipt`);
}

export async function fetchStatsOverview(wallet) {
  await ensureApiLogin(wallet);
  return apiRequest("/stats/overview");
}

export async function fetchAssignmentStats(wallet, assignmentId) {
  await ensureApiLogin(wallet);
  return apiRequest(`/stats/assignments/${assignmentId}`);
}

export async function fetchStudentStats(wallet, userId) {
  await ensureApiLogin(wallet);
  return apiRequest(`/stats/students/${userId}`);
}

export async function createAppeal(wallet, payload) {
  await ensureApiLogin(wallet);
  return apiRequest("/appeals", { method: "POST", body: payload });
}

export async function fetchAppeals(wallet, { page = 1, pageSize = 20, status = "" } = {}) {
  await ensureApiLogin(wallet);
  const params = new URLSearchParams({
    page: String(page),
    pageSize: String(pageSize)
  });
  if (status) params.set("status", status);
  return apiRequest(`/appeals?${params.toString()}`);
}

export async function resolveAppeal(wallet, appealId, payload) {
  await ensureApiLogin(wallet);
  return apiRequest(`/appeals/${appealId}/resolve`, { method: "POST", body: payload });
}

export async function fetchNotifications(wallet, { page = 1, pageSize = 20 } = {}) {
  await ensureApiLogin(wallet);
  const params = new URLSearchParams({
    page: String(page),
    pageSize: String(pageSize)
  });
  return apiRequest(`/notifications?${params.toString()}`);
}

export async function markNotificationRead(wallet, notificationId) {
  await ensureApiLogin(wallet);
  return apiRequest(`/notification/${notificationId}/read`, { method: "POST" });
}

export async function markAllNotificationsRead(wallet) {
  await ensureApiLogin(wallet);
  return apiRequest("/notifications/read-all", { method: "POST" });
}

export async function compareSimilarityOnServer(wallet, fileIdA, fileIdB) {
  await ensureApiLogin(wallet);
  return apiRequest("/similarity/compare", {
    method: "POST",
    body: { fileIdA, fileIdB }
  });
}

export async function fetchFiles(wallet, { page = 1, pageSize = 20, keyword = "" } = {}) {
  const user = await ensureApiLogin(wallet);
  const params = new URLSearchParams({
    page: String(page),
    pageSize: String(pageSize)
  });
  if (keyword) params.set("keyword", keyword);
  const data = await apiRequest(`/files?${params.toString()}`);
  return { ...data, currentUser: user };
}

export async function downloadServerFile(wallet, fileId) {
  await ensureApiLogin(wallet);
  return apiDownload(`/files/${fileId}`);
}

export async function deleteServerFile(wallet, fileId) {
  await ensureApiLogin(wallet);
  return apiRequest(`/files/${fileId}`, { method: "DELETE" });
}

export async function saveStudentProfile(wallet, profile) {
  await ensureApiLogin(wallet);
  return apiRequest("/students/profile", { method: "POST", body: profile });
}

export async function fetchStudents(wallet) {
  await ensureApiLogin(wallet);
  return apiRequest("/users?role=student&pageSize=100");
}

export async function fetchCourses(wallet) {
  await ensureApiLogin(wallet);
  return apiRequest("/courses");
}

export async function createCourseOnServer(wallet, course) {
  await ensureApiLogin(wallet);
  return apiRequest("/courses", { method: "POST", body: course });
}

export async function updateCourseOnServer(wallet, courseId, course) {
  await ensureApiLogin(wallet);
  return apiRequest(`/courses/${courseId}`, { method: "PATCH", body: course });
}

export async function deleteCourseOnServer(wallet, courseId) {
  await ensureApiLogin(wallet);
  return apiRequest(`/courses/${courseId}`, { method: "DELETE" });
}

export async function fetchServerManifests(wallet) {
  if (!wallet) return [];
  await ensureApiLogin(wallet);
  const data = await apiRequest("/batches");
  const items = Array.isArray(data?.items) ? data.items : [];
  const manifests = [];

  for (const item of items) {
    if (!item?.hasManifest || !item?.batch?.id) continue;
    try {
      const manifest = await apiRequestRaw(`/batches/${item.batch.id}/manifest`);
      if (manifest && Array.isArray(manifest.entries) && manifest.entries.length > 0) {
        manifests.push(manifest);
      }
    } catch (error) {
      if (error.status === 401) throw error;
    }
  }
  return manifests;
}
