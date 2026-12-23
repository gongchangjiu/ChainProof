import { verifyHandover } from "../src/lib/handover-verifier.mjs";
import "./style.css";

const CHECKS = [
  ["file", "PDF 文件摘要"],
  ["metadata", "标题与版本说明"],
  ["delivery", "交付签名"],
  ["receipt", "签收签名"],
  ["parent", "父版关系"],
  ["anchor", "链上登记与 Merkle 证明"]
];

const STATUS_LABELS = {
  verified: "通过",
  mismatch: "不匹配",
  unavailable: "无法核验",
  not_applicable: "不适用"
};

const SUMMARY = {
  verified: ["核验通过", "请查看各项结果确认本次核验范围。"],
  mismatch: ["发现不匹配", "请查看下方标记为不匹配的项目。"],
  unavailable: ["核验未完成", "请查看下方无法核验的项目。"]
};

const UTC_TIME_FORMATTER = new Intl.DateTimeFormat("zh-CN", {
  dateStyle: "medium",
  timeStyle: "medium",
  timeZone: "UTC",
  hourCycle: "h23"
});

const form = document.getElementById("verification-form");
const fields = document.getElementById("verification-fields");
const verify = document.getElementById("verify");
const resultSummary = document.getElementById("result-summary");
const resultStatus = document.getElementById("result-status");
const resultMessage = document.getElementById("result-message");
const checks = document.getElementById("checks");
const checkRow = document.getElementById("check-row");
const blockTime = document.getElementById("block-time");
const blockTimestamp = document.getElementById("block-timestamp");

function setSummary(status, title, message) {
  resultSummary.dataset.status = status;
  resultStatus.textContent = title;
  resultMessage.textContent = message;
}

function clearResult() {
  checks.replaceChildren();
  checks.hidden = true;
  blockTime.hidden = true;
  blockTimestamp.removeAttribute("datetime");
  blockTimestamp.textContent = "";
}

async function readJSON(file, label) {
  let source;
  try {
    source = await file.text();
  } catch {
    throw new Error(`无法读取${label}，请重新选择文件。`);
  }

  let object;
  try {
    object = JSON.parse(source);
  } catch {
    throw new Error(`${label}不是有效的 JSON。`);
  }
  if (object === null || typeof object !== "object" || Array.isArray(object)) {
    throw new Error(`${label}的内容应为 JSON 对象。`);
  }
  return object;
}

async function readPDF(file) {
  try {
    return new Uint8Array(await file.arrayBuffer());
  } catch {
    throw new Error("无法读取 PDF 原件，请重新选择文件。");
  }
}

function readRpcUrl(value) {
  let url;
  try {
    url = new URL(value.trim());
  } catch {
    throw new Error("请输入有效的 HTTP 或 HTTPS RPC 地址。");
  }
  if (!["http:", "https:"].includes(url.protocol)) {
    throw new Error("RPC 地址须以 http:// 或 https:// 开头。");
  }
  return url.href;
}

function renderResult(result) {
  const [title, message] = SUMMARY[result.status];
  const nodes = CHECKS.map(([key, label]) => {
    const check = result.checks[key];
    const node = checkRow.content.cloneNode(true);
    node.querySelector("h3").textContent = label;
    const status = node.querySelector(".check-status");
    status.dataset.status = check.status;
    status.textContent = STATUS_LABELS[check.status];
    node.querySelector(".hint").textContent = check.message;
    return node;
  });
  checks.replaceChildren(...nodes);
  checks.hidden = false;

  const timestamp = result.blockTimestamp;
  if (Number.isFinite(timestamp)) {
    const date = new Date(timestamp * 1000);
    if (Number.isFinite(date.getTime())) {
      blockTimestamp.dateTime = date.toISOString();
      blockTimestamp.textContent = UTC_TIME_FORMATTER.format(date) + " UTC";
      blockTime.hidden = false;
    }
  }
  setSummary(result.status, title, message);
}

form.addEventListener("input", () => {
  clearResult();
  setSummary("idle", "等待核验", "选择材料后开始核验。");
});

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (fields.disabled) return;

  const data = new FormData(form);
  const parentFile = data.get("parentCredential");
  fields.disabled = true;
  verify.textContent = "正在核验…";
  clearResult();
  setSummary("running", "正在核验", "正在读取材料并查询登记链。");

  try {
    const rpcUrl = readRpcUrl(data.get("rpc"));
    const [pdf, credential, trust, parentCredential] = await Promise.all([
      readPDF(data.get("pdf")),
      readJSON(data.get("credential"), "交付凭证"),
      readJSON(data.get("trust"), "可信部署清单"),
      parentFile.name ? readJSON(parentFile, "父版凭证") : undefined
    ]);
    const result = await verifyHandover({ pdf, credential, trust, rpcUrl, parentCredential });
    renderResult(result);
  } catch (error) {
    clearResult();
    setSummary("unavailable", "无法核验", error instanceof Error ? error.message : "请检查材料与 RPC 地址后重试。");
  } finally {
    fields.disabled = false;
    verify.textContent = "开始核验";
  }
});
