import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

/**
 * @param {string} root
 * @param {string[]} args
 * @param {{ env?: NodeJS.ProcessEnv, input?: string }} [opts]
 */
function git(root, args, opts = {}) {
  return execFileSync('git', args, {
    cwd: root,
    encoding: 'utf8',
    stdio: ['pipe', 'pipe', 'pipe'],
    env: opts.env || process.env,
    input: opts.input,
  }).trim();
}

/**
 * @param {string} root
 * @param {string[]} args
 */
function gitOk(root, args) {
  return spawnSync('git', args, { cwd: root, encoding: 'utf8' }).status === 0;
}

/**
 * @param {string} root
 * @param {string[]} paths
 * @returns {string[]}
 */
export function normalizeCarryPaths(root, paths) {
  if (!Array.isArray(paths) || paths.length === 0) {
    throw new Error('carry requires at least one --carry path');
  }
  const seen = new Set();
  const out = [];
  for (const raw of paths) {
    const abs = path.resolve(root, String(raw));
    const rel = path.relative(root, abs);
    if (!rel || rel.startsWith('..') || path.isAbsolute(rel)) {
      throw new Error(`carry path must be inside the repo: ${raw}`);
    }
    if (seen.has(rel)) {
      continue;
    }
    seen.add(rel);
    out.push(rel);
  }
  return out;
}

/**
 * Fetch origin/main, require a local change on every path, and refuse when a
 * tracked path's HEAD blob differs from origin/main (stale local main).
 *
 * @param {string} root
 * @param {string[]} paths
 * @returns {string[]}
 */
export function validateCarry(root, paths) {
  const normalized = normalizeCarryPaths(root, paths);
  git(root, ['fetch', 'origin', 'main']);
  for (const rel of normalized) {
    const abs = path.join(root, rel);
    if (!fs.existsSync(abs) || !fs.statSync(abs).isFile()) {
      throw new Error(`carry path missing or not a file: ${rel}`);
    }
    const status = git(root, ['status', '--porcelain', '--', rel]);
    if (!status) {
      throw new Error(`carry path has no local change: ${rel}`);
    }
    const trackedInHead = gitOk(root, ['cat-file', '-e', `HEAD:${rel}`]);
    if (!trackedInHead) {
      continue;
    }
    let headBlob;
    let originBlob;
    try {
      headBlob = git(root, ['rev-parse', `HEAD:${rel}`]);
      originBlob = git(root, ['rev-parse', `origin/main:${rel}`]);
    } catch {
      throw new Error(`pull main first: cannot compare ${rel} to origin/main`);
    }
    if (headBlob !== originBlob) {
      throw new Error(
        `pull main first: ${rel} differs between HEAD and origin/main (would overwrite upstream edits)`,
      );
    }
  }
  return normalized;
}

/**
 * @param {string} absPath
 * @returns {string}
 */
function fileMode(absPath) {
  const mode = fs.statSync(absPath).mode;
  return (mode & 0o111) !== 0 ? '100755' : '100644';
}

/**
 * Build a commit of the carried paths on top of origin/main and push it to
 * refs/heads/<branch> without touching the main checkout's HEAD or index.
 * Idempotent when the remote branch already has the same tree.
 *
 * @param {string} root
 * @param {{ branch: string, paths: string[], message: string }} opts
 * @returns {{ sha: string, pushed: boolean, skipped: boolean }}
 */
export function pushCarry(root, opts) {
  const paths = normalizeCarryPaths(root, opts.paths);
  const branch = opts.branch;
  if (!branch) {
    throw new Error('pushCarry requires a branch');
  }
  const message = opts.message || 'Add product docs';
  git(root, ['fetch', 'origin', 'main']);

  const indexFile = path.join(os.tmpdir(), `zetique-carry-index-${process.pid}-${Date.now()}`);
  const env = { ...process.env, GIT_INDEX_FILE: indexFile };
  try {
    git(root, ['read-tree', 'origin/main'], { env });
    for (const rel of paths) {
      const abs = path.join(root, rel);
      const blob = git(root, ['hash-object', '-w', '--', abs], { env });
      git(root, ['update-index', '--add', '--cacheinfo', `${fileMode(abs)},${blob},${rel}`], {
        env,
      });
    }
    const tree = git(root, ['write-tree'], { env });
    const parent = git(root, ['rev-parse', 'origin/main']);

    const remoteRef = `refs/remotes/origin/${branch}`;
    spawnSync('git', ['fetch', 'origin', `${branch}:refs/remotes/origin/${branch}`], {
      cwd: root,
      encoding: 'utf8',
    });
    if (gitOk(root, ['rev-parse', '--verify', remoteRef])) {
      const remoteTree = git(root, ['rev-parse', `${remoteRef}^{tree}`]);
      if (remoteTree === tree) {
        const sha = git(root, ['rev-parse', remoteRef]);
        return { sha, pushed: false, skipped: true };
      }
    }

    const sha = git(root, ['commit-tree', tree, '-p', parent, '-m', message], { env });
    git(root, ['push', 'origin', `${sha}:refs/heads/${branch}`]);
    return { sha, pushed: true, skipped: false };
  } finally {
    try {
      fs.unlinkSync(indexFile);
    } catch {
      // ignore
    }
  }
}

/**
 * Restore tracked carried paths to HEAD and delete untracked ones.
 * Call only after a successful pushCarry.
 *
 * @param {string} root
 * @param {string[]} paths
 */
export function clearCarried(root, paths) {
  const normalized = normalizeCarryPaths(root, paths);
  for (const rel of normalized) {
    const trackedInHead = gitOk(root, ['cat-file', '-e', `HEAD:${rel}`]);
    if (trackedInHead) {
      git(root, ['restore', '--staged', '--worktree', '--source=HEAD', '--', rel]);
    } else {
      const abs = path.join(root, rel);
      if (fs.existsSync(abs)) {
        fs.unlinkSync(abs);
      }
      spawnSync('git', ['rm', '--cached', '-f', '--', rel], { cwd: root, encoding: 'utf8' });
    }
  }
}

/**
 * @param {string} root
 * @param {number|string} issue
 * @returns {string|null}
 */
export function remoteIssueBranch(root, issue) {
  const n = Number(issue);
  if (!Number.isInteger(n) || n < 1) {
    return null;
  }
  const out = spawnSync('git', ['ls-remote', '--heads', 'origin', `${n}-*`], {
    cwd: root,
    encoding: 'utf8',
  });
  if (out.status !== 0 || !out.stdout?.trim()) {
    return null;
  }
  const lines = out.stdout
    .trim()
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);
  for (const line of lines) {
    const match = line.match(/\s+refs\/heads\/(\S+)$/);
    if (match) {
      return match[1];
    }
  }
  return null;
}

/**
 * @param {string} body
 * @param {string[]} paths
 * @returns {string}
 */
export function appendProductDocsSection(body, paths) {
  const base = String(body || '').trimEnd();
  const list = paths.map((p) => `- \`${p}\` (committed on this issue's branch)`).join('\n');
  const section = `## Product docs\n\n${list}`;
  if (!base) {
    return section;
  }
  if (/\n## Product docs\n/.test(`\n${base}\n`)) {
    return base;
  }
  return `${base}\n\n${section}`;
}
