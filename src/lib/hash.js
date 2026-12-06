function toHex(buffer) {
  return `0x${Array.from(new Uint8Array(buffer))
    .map((byte) => byte.toString(16).padStart(2, "0"))
    .join("")}`;
}

const MAX_HASH_BYTES = 100 * 1024 * 1024;

export async function sha256File(file) {
  if (file?.size > MAX_HASH_BYTES) {
    throw new Error("文件超过 100 MB，浏览器本地计算哈希可能耗尽内存；请先压缩或拆分文件");
  }
  const buffer = await file.arrayBuffer();
  const digest = await crypto.subtle.digest("SHA-256", buffer);
  return toHex(digest);
}

export async function sha256Text(text) {
  const data = new TextEncoder().encode(text);
  const digest = await crypto.subtle.digest("SHA-256", data);
  return toHex(digest);
}
