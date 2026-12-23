const DATE_TIME_SEC_FORMATTER = new Intl.DateTimeFormat("zh-CN", {
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hour12: false
});

const DATE_TIME_MIN_FORMATTER = new Intl.DateTimeFormat("zh-CN", {
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  hour12: false
});

const DATE_ONLY_FORMATTER = new Intl.DateTimeFormat("zh-CN", {
  year: "numeric",
  month: "2-digit",
  day: "2-digit"
});

export function shortAddress(address, head = 6, tail = 4) {
  if (!address) return "—";
  if (address.length <= head + tail + 2) return address;
  return `${address.slice(0, head)}…${address.slice(-tail)}`;
}

export function shortHash(hash, head = 10, tail = 8) {
  if (!hash) return "—";
  if (hash.length <= head + tail + 2) return hash;
  return `${hash.slice(0, head)}…${hash.slice(-tail)}`;
}

export function safeExternalUrl(value) {
  try {
    const url = new URL(String(value).trim());
    return url.protocol === "http:" || url.protocol === "https:" ? url.href : "";
  } catch {
    return "";
  }
}

export function formatTime(timestamp) {
  if (!timestamp) return "—";
  const date = new Date(Number(timestamp) * 1000);
  if (Number.isNaN(date.getTime())) return "—";
  return DATE_TIME_SEC_FORMATTER.format(date);
}

// 格式化 ISO 时间字符串或 Date 对象（复用模块级单例，避免表格逐行构造 Intl 对象）。
export function formatDateTime(value, { withSeconds = false } = {}) {
  if (!value) return "—";
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return withSeconds ? DATE_TIME_SEC_FORMATTER.format(date) : DATE_TIME_MIN_FORMATTER.format(date);
}

export function formatDate(timestamp) {
  if (!timestamp) return "—";
  const date = new Date(Number(timestamp) * 1000);
  if (Number.isNaN(date.getTime())) return "—";
  return DATE_ONLY_FORMATTER.format(date);
}

export function timeAgo(timestamp) {
  if (!timestamp) return "—";
  const diff = Math.max(0, Math.floor(Date.now() / 1000) - Number(timestamp));
  if (diff < 60) return "刚刚";
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`;
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`;
  if (diff < 86400 * 30) return `${Math.floor(diff / 86400)} 天前`;
  return formatDate(timestamp);
}

export function formatBytes(bytes) {
  if (!bytes && bytes !== 0) return "—";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(2)} MB`;
}

export function isValidHash(value) {
  return /^0x[0-9a-fA-F]{64}$/.test((value || "").trim());
}

export function isDeadlinePassed(deadline, nowSeconds = Math.floor(Date.now() / 1000)) {
  return Boolean(deadline) && Number(deadline) < Number(nowSeconds);
}

// 估算下一次出块时间：Hardhat 出块不早于本机时间，也不早于父区块时间。
export function estimateChainNow(latestTimestamp) {
  return Math.max(Number(latestTimestamp) || 0, Math.floor(Date.now() / 1000));
}

export function toUnixSeconds(value) {
  if (!value) return 0;
  const time = new Date(value).getTime();
  return Number.isNaN(time) ? 0 : Math.floor(time / 1000);
}
