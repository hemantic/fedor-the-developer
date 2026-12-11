import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { clearConfigCache } from '@fedor/core';
import {
  FORMAT_TIMEOUT_MS,
  publishSlot,
  restoreFormatChangesOutsideBranch,
  snapshotDirtyPaths,
} from './publish.js';

/** CRM publish hooks, so these tests keep the Zetique format and prepush path. */
function enableZetiquePublish(dir) {
  fs.mkdirSync(path.join(dir, '.fedor'), { recursive: true });
  fs.writeFileSync(
    path.join(dir, '.fedor', 'state-machine.json'),
    JSON.stringify({
      formatCommand: 'make format',
      prepushCommand: 'bash scripts/prepush.sh',
      provisionCommand: 'make setup-worktree',
      composerVendorGate: true,
    }),
  );
  clearConfigCache();
}

/** @typedef {{ cwd?: string, timeout?: number, env?: NodeJS.ProcessEnv }} PublishRunOpts */

function tempWorktree() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-publish-'));
  fs.mkdirSync(path.join(dir, '.dispatch'), { recursive: true });
  return dir;
}

test('unusable vendor returns before format', () => {
  const worktree = tempWorktree();
  enableZetiquePublish(worktree);
  let formatCalled = false;
  const result = publishSlot({
    worktree,
    issue: 42,
    title: 'Test',
    root: worktree,
    run: (cmd, args) => {
      if (cmd === 'make' && args[0] === '-s' && args[1] === 'php-bin') {
        return { status: 0, stdout: '/usr/bin/php\n', stderr: '' };
      }
      if (cmd === 'bash' && args[0]?.endsWith('composer-vendor-usable.sh')) {
        return { status: 1, stdout: '', stderr: '' };
      }
      if (cmd === 'make' && args[0] === 'setup-worktree') {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'make' && args[0] === 'format') {
        formatCalled = true;
      }
      return { status: 0, stdout: '', stderr: '' };
    },
  });
  assert.equal(result.status, 'vendor-infra-failed');
  assert.equal(formatCalled, false);
  assert.equal(result.vendorRepaired, true);
});

test('format failure returns without pushing', () => {
  const worktree = tempWorktree();
  enableZetiquePublish(worktree);
  /** @type {number|undefined} */
  let timeout;
  const result = publishSlot({
    worktree,
    issue: 42,
    title: 'Test',
    root: worktree,
    run: (cmd, args, opts) => {
      if (cmd === 'make' && args[0] === '-s' && args[1] === 'php-bin') {
        return { status: 0, stdout: '/usr/bin/php\n', stderr: '' };
      }
      if (cmd === 'bash' && args[0]?.endsWith('composer-vendor-usable.sh')) {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'make' && args[0] === 'format') {
        timeout = opts?.timeout;
        return { status: 1, stdout: '', stderr: 'format boom' };
      }
      return { status: 0, stdout: '', stderr: '' };
    },
  });
  assert.equal(result.status, 'format-failed');
  assert.equal(result.timedOut, false);
  assert.equal(timeout, FORMAT_TIMEOUT_MS);
  assert.ok(FORMAT_TIMEOUT_MS >= 20 * 60 * 1000);
});

test('format killed at the time limit is a timeout, not a style failure', () => {
  const worktree = tempWorktree();
  enableZetiquePublish(worktree);
  const result = publishSlot({
    worktree,
    issue: 42,
    title: 'Test',
    root: worktree,
    run: (cmd, args) => {
      if (cmd === 'make' && args[0] === '-s' && args[1] === 'php-bin') {
        return { status: 0, stdout: '/usr/bin/php\n', stderr: '' };
      }
      if (cmd === 'bash' && args[0]?.endsWith('composer-vendor-usable.sh')) {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'make' && args[0] === 'format') {
        return {
          status: null,
          stdout: '10 files with changes',
          stderr: '',
          signal: 'SIGTERM',
          timedOut: true,
        };
      }
      return { status: 0, stdout: '', stderr: '' };
    },
  });
  assert.equal(result.status, 'format-failed');
  assert.equal(result.timedOut, true);
  assert.match(result.error || '', /timed out after 1200s and was killed/);
  assert.doesNotMatch(result.error || '', /Fix the tooling/);
});

test('successful publish pushes and ensures a PR', () => {
  const worktree = tempWorktree();
  enableZetiquePublish(worktree);
  let pushed = false;
  let created = false;
  /** @type {string|null} */
  let prepushPath = null;
  /** @type {NodeJS.ProcessEnv|undefined} */
  let pushEnv;
  const result = publishSlot({
    worktree,
    issue: 42,
    title: 'Test',
    root: worktree,
    run: (cmd, args, /** @type {PublishRunOpts | undefined} */ opts) => {
      if (cmd === 'make' && args[0] === '-s' && args[1] === 'php-bin') {
        return { status: 0, stdout: '/usr/bin/php\n', stderr: '' };
      }
      if (cmd === 'bash' && args[0]?.endsWith('composer-vendor-usable.sh')) {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'bash' && args[0]?.endsWith('scripts/prepush.sh')) {
        prepushPath = args[0];
      }
      if (cmd === 'git' && args[0] === 'status') {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'git' && args[0] === 'push') {
        pushed = true;
        pushEnv = opts?.env;
      }
      return { status: 0, stdout: '', stderr: '' };
    },
    ghFn: () => {
      created = true;
      return '';
    },
    /** @type {(args: string[], opts?: object) => any} */
    ghJsonFn: (args, opts) => {
      void opts?.cwd;
      if (args.includes('pr') && args.includes('view') && args.includes('number,state')) {
        return created ? { number: 99, state: 'OPEN' } : null;
      }
      if (args.includes('pr') && args.includes('view')) {
        return created ? 99 : null;
      }
      return null;
    },
  });
  assert.equal(result.status, 'ok');
  assert.equal(pushed, true);
  assert.equal(result.prNumber, 99);
  assert.equal(prepushPath, path.join(worktree, 'scripts/prepush.sh'));
  assert.equal(pushEnv?.PREPUSH, '0');
});

test('prepush runs against the worktree script, not a foreign root path', () => {
  const worktree = tempWorktree();
  const foreignRoot = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-foreign-'));
  enableZetiquePublish(foreignRoot);
  /** @type {string[]} */
  const bashScripts = [];
  const result = publishSlot({
    worktree,
    issue: 7,
    title: 'Gate',
    root: foreignRoot,
    run: (cmd, args) => {
      if (cmd === 'make' && args[0] === '-s' && args[1] === 'php-bin') {
        return { status: 0, stdout: '/usr/bin/php\n', stderr: '' };
      }
      if (cmd === 'bash' && args[0]?.endsWith('composer-vendor-usable.sh')) {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'bash') {
        bashScripts.push(args[0]);
        return { status: 1, stdout: '', stderr: 'ERROR: jscpd found 1 new clones' };
      }
      return { status: 0, stdout: '', stderr: '' };
    },
  });
  assert.equal(result.status, 'prepush-failed');
  assert.deepEqual(bashScripts, [path.join(worktree, 'scripts/prepush.sh')]);
  assert.ok(fs.existsSync(path.join(worktree, '.dispatch', 'prepush-failure.md')));
});

test('jscpd errors from git push are classified as prepush-failed', () => {
  const worktree = tempWorktree();
  const stderr =
    'ERROR: jscpd found 2 new clones not in the baseline\nerror: failed to push some refs';
  const result = publishSlot({
    worktree,
    issue: 8,
    title: 'Push gate',
    root: worktree,
    run: (cmd, args) => {
      if (cmd === 'make' && args[0] === '-s' && args[1] === 'php-bin') {
        return { status: 0, stdout: '/usr/bin/php\n', stderr: '' };
      }
      if (cmd === 'bash' && args[0]?.endsWith('composer-vendor-usable.sh')) {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'git' && args[0] === 'status') {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'git' && args[0] === 'push') {
        return { status: 1, stdout: '', stderr };
      }
      return { status: 0, stdout: '', stderr: '' };
    },
  });
  assert.equal(result.status, 'prepush-failed');
  assert.match(result.prepushLog || '', /jscpd found 2 new clones/);
  const failureFile = path.join(worktree, '.dispatch', 'prepush-failure.md');
  assert.ok(fs.existsSync(failureFile));
  assert.match(fs.readFileSync(failureFile, 'utf8'), /jscpd found 2 new clones/);
});

test('restoreFormatChangesOutsideBranch reverts dirty paths outside the branch', () => {
  const worktree = tempWorktree();
  /** @type {string[]} */
  const restored = [];
  restoreFormatChangesOutsideBranch(worktree, (cmd, args) => {
    if (cmd === 'git' && args[0] === 'rev-parse') {
      return { status: 0, stdout: '', stderr: '' };
    }
    if (cmd === 'git' && args[0] === 'merge-base') {
      return { status: 0, stdout: 'abc123', stderr: '' };
    }
    if (
      cmd === 'git' &&
      args[0] === 'diff' &&
      args.some((arg) => String(arg).includes('...HEAD'))
    ) {
      return { status: 0, stdout: 'app/IssueScope.php\n', stderr: '' };
    }
    if (cmd === 'git' && args[0] === 'diff' && args.at(-1) === 'HEAD') {
      return { status: 0, stdout: 'app/IssueScope.php\napp/StrayFormat.php\n', stderr: '' };
    }
    if (cmd === 'git' && args[0] === 'restore') {
      restored.push(args[args.length - 1]);
      return { status: 0, stdout: '', stderr: '' };
    }
    return { status: 0, stdout: '', stderr: '' };
  });
  assert.deepEqual(restored, ['app/StrayFormat.php']);
});

test('restoreFormatChangesOutsideBranch keeps paths that were dirty before format', () => {
  const worktree = tempWorktree();
  /** @type {string[]} */
  const restored = [];
  restoreFormatChangesOutsideBranch(
    worktree,
    (cmd, args) => {
      if (cmd === 'git' && args[0] === 'rev-parse') {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'git' && args[0] === 'merge-base') {
        return { status: 0, stdout: 'abc123', stderr: '' };
      }
      if (
        cmd === 'git' &&
        args[0] === 'diff' &&
        args.some((arg) => String(arg).includes('...HEAD'))
      ) {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'git' && args[0] === 'diff' && args.at(-1) === 'HEAD') {
        return {
          status: 0,
          stdout: '.github/workflows/release.yml\napp/StrayFormat.php\n',
          stderr: '',
        };
      }
      if (cmd === 'git' && args[0] === 'restore') {
        restored.push(args[args.length - 1]);
        return { status: 0, stdout: '', stderr: '' };
      }
      return { status: 0, stdout: '', stderr: '' };
    },
    new Set(['.github/workflows/release.yml']),
  );
  assert.deepEqual(restored, ['app/StrayFormat.php']);
});

test('snapshotDirtyPaths returns null when git cannot list the tree', () => {
  const worktree = tempWorktree();
  const paths = snapshotDirtyPaths(worktree, () => ({ status: 1, stdout: '', stderr: 'fatal' }));
  assert.equal(paths, null);
});

test('publish skips the format restore when the pre-format snapshot fails', () => {
  const worktree = tempWorktree();
  /** @type {string[]} */
  const restored = [];
  const result = publishSlot({
    worktree,
    issue: 1066,
    title: 'Keep the edit',
    root: worktree,
    run: (cmd, args) => {
      if (cmd === 'git' && args[0] === 'diff' && args.at(-1) === 'HEAD') {
        return { status: 1, stdout: '', stderr: 'fatal: bad revision' };
      }
      if (cmd === 'git' && args[0] === 'restore') {
        restored.push(args[args.length - 1]);
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'git' && args[0] === 'status') {
        return { status: 0, stdout: '', stderr: '' };
      }
      return { status: 0, stdout: '', stderr: '' };
    },
    ghFn: () => '',
    /** @type {(args: string[], opts?: object) => any} */
    ghJsonFn: () => ({ number: 1113, state: 'OPEN' }),
  });
  assert.equal(result.status, 'ok');
  assert.deepEqual(restored, []);
});

test('ordinary git push failures stay push-failed', () => {
  const worktree = tempWorktree();
  const result = publishSlot({
    worktree,
    issue: 9,
    title: 'Network',
    root: worktree,
    run: (cmd, args) => {
      if (cmd === 'make' && args[0] === '-s' && args[1] === 'php-bin') {
        return { status: 0, stdout: '/usr/bin/php\n', stderr: '' };
      }
      if (cmd === 'bash' && args[0]?.endsWith('composer-vendor-usable.sh')) {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'git' && args[0] === 'status') {
        return { status: 0, stdout: '', stderr: '' };
      }
      if (cmd === 'git' && args[0] === 'push') {
        return {
          status: 1,
          stdout: '',
          stderr: 'fatal: unable to access remote: Could not resolve host',
        };
      }
      return { status: 0, stdout: '', stderr: '' };
    },
  });
  assert.equal(result.status, 'push-failed');
  assert.match(result.error || '', /Could not resolve host/);
  assert.equal(fs.existsSync(path.join(worktree, '.dispatch', 'prepush-failure.md')), false);
});
