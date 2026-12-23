const TEXT_EXTENSIONS = new Set([
  "txt",
  "md",
  "markdown",
  "csv",
  "json",
  "js",
  "jsx",
  "ts",
  "tsx",
  "py",
  "java",
  "c",
  "cpp",
  "h",
  "hpp",
  "html",
  "css",
  "scss",
  "sol",
  "sql",
  "xml",
  "yml",
  "yaml",
  "log",
  "tex"
]);

const MAX_CHARS = 300000;
const SHINGLE_SIZE = 5;
const IGNORED_CHAR_RE = /^[\s\p{P}\p{S}]$/u;

export function isTextFile(file) {
  if (!file) return false;
  if (file.type && file.type.startsWith("text/")) return true;
  const extension = file.name.split(".").pop()?.toLowerCase();
  return TEXT_EXTENSIONS.has(extension);
}

// 逐 Unicode 码点流式过滤并在达到 MAX_CHARS 后立即停止，避免大文本先执行全量 Unicode 正则替换。
function normalize(text) {
  const chars = [];
  let truncated = false;
  for (const ch of text) {
    if (IGNORED_CHAR_RE.test(ch)) continue;
    if (chars.length >= MAX_CHARS) {
      truncated = true;
      break;
    }
    chars.push(ch.toLowerCase());
  }
  return { text: chars.join(""), chars, charCount: chars.length, truncated };
}

function toShingles(chars) {
  const set = new Set();

  if (!chars || chars.length === 0) return set;
  if (chars.length <= SHINGLE_SIZE) {
    set.add(chars.join(""));
    return set;
  }

  for (let i = 0; i <= chars.length - SHINGLE_SIZE; i += 1) {
    set.add(chars.slice(i, i + SHINGLE_SIZE).join(""));
  }

  return set;
}

function intersectionSize(setA, setB) {
  let count = 0;
  const [small, large] = setA.size <= setB.size ? [setA, setB] : [setB, setA];
  for (const item of small) {
    if (large.has(item)) count += 1;
  }
  return count;
}

export async function compareTextFiles(fileA, fileB) {
  const [rawA, rawB] = await Promise.all([fileA.text(), fileB.text()]);
  const normA = normalize(rawA);
  const normB = normalize(rawB);
  const setA = toShingles(normA.chars);
  const setB = toShingles(normB.chars);

  const intersection = intersectionSize(setA, setB);
  const union = setA.size + setB.size - intersection;
  const jaccard = union > 0 ? intersection / union : 0;
  const containment =
    Math.min(setA.size, setB.size) > 0
      ? intersection / Math.min(setA.size, setB.size)
      : 0;

  return {
    jaccard: Math.round(jaccard * 1000) / 10,
    containment: Math.round(containment * 1000) / 10,
    identical: !normA.truncated && !normB.truncated && normA.text === normB.text && normA.charCount > 0,
    charCountA: normA.charCount,
    charCountB: normB.charCount,
    shingleCountA: setA.size,
    shingleCountB: setB.size
  };
}
