import assert from 'node:assert/strict';
import test from 'node:test';
import {
  batchDiffFromMain,
  classifyMergeQueueFailure,
  failureSharedWithMain,
  looksAdvisoryFailure,
  looksFormatFailure,
} from './mq-failure.js';

test('classifyMergeQueueFailure refines Static summary with audit-php log', () => {
  const result = classifyMergeQueueFailure({
    jobs: [{ name: 'Static summary', conclusion: 'FAILURE' }],
    logExcerpt: 'audit-php failed\ncomposer audit',
  });
  assert.match(result.failedChecks[0] || '', /audit-php/i);
});

test('looksFormatFailure reads pint failures from the log', () => {
  assert.equal(looksFormatFailure({ logExcerpt: 'Pint fix required' }), true);
  assert.equal(looksFormatFailure({ logExcerpt: 'audit-php failed' }), false);
});

test('looksAdvisoryFailure detects composer audit logs', () => {
  assert.equal(looksAdvisoryFailure({ logExcerpt: 'audit-php failed\nPKSA-abc' }), true);
  assert.equal(looksAdvisoryFailure({ failedChecks: ['Static / audit-php'] }), true);
});

test('advisory failures on an unchanged lockfile are shared with main', () => {
  assert.equal(
    failureSharedWithMain({
      classification: { class: 'own', failedChecks: ['Static / audit-php'] },
      batchDiff: { files: [], touchesLockfile: false, touchesComposerJson: false },
      mainQualityFailed: false,
      advisoryFailure: true,
    }),
    true,
  );
});

test('failureSharedWithMain respects inherited plus unchanged lockfile', () => {
  assert.equal(
    failureSharedWithMain({
      classification: { class: 'inherited', failedChecks: ['Static summary'] },
      batchDiff: { files: [], touchesLockfile: false, touchesComposerJson: false },
      mainQualityFailed: true,
    }),
    true,
  );
  assert.equal(
    failureSharedWithMain({
      classification: { class: 'inherited', failedChecks: ['Static summary'] },
      batchDiff: { files: ['composer.lock'], touchesLockfile: true, touchesComposerJson: false },
      mainQualityFailed: true,
    }),
    false,
  );
});

test('batchDiffFromMain lists files between main and HEAD', async () => {
  const { execFileSync } = await import('node:child_process');
  const fs = await import('node:fs');
  const os = await import('node:os');
  const path = await import('node:path');
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'mq-diff-'));
  const repo = path.join(home, 'repo');
  fs.mkdirSync(repo, { recursive: true });
  execFileSync('git', ['init'], { cwd: repo, stdio: 'ignore' });
  execFileSync('git', ['config', 'user.email', 't@example.com'], { cwd: repo });
  execFileSync('git', ['config', 'user.name', 't'], { cwd: repo });
  fs.writeFileSync(path.join(repo, 'README'), 'a');
  execFileSync('git', ['add', 'README'], { cwd: repo });
  execFileSync('git', ['commit', '-m', 'base'], { cwd: repo });
  const base = execFileSync('git', ['rev-parse', 'HEAD'], { cwd: repo, encoding: 'utf8' }).trim();
  fs.writeFileSync(path.join(repo, 'app.txt'), 'b');
  execFileSync('git', ['add', 'app.txt'], { cwd: repo });
  execFileSync('git', ['commit', '-m', 'candidate'], { cwd: repo });
  const diff = batchDiffFromMain(repo, base);
  assert.deepEqual(diff.files, ['app.txt']);
  fs.rmSync(home, { recursive: true, force: true });
});
