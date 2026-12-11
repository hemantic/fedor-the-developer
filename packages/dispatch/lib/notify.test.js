import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { notifyLogPath, notifyOperator } from './notify.js';

test('notifyOperator appends to notify.log without a hook', () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-notify-'));
  const saved = process.env.DISPATCH_NOTIFY_HOOK;
  delete process.env.DISPATCH_NOTIFY_HOOK;
  try {
    // notifyLogPath uses dispatchHome(root) → real ~/.cursor/worktrees/<app>
    // So exercise the helper by calling with a message and checking via=log.
    const result = notifyOperator(root, 'hello from test');
    assert.equal(result.via, 'log');
    assert.equal(result.ok, true);
    const file = notifyLogPath(root);
    assert.equal(fs.existsSync(file), true);
    assert.match(fs.readFileSync(file, 'utf8'), /hello from test/);
  } finally {
    if (saved === undefined) {
      delete process.env.DISPATCH_NOTIFY_HOOK;
    } else {
      process.env.DISPATCH_NOTIFY_HOOK = saved;
    }
  }
});
