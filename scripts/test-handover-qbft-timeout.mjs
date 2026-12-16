import assert from 'node:assert/strict';
import test from 'node:test';
import * as qbft from './handover-qbft.mjs';

test('a stalled check fails at its phase deadline and receives cancellation', async () => {
  assert.equal(typeof qbft.withDeadline, 'function');
  let signal;
  await assert.rejects(qbft.withDeadline('test startup', 20, (deadline) => {
    signal = deadline;
    return new Promise(() => {});
  }), /test startup.*20 ms/);
  assert.equal(signal.aborted, true);
});

test('polling retries an unavailable node and returns the first ready state', async () => {
  assert.equal(typeof qbft.waitFor, 'function');
  let attempts = 0;
  const state = await qbft.withDeadline('test recovery', 5000, (signal) => qbft.waitFor(() => {
    attempts += 1;
    if (attempts === 1) throw new Error('temporary connection failure');
    if (attempts === 2) return false;
    return { height: 3 };
  }, signal));
  assert.deepEqual(state, { height: 3 });
  assert.equal(attempts, 3);
});
