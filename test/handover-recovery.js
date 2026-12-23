const assert = require('node:assert/strict');
const { ZeroAddress, ZeroHash } = require('ethers');

describe('Handover anchor recovery', function () {
  const hash = '0x' + '11'.repeat(32);
  const batch = { batchId: '1', root: '0x' + '22'.repeat(32), count: 2 };
  const address = '0x' + '33'.repeat(20);
  const deployment = { anchor: address, deploymentBlock: 10 };
  const empty = { root: ZeroHash, count: 0n, anchor: ZeroAddress };
  const anchored = { root: batch.root, count: 2n, anchor: address };
  let inspectAnchorTransaction;

  before(async function () {
    ({ inspectAnchorTransaction } = await import('../src/lib/handover-recovery.mjs'));
  });

  function fixture({ onChain = empty, events = [], receipt = null, transaction = null } = {}) {
    const calls = [];
    const contract = {
      async getBatch(id) {
        calls.push('batch');
        assert.equal(id, batch.batchId);
        if (onChain instanceof Error) throw onChain;
        return onChain;
      },
      filters: {
        BatchAnchored(id, root, count, anchor) {
          assert.deepEqual([id, root, count, anchor], [batch.batchId, batch.root, null, address]);
          return 'filter';
        }
      },
      async queryFilter(filter, from, to) {
        calls.push('events');
        assert.deepEqual([filter, from, to], ['filter', deployment.deploymentBlock, 'latest']);
        return events;
      }
    };
    const lookup = (name, response) => async (requestedHash) => {
      calls.push(name);
      assert.equal(requestedHash, hash);
      if (response instanceof Error) throw response;
      return response;
    };
    const provider = {
      getTransactionReceipt: lookup('receipt', receipt),
      getTransaction: lookup('transaction', transaction)
    };
    return { calls, inspect: () => inspectAnchorTransaction(provider, contract, batch, deployment, hash) };
  }

  it('recovers the matching on-chain transaction before inspecting the cache', async function () {
    const replacement = '0x' + '44'.repeat(32);
    const { calls, inspect } = fixture({ onChain: anchored, events: [{ args: { count: 2n }, transactionHash: replacement }] });
    assert.deepEqual(await inspect(), { state: 'anchored', hash: replacement });
    assert.deepEqual(calls, ['batch', 'events']);
  });

  it('fails closed on an inconsistent batch, missing anchor event, or RPC failure', async function () {
    for (const options of [
      { onChain: { ...anchored, root: ZeroHash } },
      { onChain: { ...empty, root: batch.root } },
      { onChain: anchored },
      { onChain: new Error('offline') }
    ]) {
      const { inspect, calls } = fixture(options);
      await assert.rejects(inspect);
      assert.equal(calls.includes('receipt'), false);
    }
    const { inspect } = fixture({ transaction: new Error('offline') });
    await assert.rejects(inspect, /offline/);
  });

  for (const [name, options, state] of [
    ['missing from both wallet RPC lookups', {}, 'missing'],
    ['visible pending', { transaction: { hash, blockNumber: null } }, 'pending'],
    ['mined with no receipt yet', { transaction: { hash, blockNumber: 12 } }, 'pending'],
    ['mined and reverted', { receipt: { hash, status: 0 } }, 'failed'],
    ['mined and successful without a matching batch', { receipt: { hash, status: 1 } }, 'unverified'],
    ['reported as failed and pending by different RPC responses', { receipt: { hash, status: 0 }, transaction: { hash, blockNumber: null } }, 'pending']
  ]) {
    it(`classifies a transaction ${name}`, async function () {
      const { calls, inspect } = fixture(options);
      assert.deepEqual(await inspect(), { state });
      assert.deepEqual(calls, ['batch', 'receipt', 'transaction']);
    });
  }

  it('rechecks the registry and both lookups on each inspection', async function () {
    const { calls, inspect } = fixture();
    await inspect();
    await inspect();
    assert.deepEqual(calls, ['batch', 'receipt', 'transaction', 'batch', 'receipt', 'transaction']);
  });
});
