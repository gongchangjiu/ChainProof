const assert = require('node:assert/strict');
const vectors = require('./fixtures/handover-v1.json');

describe('Handover protocol v1', function () {
  let protocol;
  before(async function () {
    protocol = await import('../src/lib/handover.mjs');
  });

  it('matches the fixed PDF, metadata, signature and Merkle vectors', function () {
    const leaves = vectors.versions.map((version) => {
      assert.equal(protocol.pdfHash(new TextEncoder().encode(version.pdf)), version.message.pdfSha256);
      assert.equal(protocol.encodeMetadata(version.title, version.changeNote), version.metadataBytes);
      assert.equal(protocol.metadataHash(version.title, version.changeNote), version.message.metadataHash);
      const result = protocol.verifyVersion(vectors.domain, version.message, version.senderSignature, version.receiverSignature);
      for (const field of ['deliveryDigest', 'receiptDigest', 'commitment', 'leaf']) {
        assert.equal(result[field], version[field]);
      }
      assert.equal(protocol.proofRoot(result.leaf, version.proof), vectors.root);
      assert.notEqual(protocol.proofRoot(result.leaf, [result.leaf]), vectors.root);
      return result.leaf;
    });
    assert.equal(protocol.proofRoot(leaves[0], [leaves[1]]), protocol.proofRoot(leaves[1], [leaves[0]]));
    assert.equal(protocol.proofRoot(leaves[0], []), leaves[0]);
  });

  it('normalizes metadata for signing and rejects noncanonical verification input', function () {
    const { title, changeNote } = vectors.versions[1];
    assert.equal(protocol.normalizeMetadata('ChainProof Cafe\u0301', 'Corrected table\r\nRow 2').title, title);
    assert.equal(protocol.normalizeMetadata(title, 'Corrected table\rRow 2').changeNote, changeNote);
    assert.throws(() => protocol.encodeMetadata('ChainProof Cafe\u0301', changeNote));
    assert.throws(() => protocol.encodeMetadata('\uD800', ''));
    assert.throws(() => protocol.encodeMetadata('\uDC00', ''));
    assert.doesNotThrow(() => protocol.encodeMetadata('📄', ''));
    assert.notEqual(protocol.metadataHash(title, changeNote + '!'), vectors.versions[1].message.metadataHash);
  });

  it('rejects swapped signatures, altered documents and a different signing domain', function () {
    const { message, senderSignature, receiverSignature } = vectors.versions[1];
    const verify = (domain, delivery, sender, receiver) => protocol.verifyVersion(domain, delivery, sender, receiver);
    const changed = protocol.pdfHash(new TextEncoder().encode(vectors.versions[1].pdf + 'x'));
    assert.throws(() => verify(vectors.domain, { ...message, pdfSha256: changed }, senderSignature, receiverSignature));
    assert.throws(() => verify(vectors.domain, message, receiverSignature, senderSignature));
    assert.throws(() => verify(vectors.domain, message, senderSignature, senderSignature));
    assert.throws(() => verify({ ...vectors.domain, chainId: '31338' }, message, senderSignature, receiverSignature));
    assert.throws(() => verify({ ...vectors.domain, verifyingContract: '0x' + '55'.repeat(20) }, message, senderSignature, receiverSignature));
    assert.throws(() => verify(vectors.domain, message, senderSignature.slice(0, -2) + '00', receiverSignature));
    assert.throws(() => verify(vectors.domain, { ...message, versionNo: '1' }, senderSignature, receiverSignature));
    assert.throws(() => verify(vectors.domain, { ...message, versionNo: '2\n' }, senderSignature, receiverSignature));
    assert.throws(() => verify(vectors.domain, message, senderSignature, '0x'));
    assert.notEqual(verify(vectors.domain, message, senderSignature, null).commitment, vectors.versions[1].commitment);
  });
});
