import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {
  appendProductDocsSection,
  clearCarried,
  pushCarry,
  remoteIssueBranch,
  validateCarry,
} from './carry.js';

/**
 * @param {string} cwd
 * @param {string[]} args
 */
function git(cwd, args) {
  return execFileSync('git', args, { cwd, encoding: 'utf8' }).trim();
}

/**
 * Bare origin + clone with main tracking origin/main.
 * @returns {{ bare: string, clone: string, cleanup: () => void }}
 */
function makeRepos() {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-carry-'));
  const bare = path.join(base, 'origin.git');
  const seed = path.join(base, 'seed');
  const clone = path.join(base, 'clone');
  fs.mkdirSync(seed);
  git(seed, ['init', '-b', 'main']);
  git(seed, ['config', 'user.email', 'carry@test']);
  git(seed, ['config', 'user.name', 'Carry Test']);
  fs.mkdirSync(path.join(seed, 'docs', 'product', 'prds'), { recursive: true });
  fs.writeFileSync(path.join(seed, 'docs', 'product', 'capabilities.md'), 'cap v1\n');
  fs.writeFileSync(path.join(seed, 'README.md'), 'hello\n');
  git(seed, ['add', '.']);
  git(seed, ['commit', '-m', 'init']);
  execFileSync('git', ['clone', '--bare', seed, bare], { encoding: 'utf8' });
  execFileSync('git', ['clone', bare, clone], { encoding: 'utf8' });
  git(clone, ['config', 'user.email', 'carry@test']);
  git(clone, ['config', 'user.name', 'Carry Test']);
  return {
    bare,
    clone,
    cleanup: () => fs.rmSync(base, { recursive: true, force: true }),
  };
}

test('validateCarry rejects paths with no local change', () => {
  const { clone, cleanup } = makeRepos();
  try {
    assert.throws(() => validateCarry(clone, ['docs/product/capabilities.md']), /no local change/);
  } finally {
    cleanup();
  }
});

test('validateCarry rejects when HEAD is behind origin/main on a tracked path', () => {
  const { bare, clone, cleanup } = makeRepos();
  try {
    const other = path.join(path.dirname(clone), 'other');
    git(path.dirname(clone), ['clone', bare, other]);
    git(other, ['config', 'user.email', 'carry@test']);
    git(other, ['config', 'user.name', 'Carry Test']);
    fs.writeFileSync(path.join(other, 'docs', 'product', 'capabilities.md'), 'cap upstream\n');
    git(other, ['add', 'docs/product/capabilities.md']);
    git(other, ['commit', '-m', 'upstream edit']);
    git(other, ['push', 'origin', 'main']);

    fs.writeFileSync(path.join(clone, 'docs', 'product', 'capabilities.md'), 'cap local\n');
    assert.throws(() => validateCarry(clone, ['docs/product/capabilities.md']), /pull main first/);
  } finally {
    cleanup();
  }
});

test('pushCarry commits only carried paths on top of origin/main and is idempotent', () => {
  const { clone, cleanup } = makeRepos();
  try {
    const prd = 'docs/product/prds/20261018-example.md';
    fs.mkdirSync(path.join(clone, 'docs', 'product', 'prds'), { recursive: true });
    fs.writeFileSync(path.join(clone, prd), '# PRD\n');
    fs.writeFileSync(path.join(clone, 'docs', 'product', 'capabilities.md'), 'cap v2\n');
    fs.writeFileSync(path.join(clone, 'README.md'), 'should not be carried\n');

    const paths = validateCarry(clone, [prd, 'docs/product/capabilities.md']);
    assert.deepEqual(paths, [prd, 'docs/product/capabilities.md']);

    const first = pushCarry(clone, {
      branch: '99-example',
      paths,
      message: '#99 Add PRD-20261018-example',
    });
    assert.equal(first.pushed, true);
    assert.equal(first.skipped, false);

    const treeFiles = git(clone, ['ls-tree', '-r', '--name-only', first.sha]).split('\n');
    assert.ok(treeFiles.includes(prd));
    assert.ok(treeFiles.includes('docs/product/capabilities.md'));
    assert.equal(git(clone, ['show', `${first.sha}:docs/product/capabilities.md`]), 'cap v2');
    assert.equal(git(clone, ['show', `${first.sha}:README.md`]), 'hello');

    const second = pushCarry(clone, {
      branch: '99-example',
      paths,
      message: '#99 Add PRD-20261018-example',
    });
    assert.equal(second.skipped, true);
    assert.equal(second.pushed, false);
    assert.equal(second.sha, first.sha);

    assert.equal(remoteIssueBranch(clone, 99), '99-example');
    assert.equal(remoteIssueBranch(clone, 100), null);

    clearCarried(clone, paths);
    assert.equal(fs.existsSync(path.join(clone, prd)), false);
    assert.equal(
      fs.readFileSync(path.join(clone, 'docs', 'product', 'capabilities.md'), 'utf8'),
      'cap v1\n',
    );
    assert.equal(fs.readFileSync(path.join(clone, 'README.md'), 'utf8'), 'should not be carried\n');
  } finally {
    cleanup();
  }
});

test('appendProductDocsSection lists paths once', () => {
  const once = appendProductDocsSection('Implement the feature.', ['docs/product/prds/x.md']);
  assert.match(once, /## Product docs/);
  assert.match(once, /docs\/product\/prds\/x\.md/);
  const twice = appendProductDocsSection(once, ['docs/product/prds/x.md']);
  assert.equal(twice, once);
});
