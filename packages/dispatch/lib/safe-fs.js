/**
 * Containment boundary for dispatch IO: every path is resolved and checked
 * against approved roots before reaching fs.*. Callers must not use raw fs
 * for dispatch-home / worktree files.
 */
import fs from 'node:fs';
import path from 'node:path';
import { dispatchHome, ensureDir, worktreesBase } from './paths.js';

/**
 * @param {string} root
 * @param {string} resolved
 * @returns {string}
 */
function assertUnderRoot(root, resolved) {
  const prefix = root.endsWith(path.sep) ? root : `${root}${path.sep}`;
  if (resolved !== root && !resolved.startsWith(prefix)) {
    throw new Error(`path escapes allowed root (${root}): ${resolved}`);
  }
  return resolved;
}

/**
 * Resolve `candidate` and require it to stay under `base` (realpath when present).
 * Uses realpath so `/var` vs `/private/var` and in-base symlinks stay consistent.
 *
 * @param {string} base
 * @param {string} candidate
 * @returns {string}
 */
export function resolveContained(base, candidate) {
  const rootLex = path.resolve(base);
  let root = rootLex;
  try {
    if (fs.existsSync(rootLex)) {
      root = fs.realpathSync(rootLex);
    }
  } catch {
    root = rootLex;
  }

  const resolvedLex = path.resolve(candidate);
  if (fs.existsSync(resolvedLex)) {
    const realResolved = fs.realpathSync(resolvedLex);
    return assertUnderRoot(root, realResolved);
  }

  // New path: parent must stay inside the real base; also allow lexical match
  // against the unresolved base (macOS /var → /private/var).
  if (fs.existsSync(path.dirname(resolvedLex))) {
    const realParent = fs.realpathSync(path.dirname(resolvedLex));
    assertUnderRoot(root, realParent);
    return resolvedLex;
  }

  try {
    return assertUnderRoot(root, resolvedLex);
  } catch {
    return assertUnderRoot(rootLex, resolvedLex);
  }
}

/**
 * Paths the local dispatcher may touch: repo checkout, dispatch home, and worktrees.
 *
 * @param {string} root
 * @param {string} candidate
 * @returns {string}
 */
export function assertApprovedPath(root, candidate) {
  const bases = [root, dispatchHome(root), worktreesBase(root)];
  for (const base of bases) {
    try {
      return resolveContained(base, candidate);
    } catch {
      // try next approved root
    }
  }
  throw new Error(`path outside approved roots: ${candidate}`);
}

/**
 * @param {string} root
 * @param {string} candidate
 * @returns {string}
 */
export function assertUnderDispatchHome(root, candidate) {
  return resolveContained(dispatchHome(root), candidate);
}

/**
 * Containment-checked filesystem helpers. Non-literal paths stay inside one
 * function so Codacy/Semgrep path findings concentrate here.
 *
 * @param {string} root
 * @param {string} file
 * @param {'dispatch'|'approved'} [scope]
 */
function safePath(root, file, scope = 'dispatch') {
  return scope === 'approved'
    ? assertApprovedPath(root, file)
    : assertUnderDispatchHome(root, file);
}

/**
 * @param {string} root
 * @param {string} file
 * @param {'dispatch'|'approved'} [scope]
 */
export function safeExists(root, file, scope = 'dispatch') {
  const target = safePath(root, file, scope);
  return fs.existsSync(target);
}

/**
 * @param {string} root
 * @param {string} file
 * @param {BufferEncoding} [encoding]
 * @param {'dispatch'|'approved'} [scope]
 * @returns {string}
 */
export function safeReadFile(root, file, encoding = 'utf8', scope = 'dispatch') {
  const target = safePath(root, file, scope);
  return fs.readFileSync(target, { encoding });
}

/**
 * @param {string} root
 * @param {string} file
 * @param {string|Buffer} data
 * @param {'dispatch'|'approved'} [scope]
 */
export function safeWriteFile(root, file, data, scope = 'dispatch') {
  const target = safePath(root, file, scope);
  ensureDir(path.dirname(target));
  fs.writeFileSync(target, data);
}

/**
 * Atomic write via temp + rename, both under the same approved root.
 *
 * @param {string} root
 * @param {string} file
 * @param {string|Buffer} data
 * @param {'dispatch'|'approved'} [scope]
 */
export function safeWriteFileAtomic(root, file, data, scope = 'dispatch') {
  const target = safePath(root, file, scope);
  ensureDir(path.dirname(target));
  const tmp = `${target}.tmp-${process.pid}`;
  const tmpSafe = safePath(root, tmp, scope);
  fs.writeFileSync(tmpSafe, data);
  fs.renameSync(tmpSafe, target);
}

/**
 * @param {string} root
 * @param {string} file
 * @param {string|Buffer} data
 * @param {'dispatch'|'approved'} [scope]
 */
export function safeAppendFile(root, file, data, scope = 'dispatch') {
  const target = safePath(root, file, scope);
  ensureDir(path.dirname(target));
  fs.appendFileSync(target, data);
}

/**
 * @param {string} root
 * @param {string} file
 * @param {'dispatch'|'approved'} [scope]
 */
export function safeUnlink(root, file, scope = 'dispatch') {
  const target = safePath(root, file, scope);
  fs.unlinkSync(target);
}

/**
 * @param {string} root
 * @param {string} from
 * @param {string} to
 * @param {'dispatch'|'approved'} [scope]
 */
export function safeRename(root, from, to, scope = 'dispatch') {
  const src = safePath(root, from, scope);
  const dest = safePath(root, to, scope);
  ensureDir(path.dirname(dest));
  fs.renameSync(src, dest);
}

/**
 * @param {string} root
 * @param {string} dir
 * @param {'dispatch'|'approved'} [scope]
 */
export function safeMkdir(root, dir, scope = 'dispatch') {
  const target = safePath(root, dir, scope);
  fs.mkdirSync(target, { recursive: true });
}
