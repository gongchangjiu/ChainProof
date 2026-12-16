const assert = require('node:assert/strict');
const vectors = require('./fixtures/handover-v1.json');
const { Interface, toBeHex, zeroPadValue } = require('ethers');

describe('Independent handover verifier', function () {
  let verifyHandover;
  before(async function () {
    ({ verifyHandover } = await import('../src/lib/handover-verifier.mjs'));
  });

  const hash = (number) => toBeHex(number, 32);
  const trust = {
    schemaVersion: 1, chainId: vectors.domain.chainId, address: vectors.domain.verifyingContract,
    genesisHash: hash(10), deploymentTxHash: hash(11), deploymentBlock: 1, deploymentBlockHash: hash(12),
    sender: vectors.versions[0].message.sender, receiver: vectors.versions[0].message.receiver,
  };
  const anchor = '0x' + '55'.repeat(20);
  const contract = new Interface([
    'event BatchAnchored(uint256 indexed batchId, bytes32 indexed root, uint32 count, address indexed anchor)',
    'function getBatch(uint256) view returns (bytes32 root, uint32 count, address anchor)',
  ]);
  const credentials = vectors.versions.map((v) => ({
    schemaVersion: 1, domain: vectors.domain, delivery: v.message, genesisHash: trust.genesisHash,
    senderSignature: v.senderSignature, receiverSignature: v.receiverSignature,
    title: v.title, changeNote: v.changeNote, versionCommitment: v.commitment, leaf: v.leaf, proof: v.proof,
    batchId: '1', root: vectors.root, count: 2, txHash: hash(13), blockHash: hash(14),
    blockNumber: '2', blockTimestamp: 1700000002, logIndex: 0, anchor,
  }));
  const c = credentials[1];
  const rpcFor = (...batches) => async (method, params) => {
    switch (method) {
      case 'eth_chainId': return '0x7a69';
      case 'eth_getBlockByNumber': {
        const height = BigInt(params[0]);
        const batch = batches.find(({ blockNumber }) => BigInt(blockNumber) === height);
        return { hash: height === 0n ? trust.genesisHash : height === 1n ? trust.deploymentBlockHash : batch.blockHash,
          number: params[0], timestamp: toBeHex(batch?.blockTimestamp ?? c.blockTimestamp) };
      }
      case 'eth_getTransactionReceipt': {
        if (params[0] === trust.deploymentTxHash) {
          return { status: '0x1', transactionHash: trust.deploymentTxHash, contractAddress: trust.address,
            blockNumber: '0x1', blockHash: trust.deploymentBlockHash };
        }
        const batch = batches.find(({ txHash }) => txHash === params[0]);
        if (!batch) return null;
        const encoded = contract.encodeEventLog(contract.getEvent('BatchAnchored'), [batch.batchId, batch.root, batch.count, anchor]);
        const blockNumber = toBeHex(batch.blockNumber);
        return { status: '0x1', transactionHash: batch.txHash, blockNumber, blockHash: batch.blockHash, logs: [
          { ...encoded, address: trust.address, blockHash: batch.blockHash, transactionHash: batch.txHash, logIndex: '0x0', blockNumber },
        ] };
      }
      case 'eth_call': {
        const [id] = contract.decodeFunctionData('getBatch', params[0].data);
        const batch = batches.find(({ batchId }) => BigInt(batchId) === id);
        return contract.encodeFunctionResult('getBatch', [batch.root, batch.count, anchor]);
      }
      default: throw new Error(`Unexpected RPC method ${method}`);
    }
  };
  const rpc = rpcFor(c);
  const input = { pdf: new TextEncoder().encode(vectors.versions[1].pdf), credential: c, trust, parentCredential: credentials[0], rpc };

  it('independently verifies PDF, both signatures, parent proof and the chain record', async function () {
    const result = await verifyHandover(input);
    assert.equal(result.status, 'verified', JSON.stringify(result));
    assert.equal(result.checks.parent.status, 'verified');
    assert.equal(result.blockTimestamp, c.blockTimestamp);
    const first = await verifyHandover({ ...input, pdf: new TextEncoder().encode(vectors.versions[0].pdf), credential: credentials[0], parentCredential: null });
    assert.equal(first.status, 'verified');
    assert.equal(first.checks.receipt.status, 'not_applicable');
  });

  it('reports changes to content, metadata, signatures, Merkle paths and evidence', async function () {
    for (const update of [
      { pdf: new Uint8Array([1, 2, 3]) },
      { credential: { ...c, title: '替换标题' } },
      { credential: { ...c, receiverSignature: c.senderSignature } },
      { credential: { ...c, proof: [hash(99)] } },
      { credential: { ...c, anchor: '0x' + '66'.repeat(20) } },
    ]) assert.equal((await verifyHandover({ ...input, ...update })).status, 'mismatch');
  });

  it('keeps missing, swapped and conflicting chain or parent data distinguishable', async function () {
    assert.equal((await verifyHandover({ ...input, parentCredential: null })).checks.parent.status, 'unavailable');
    assert.equal((await verifyHandover({ ...input, parentCredential: c })).checks.parent.status, 'mismatch');
    assert.equal((await verifyHandover({ ...input, rpc: async () => { throw new Error('unreachable'); } })).checks.anchor.status, 'unavailable');
    assert.equal((await verifyHandover({ ...input, rpc: async (method, params) => method === 'eth_chainId' ? '0x1' : rpc(method, params) })).checks.anchor.status, 'unavailable');
    assert.equal((await verifyHandover({ ...input, trust: { ...trust, address: zeroPadValue('0x15', 20) } })).status, 'mismatch');
  });

  it('rejects valid parent and revision proofs issued under separate batches', async function () {
    const parent = { ...credentials[0], batchId: '2', txHash: hash(15), blockNumber: '3', blockHash: hash(16) };
    const reads = rpcFor(c, parent);
    const first = await verifyHandover({ ...input, rpc: reads, credential: parent, parentCredential: null,
      pdf: new TextEncoder().encode(vectors.versions[0].pdf) });
    assert.equal(first.status, 'verified');
    assert.equal((await verifyHandover({ ...input, rpc: reads, parentCredential: parent })).checks.parent.status, 'mismatch');
  });

  it('requires the two proofs to name each other as siblings', async function () {
    for (const update of [{ parentCredential: { ...credentials[0], proof: [hash(99)] } },
      { credential: { ...c, proof: [hash(98)] } }]) {
      const report = await verifyHandover({ ...input, ...update });
      assert.equal(report.status, 'mismatch');
      assert.match(report.checks.parent.message, /另一版本的叶子/);
    }
  });
});
