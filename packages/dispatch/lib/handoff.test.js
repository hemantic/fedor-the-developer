import assert from 'node:assert/strict';
import test from 'node:test';
import { SDK_HANDOFF_REFUSAL, handoff, sdkSelfHandoffBlock } from './handoff.js';

test('the sdk run cannot hand off its own slot', async () => {
  const result = await handoff({
    env: { DISPATCH_SDK_RUN: '1' },
    worktree: '/tmp/dispatch-handoff-refused',
    commandOf: () => {
      throw new Error('parent walk should not run');
    },
  });
  assert.deepEqual(result, { refused: true, reason: SDK_HANDOFF_REFUSAL });
});

test('a child of run-agent.js is the sdk agent', () => {
  const block = sdkSelfHandoffBlock({ DISPATCH_SDK_RUN: '' }, (pid) => {
    if (pid === process.ppid) {
      return { command: 'node scripts/dispatch/run-agent.js --worktree /tmp/slot', ppid: 1 };
    }
    return { command: 'launchd', ppid: 1 };
  });
  assert.equal(block, SDK_HANDOFF_REFUSAL);
});

test('a child of run-agent-claude.js is the dispatch agent', () => {
  const block = sdkSelfHandoffBlock({ DISPATCH_SDK_RUN: '' }, (pid) => {
    if (pid === process.ppid) {
      return {
        command: 'node packages/dispatch/run-agent-claude.js --worktree /tmp/slot',
        ppid: 1,
      };
    }
    return { command: 'launchd', ppid: 1 };
  });
  assert.equal(block, SDK_HANDOFF_REFUSAL);
});

test('a chat process is allowed to hand off', () => {
  const block = sdkSelfHandoffBlock({}, () => ({ command: 'Cursor', ppid: 1 }));
  assert.equal(block, null);
});
