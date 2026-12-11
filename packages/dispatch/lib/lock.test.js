import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { acquireLockAt, LockBusyError } from './lock.js';

function tempLock() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-lock-'));
  return path.join(dir, 'lock.json');
}

test('a live lock rejects a second acquire', () => {
  const file = tempLock();
  const release = acquireLockAt(file);
  assert.throws(() => acquireLockAt(file, { waitMs: 0 }), LockBusyError);
  release();
  const again = acquireLockAt(file);
  again();
});

test('a lock whose owner pid is dead is taken over', async () => {
  const file = tempLock();
  const child = spawn(process.execPath, ['-e', 'setInterval(() => {}, 1000)'], { stdio: 'ignore' });
  await new Promise((resolve) => child.once('spawn', resolve));
  const pid = child.pid;
  child.kill('SIGKILL');
  await new Promise((resolve) => child.once('exit', resolve));
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, `${JSON.stringify({ pid, at: new Date().toISOString() })}\n`);
  const release = acquireLockAt(file, { waitMs: 0 });
  const held = JSON.parse(fs.readFileSync(file, 'utf8'));
  assert.equal(held.pid, process.pid);
  release();
  assert.equal(fs.existsSync(file), false);
});
