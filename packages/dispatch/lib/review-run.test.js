import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {
  codexReviewArgs,
  maybeSpawnReviewer,
  resolveCodexBin,
  reviewSpawnEligibility,
} from './review-run.js';

/** @returns {(worktree: string) => { ok: true, scope: string }} */
function scopeWithChanges() {
  return () => ({ ok: true, scope: 'self-review' });
}

function tempWorktree() {
  return fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-review-'));
}

test('codex review args pin the model and read the prompt from stdin', () => {
  assert.deepEqual(
    codexReviewArgs({
      worktree: '/wt',
      model: 'gpt-6.2-astra',
      lastMessageFile: '/wt/.dispatch/review-last.txt',
    }),
    [
      'exec',
      '--model',
      'gpt-6.2-astra',
      '--cd',
      '/wt',
      '--dangerously-bypass-approvals-and-sandbox',
      '--color',
      'never',
      '--json',
      '--output-last-message',
      '/wt/.dispatch/review-last.txt',
      '-',
    ],
  );
});

test('codex binary prefers the copy next to the running node', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-codex-bin-'));
  const sibling = path.join(dir, 'codex');
  fs.writeFileSync(sibling, '#!/bin/sh\n');
  assert.equal(resolveCodexBin({}, path.join(dir, 'node')), sibling);
  assert.equal(
    resolveCodexBin({ DISPATCH_CODEX_BIN: '/custom/codex' }, path.join(dir, 'node')),
    '/custom/codex',
  );
  assert.equal(resolveCodexBin({}, path.join(dir, 'missing', 'node')), 'codex');
});

test('review spawns codex on the pinned Astra model and marks the sha', () => {
  const dir = tempWorktree();
  const previous = process.env.DISPATCH_CODEX_REVIEW_MODEL;
  delete process.env.DISPATCH_CODEX_REVIEW_MODEL;
  /** @type {Array<{ model: string, prompt: string }>} */
  const calls = [];
  try {
    const result = maybeSpawnReviewer({
      worktree: dir,
      issue: 12,
      title: 'T',
      body: 'B',
      head: 'abc123',
      resolveScope: scopeWithChanges(),
      spawn(opts) {
        calls.push(opts);
        return { pid: 42, model: opts.model };
      },
    });
    assert.equal(result.started, true);
    assert.equal(result.pid, 42);
    assert.equal(result.model, 'gpt-6.2-astra');
    assert.equal(calls.length, 1);
    assert.equal(calls[0].model, 'gpt-6.2-astra');
    assert.match(calls[0].prompt, /gpt-6\.2-astra/);
    assert.match(calls[0].prompt, /Codex CLI/);
    const again = maybeSpawnReviewer({
      worktree: dir,
      issue: 12,
      head: 'abc123',
      resolveScope: scopeWithChanges(),
      spawn() {
        throw new Error('should not spawn');
      },
    });
    assert.equal(again.skipped, 'already-done');
  } finally {
    if (previous === undefined) {
      delete process.env.DISPATCH_CODEX_REVIEW_MODEL;
    } else {
      process.env.DISPATCH_CODEX_REVIEW_MODEL = previous;
    }
  }
});

test('a missing codex binary does not mark the review done', () => {
  const dir = tempWorktree();
  const result = maybeSpawnReviewer({
    worktree: dir,
    issue: 1,
    head: 'sha1',
    resolveScope: scopeWithChanges(),
    bin: path.join(dir, 'no-such-codex'),
  });
  assert.equal(result.started, false);
  assert.equal(result.skipped, 'codex-missing');
  assert.equal(fs.existsSync(path.join(dir, '.dispatch', 'review-done')), false);
});

test('empty scope skips codex and marks the sha reviewed', () => {
  const dir = tempWorktree();
  const result = maybeSpawnReviewer({
    worktree: dir,
    issue: 9,
    head: 'empty-sha',
    resolveScope: () => ({ ok: true, scope: 'empty' }),
    spawn() {
      throw new Error('should not spawn');
    },
  });
  assert.equal(result.skipped, 'scope-empty');
  assert.equal(
    fs.readFileSync(path.join(dir, '.dispatch', 'review-done'), 'utf8').trim(),
    'empty-sha',
  );
});

test('failed scope script does not mark the sha reviewed', () => {
  const dir = tempWorktree();
  const result = maybeSpawnReviewer({
    worktree: dir,
    issue: 9,
    head: 'fail-sha',
    resolveScope: () => ({ ok: false, error: 'boom' }),
    spawn() {
      throw new Error('should not spawn');
    },
  });
  assert.equal(result.skipped, 'scope-failed');
  assert.equal(fs.existsSync(path.join(dir, '.dispatch', 'review-done')), false);
});

test('review spawn eligibility follows green review transitions', () => {
  assert.deepEqual(
    reviewSpawnEligibility({
      phase: 'review',
      gate: 'green',
      phaseChanged: true,
      worktreeHead: 'sha-a',
    }),
    { eligible: true, greenSha: 'sha-a', entering: true },
  );
  assert.deepEqual(
    reviewSpawnEligibility({
      phase: 'review',
      gate: 'green',
      phaseChanged: false,
      worktreeHead: 'sha-a',
      reviewGreenSha: 'sha-a',
    }),
    { eligible: true, greenSha: 'sha-a', entering: false },
  );
  assert.deepEqual(
    reviewSpawnEligibility({
      phase: 'review',
      gate: 'green',
      phaseChanged: false,
      worktreeHead: 'sha-b',
      reviewGreenSha: 'sha-a',
    }),
    { eligible: false, reason: 'head-moved' },
  );
  assert.deepEqual(
    reviewSpawnEligibility({
      phase: 'awaiting_ci',
      gate: 'green',
      phaseChanged: true,
      worktreeHead: 'sha-a',
    }),
    { eligible: false, reason: 'not-review-green' },
  );
});

test('failed codex spawn is retried on the same green sha', () => {
  const dir = tempWorktree();
  let attempts = 0;
  const first = maybeSpawnReviewer({
    worktree: dir,
    issue: 3,
    head: 'retry-sha',
    resolveScope: scopeWithChanges(),
    bin: path.join(dir, 'no-such-codex'),
  });
  assert.equal(first.skipped, 'codex-missing');
  assert.equal(fs.existsSync(path.join(dir, '.dispatch', 'review-done')), false);

  const second = maybeSpawnReviewer({
    worktree: dir,
    issue: 3,
    head: 'retry-sha',
    resolveScope: scopeWithChanges(),
    spawn(opts) {
      attempts += 1;
      return { pid: 99, model: opts.model };
    },
  });
  assert.equal(second.started, true);
  assert.equal(attempts, 1);
});
