import fs from 'node:fs';
import path from 'node:path';
import { commandArgv } from './project-command.js';

/** Full setup-worktree after a bad vendor clone can include npm build. */
export const SETUP_WORKTREE_TIMEOUT_MS = 30 * 60 * 1000;

/**
 * @param {string} scriptRoot
 * @param {(cmd: string, args: string[], opts?: { cwd?: string, timeout?: number, env?: NodeJS.ProcessEnv }) => { status: number|null, stdout: string, stderr: string, timedOut?: boolean }} run
 */
function resolvePhpBinary(scriptRoot, run) {
  const result = run('make', ['-s', 'php-bin'], { cwd: scriptRoot, timeout: 30_000 });
  if (result.status === 0 && result.stdout.trim() !== '') {
    return result.stdout.trim();
  }
  return 'php';
}

/**
 * @param {string} worktree
 * @param {string} scriptRoot
 */
function composerVendorUsableScript(worktree, scriptRoot) {
  const fromDispatcher = path.join(scriptRoot, 'scripts/composer-vendor-usable.sh');
  if (fs.existsSync(fromDispatcher)) {
    return fromDispatcher;
  }
  return path.join(worktree, 'scripts/composer-vendor-usable.sh');
}

/**
 * @param {string} worktree
 * @param {(cmd: string, args: string[], opts?: { cwd?: string, timeout?: number, env?: NodeJS.ProcessEnv }) => { status: number|null, stdout: string, stderr: string, timedOut?: boolean }} run
 * @param {string} [dispatcherRoot] Checkout that runs the dispatcher (scripts always resolve here first).
 * @returns {boolean}
 */
export function isComposerVendorUsable(worktree, run, dispatcherRoot) {
  const scriptRoot = dispatcherRoot || worktree;
  const script = composerVendorUsableScript(worktree, scriptRoot);
  const phpBin = resolvePhpBinary(scriptRoot, run);
  const phpDir = path.dirname(phpBin);
  const pathPrefix = phpDir === '.' ? '' : `${phpDir}${path.delimiter}`;
  const result = run('bash', [script, worktree], {
    cwd: worktree,
    timeout: 120_000,
    env: {
      ...process.env,
      ZETIQUE_PHP: phpBin,
      ZETIQUE_SCRIPT_ROOT: scriptRoot,
      PATH: `${pathPrefix}${process.env.PATH || ''}`,
    },
  });
  return result.status === 0;
}

/**
 * @param {string} worktree
 * @param {(cmd: string, args: string[], opts?: { cwd?: string, timeout?: number, env?: NodeJS.ProcessEnv }) => { status: number|null, stdout: string, stderr: string, timedOut?: boolean }} run
 * @param {string} [dispatcherRoot]
 * @param {string|null} [repairCommand]
 * @returns {{ ok: boolean, repaired: boolean, error?: string }}
 */
export function ensureComposerVendorForPublish(
  worktree,
  run,
  dispatcherRoot,
  repairCommand = 'make setup-worktree',
) {
  if (isComposerVendorUsable(worktree, run, dispatcherRoot)) {
    return { ok: true, repaired: false };
  }

  const repair = commandArgv(repairCommand, worktree) || { cmd: 'make', args: ['setup-worktree'] };
  const setup = run(repair.cmd, repair.args, {
    cwd: worktree,
    timeout: SETUP_WORKTREE_TIMEOUT_MS,
  });
  if (setup.status !== 0) {
    const output = `${setup.stderr || ''}\n${setup.stdout || ''}`.trim();
    return {
      ok: false,
      repaired: true,
      error: output || `${repairCommand || 'make setup-worktree'} failed while repairing vendor/`,
    };
  }

  if (isComposerVendorUsable(worktree, run, dispatcherRoot)) {
    return { ok: true, repaired: true };
  }

  return {
    ok: false,
    repaired: true,
    error:
      'Composer vendor/ still does not match composer.lock or cannot load autoload.php after make setup-worktree.',
  };
}
