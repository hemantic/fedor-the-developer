import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { clearOutcome, readOutcome, writeOutcome } from './outcome.js';

function tempWorktree() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-outcome-'));
  fs.mkdirSync(path.join(dir, '.dispatch'), { recursive: true });
  return dir;
}

test('writeOutcome round-trips through readOutcome', () => {
  const worktree = tempWorktree();
  writeOutcome(worktree, { status: 'done', summary: 'ready', at: '2026-11-11T12:00:00.000Z' });
  assert.deepEqual(readOutcome(worktree), {
    status: 'done',
    summary: 'ready',
    question: undefined,
    at: '2026-11-11T12:00:00.000Z',
  });
  clearOutcome(worktree);
  assert.equal(readOutcome(worktree), null);
});

test('ready_for_publish is accepted as done', () => {
  const worktree = tempWorktree();
  fs.writeFileSync(
    path.join(worktree, '.dispatch', 'outcome.json'),
    '{"status":"ready_for_publish","summary":"ship it"}\n',
  );
  const outcome = readOutcome(worktree);
  assert.equal(outcome?.status, 'done');
  assert.equal(outcome?.summary, 'ship it');
});

test('invalid outcome status is ignored on read', () => {
  const worktree = tempWorktree();
  fs.writeFileSync(path.join(worktree, '.dispatch', 'outcome.json'), '{"status":"weird"}\n');
  assert.equal(readOutcome(worktree), null);
});
