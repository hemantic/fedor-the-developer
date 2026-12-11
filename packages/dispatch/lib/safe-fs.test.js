import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { dispatchHome } from './paths.js';
import {
  assertApprovedPath,
  resolveContained,
  safeExists,
  safeReadFile,
  safeWriteFileAtomic,
} from './safe-fs.js';

function withFakeHome(fn) {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-safe-fs-'));
  const prevHome = process.env.HOME;
  process.env.HOME = home;
  const root = path.join(home, 'repo');
  fs.mkdirSync(root, { recursive: true });
  try {
    return fn(root, home);
  } finally {
    if (prevHome === undefined) {
      delete process.env.HOME;
    } else {
      process.env.HOME = prevHome;
    }
    fs.rmSync(home, { recursive: true, force: true });
  }
}

test('resolveContained rejects path escape', () => {
  const base = '/tmp/dispatch-base';
  assert.throws(() => resolveContained(base, '/tmp/other/file'), /escapes allowed root/);
});

test('assertApprovedPath allows dispatch home and rejects outsiders', () => {
  withFakeHome((root) => {
    const inside = path.join(dispatchHome(root), 'metrics', 'current.prom');
    assert.equal(assertApprovedPath(root, inside), path.resolve(inside));
    assert.throws(() => assertApprovedPath(root, '/etc/passwd'), /outside approved roots/);
  });
});

test('safeWriteFileAtomic round-trips under dispatch home', () => {
  withFakeHome((root) => {
    const file = path.join(dispatchHome(root), 'metrics', 'observation.json');
    safeWriteFileAtomic(root, file, '{"claimable":2}\n');
    assert.equal(safeExists(root, file), true);
    assert.equal(safeReadFile(root, file), '{"claimable":2}\n');
  });
});

test('resolveContained rejects symlink escape outside the base', () => {
  withFakeHome((root, home) => {
    const base = path.join(dispatchHome(root), 'metrics');
    fs.mkdirSync(base, { recursive: true });
    const outside = path.join(home, 'secret.txt');
    fs.writeFileSync(outside, 'nope\n');
    const link = path.join(base, 'escape');
    fs.symlinkSync(outside, link);
    assert.throws(() => resolveContained(base, link), /escapes allowed root/);
  });
});
