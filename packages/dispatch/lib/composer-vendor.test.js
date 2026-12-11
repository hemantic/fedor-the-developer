import assert from 'node:assert/strict';
import test from 'node:test';
import {
  SETUP_WORKTREE_TIMEOUT_MS,
  ensureComposerVendorForPublish,
  isComposerVendorUsable,
} from './composer-vendor.js';

/**
 * @param {{
 *   usable?: boolean,
 *   calls?: string[][],
 * }} [opts]
 */
function mockRun(opts = {}) {
  let usable = opts.usable ?? false;
  /** @type {string[][]} */
  const calls = opts.calls || [];
  return (
    /** @type {string} */ cmd,
    /** @type {string[]} */ args,
    /** @type {{ cwd?: string, timeout?: number } | undefined} */ runOpts,
  ) => {
    calls.push([cmd, ...args]);
    if (cmd === 'make' && args[0] === '-s' && args[1] === 'php-bin') {
      return { status: 0, stdout: '/usr/bin/php8.5\n', stderr: '' };
    }
    if (cmd === 'bash' && args[0]?.endsWith('composer-vendor-usable.sh')) {
      return { status: usable ? 0 : 1, stdout: '', stderr: '' };
    }
    if (cmd === 'make' && args[0] === 'setup-worktree') {
      assert.equal(runOpts?.timeout, SETUP_WORKTREE_TIMEOUT_MS);
      usable = true;
      return { status: 0, stdout: 'ok', stderr: '' };
    }
    return { status: 0, stdout: '', stderr: '' };
  };
}

test('ensureComposerVendorForPublish repairs once before format', () => {
  /** @type {string[][]} */
  const calls = [];
  const worktree = '/tmp/wt';
  const result = ensureComposerVendorForPublish(worktree, mockRun({ calls }), '/dispatcher');
  assert.equal(result.ok, true);
  assert.equal(result.repaired, true);
  assert.equal(calls.length, 5);
  assert.deepEqual(calls[0], ['make', '-s', 'php-bin']);
  assert.equal(calls[1][0], 'bash');
  assert.match(calls[1][1] || '', /composer-vendor-usable\.sh$/);
  assert.equal(calls[1][2], worktree);
  assert.deepEqual(calls[2], ['make', 'setup-worktree']);
  assert.deepEqual(calls[3], ['make', '-s', 'php-bin']);
  assert.equal(calls[4][0], 'bash');
});

test('ensureComposerVendorForPublish skips setup when vendor is already usable', () => {
  /** @type {string[][]} */
  const calls = [];
  const result = ensureComposerVendorForPublish(
    '/tmp/wt',
    mockRun({ usable: true, calls }),
    '/dispatcher',
  );
  assert.equal(result.ok, true);
  assert.equal(result.repaired, false);
  assert.equal(calls.filter((c) => c[1] === 'setup-worktree').length, 0);
});

test('ensureComposerVendorForPublish stops when repair does not fix vendor', () => {
  const result = ensureComposerVendorForPublish(
    '/tmp/wt',
    (cmd, args) => {
      if (cmd === 'make' && args[0] === '-s' && args[1] === 'php-bin') {
        return { status: 0, stdout: '/usr/bin/php\n', stderr: '' };
      }
      if (cmd === 'bash') {
        return { status: 1, stdout: '', stderr: '' };
      }
      if (cmd === 'make') {
        return { status: 0, stdout: '', stderr: '' };
      }
      return { status: 0, stdout: '', stderr: '' };
    },
    '/dispatcher',
  );
  assert.equal(result.ok, false);
  assert.equal(result.repaired, true);
  assert.match(result.error || '', /still does not match composer.lock/);
});

test('isComposerVendorUsable delegates to the shell gate with worktree path', () => {
  let invoked = false;
  assert.equal(
    isComposerVendorUsable(
      '/wt',
      (cmd, args) => {
        if (cmd === 'make') {
          return { status: 0, stdout: '/usr/bin/php\n', stderr: '' };
        }
        if (cmd === 'bash') {
          invoked = true;
          assert.match(args[0] || '', /composer-vendor-usable\.sh$/);
          assert.equal(args[1], '/wt');
        }
        return { status: 0, stdout: '', stderr: '' };
      },
      '/dispatcher',
    ),
    true,
  );
  assert.equal(invoked, true);
});
