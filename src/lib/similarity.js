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

export function isTextFile(file) {
  if (!file) return false;
  if (file.type && file.type.startsWith("text/")) return true;
  const extension = file.name.split(".").pop()?.toLowerCase();
  return TEXT_EXTENSIONS.has(extension);
}

function normalize(text) {
  return text
    .toLowerCase()
    .replace(/[\s\p{P}\p{S}]+/gu, "")
    .slice(0, MAX_CHARS);
}

function toShingles(text) {
  const set = new Set();

  if (!text) return set;
  if (text.length <= SHINGLE_SIZE) {
    set.add(text);
    return set;
  }

  for (let i = 0; i <= text.length - SHINGLE_SIZE; i += 1) {
    set.add(text.slice(i, i + SHINGLE_SIZE));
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
  const normalizedA = normalize(rawA);
  const normalizedB = normalize(rawB);
  const setA = toShingles(normalizedA);
  const setB = toShingles(normalizedB);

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
    identical: normalizedA === normalizedB && normalizedA.length > 0,
    charCountA: normalizedA.length,
    charCountB: normalizedB.length,
    shingleCountA: setA.size,
    shingleCountB: setB.size
  };
}
