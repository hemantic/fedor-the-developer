import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { worktreesBase } from './paths.js';
import { recordLaunchBestEffort } from './tick.js';

test('recordLaunchBestEffort swallows metrics failures', () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-tick-metrics-'));
  const prevHome = process.env.HOME;
  process.env.HOME = home;
  try {
    // metrics/ is a file, so the counters write throws. The helper must swallow it.
    // (A directory named counters.lock makes acquireLockAt spin; don't use that.)
    const root = path.join(home, 'repo');
    fs.mkdirSync(root, { recursive: true });
    const metricsDir = path.join(worktreesBase(root), '.dispatch', 'metrics');
    fs.mkdirSync(path.dirname(metricsDir), { recursive: true });
    fs.writeFileSync(metricsDir, 'not-a-directory');
    assert.doesNotThrow(() => {
      recordLaunchBestEffort(root, 1, 'implement');
    });
  } finally {
    if (prevHome === undefined) {
      delete process.env.HOME;
    } else {
      process.env.HOME = prevHome;
    }
    fs.rmSync(home, { recursive: true, force: true });
  }
});
