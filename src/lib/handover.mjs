import {
  AbiCoder, Signature, TypedDataEncoder, ZeroAddress, ZeroHash, concat,
  getAddress, isHexString, keccak256, recoverAddress, sha256,
} from 'ethers';

const abi = AbiCoder.defaultAbiCoder();
const deliveryTypes = {
  Delivery: [
    { name: 'workId', type: 'bytes32' },
    { name: 'versionNo', type: 'uint256' },
    { name: 'parentCommitment', type: 'bytes32' },
    { name: 'pdfSha256', type: 'bytes32' },
    { name: 'metadataHash', type: 'bytes32' },
    { name: 'sender', type: 'address' },
    { name: 'receiver', type: 'address' },
  ],
};
const receiptTypes = { Receipt: [{ name: 'deliveryDigest', type: 'bytes32' }] };
const halfOrder = 0x7fffffffffffffffffffffffffffffff5d576e7357a4501ddfe92f46681b20a0n;

export function pdfHash(bytes) {
  return sha256(bytes);
}

// 优先使用原生异步 Web Crypto（浏览器安全上下文与 Node 18+ 均内置硬件加速），
// 在非安全 HTTP 上下文自动回退同步 ethers.sha256，不静态导入 node:crypto 保障浏览器打包兼容。
export async function pdfHashAsync(bytes) {
  const subtle = globalThis.crypto?.subtle;
  if (subtle && typeof subtle.digest === 'function' && bytes instanceof Uint8Array) {
    try {
      const view = bytes.byteOffset === 0 && bytes.byteLength === bytes.buffer.byteLength
        ? bytes
        : bytes.subarray(0, bytes.byteLength);
      const digest = await subtle.digest('SHA-256', view);
      const out = new Uint8Array(digest);
      let hex = '0x';
      for (let i = 0; i < out.length; i += 1) {
        hex += out[i].toString(16).padStart(2, '0');
      }
      return hex;
    } catch {
      // 回退到同步实现
    }
  }
  return pdfHash(bytes);
}

function normalizeText(text) {
  if (/[\uD800-\uDFFF]/u.test(text)) {
    throw new Error('Handover metadata must contain valid Unicode');
  }
  return text.replace(/\r\n?/g, '\n').normalize('NFC');
}

export function normalizeMetadata(title, changeNote) {
  return { title: normalizeText(title), changeNote: normalizeText(changeNote) };
}

export function encodeMetadata(title, changeNote) {
  const normalized = normalizeMetadata(title, changeNote);
  if (normalized.title !== title || normalized.changeNote !== changeNote) {
    throw new Error('Noncanonical handover metadata');
  }
  return abi.encode(['string', 'string'], [title, changeNote]);
}

export function metadataHash(title, changeNote) {
  return keccak256(encodeMetadata(title, changeNote));
}

function positiveUint256(value) {
  return typeof value === 'string' && value.length > 0 && value.length <= 78 &&
    value[0] !== '0' && !/[^0-9]/.test(value) && BigInt(value) < (1n << 256n);
}

function canonicalAddress(address) {
  if (!isHexString(address, 20)) {
    throw new Error('Handover addresses must be 20-byte hexadecimal values');
  }
  return getAddress(address.toLowerCase());
}

function signingDomain(domain) {
  const verifyingContract = canonicalAddress(domain.verifyingContract);
  if (domain.name !== 'ChainProof Handover' || domain.version !== '1' ||
      !positiveUint256(domain.chainId) || verifyingContract === ZeroAddress) {
    throw new Error('Invalid handover domain');
  }
  return { name: domain.name, version: domain.version, chainId: domain.chainId, verifyingContract };
}

export function deliveryDigest(domain, message) {
  const sender = canonicalAddress(message.sender);
  const receiver = canonicalAddress(message.receiver);
  if (!positiveUint256(message.versionNo) ||
      ![message.workId, message.parentCommitment, message.pdfSha256, message.metadataHash].every((value) => isHexString(value, 32)) ||
      message.workId.toLowerCase() === ZeroHash ||
      (message.parentCommitment.toLowerCase() === ZeroHash) !== (message.versionNo === '1') ||
      sender === ZeroAddress || receiver === ZeroAddress || sender === receiver) {
    throw new Error('Invalid delivery fields');
  }

  return TypedDataEncoder.hash(signingDomain(domain), deliveryTypes, { ...message, sender, receiver });
}

export function receiptDigest(domain, digest) {
  return TypedDataEncoder.hash(signingDomain(domain), receiptTypes, { deliveryDigest: digest });
}

function verifiedSignatureHash(digest, value, expectedAddress) {
  if (!isHexString(value, 65) || !['1b', '1c'].includes(value.slice(-2).toLowerCase())) {
    throw new Error('Noncanonical ECDSA signature');
  }
  const signature = Signature.from(value);
  if (BigInt(signature.s) > halfOrder || recoverAddress(digest, signature) !== canonicalAddress(expectedAddress)) {
    throw new Error('Handover signature does not match the expected signer');
  }
  return keccak256(value);
}

export function verifyDeliverySignature(domain, message, senderSignature) {
  const delivery = deliveryDigest(domain, message);
  const receipt = receiptDigest(domain, delivery);
  const senderHash = verifiedSignatureHash(delivery, senderSignature, message.sender);
  return { deliveryDigest: delivery, receiptDigest: receipt, senderHash };
}

export function finalizeVersionProof(deliveryState, message, receiverSignature = null) {
  const hasReceipt = receiverSignature !== null;
  const receiverHash = hasReceipt
    ? verifiedSignatureHash(deliveryState.receiptDigest, receiverSignature, message.receiver)
    : ZeroHash;
  const commitment = keccak256(abi.encode(
    ['bytes32', 'bytes32', 'bool', 'bytes32'],
    [deliveryState.deliveryDigest, deliveryState.senderHash, hasReceipt, receiverHash],
  ));
  return {
    deliveryDigest: deliveryState.deliveryDigest,
    receiptDigest: deliveryState.receiptDigest,
    commitment,
    leaf: keccak256(commitment),
  };
}

export function verifyVersion(domain, message, senderSignature, receiverSignature = null) {
  const deliveryState = verifyDeliverySignature(domain, message, senderSignature);
  return finalizeVersionProof(deliveryState, message, receiverSignature);
}

export function proofRoot(leaf, proof) {
  if (!isHexString(leaf, 32) || !proof.every((hash) => isHexString(hash, 32))) {
    throw new Error('Merkle proof requires 32-byte hashes');
  }
  return proof.reduce((root, sibling) => keccak256(concat(
    BigInt(root) <= BigInt(sibling) ? [root, sibling] : [sibling, root],
  )), leaf.toLowerCase());
}
