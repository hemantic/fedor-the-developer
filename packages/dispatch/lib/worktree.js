import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { commandArgv, projectHooks } from './project-command.js';
import { ensureDir, repoRoot, slotDir, slotJsonPath } from './paths.js';

/**
 * Worktree directory exists but `git` cannot resolve a repository (broken gitlink).
 *
 * @param {string} worktreePath
 */
export function isHollowWorktree(worktreePath) {
  if (!worktreePath || !fs.existsSync(worktreePath)) {
    return false;
  }
  const probe = spawnSync('git', ['rev-parse', '--git-dir'], {
    cwd: worktreePath,
    encoding: 'utf8',
  });
  return probe.status !== 0;
}

/**
 * Drop a hollow slot worktree and recreate it from origin.
 *
 * @param {string} root
 * @param {{ worktree: string, branch: string }} slot
 * @returns {{ repaired: boolean, error?: string }}
 */
export function repairHollowSlotWorktree(root, slot) {
  if (!isHollowWorktree(slot.worktree)) {
    return { repaired: false };
  }
  try {
    spawnSync('rm', ['-rf', slot.worktree], { encoding: 'utf8' });
    spawnSync('git', ['worktree', 'prune'], { cwd: root, encoding: 'utf8' });
    addWorktree(root, slot.branch, slot.worktree);
    return { repaired: true };
  } catch (err) {
    return { repaired: false, error: err.message };
  }
}

/**
 * @param {string} root
 * @param {string} branch
 * @param {string} worktreePath
 */
export function addWorktree(root, branch, worktreePath) {
  ensureDir(path.dirname(worktreePath));
  if (fs.existsSync(worktreePath)) {
    return;
  }

  execFileSync('git', ['fetch', 'origin', 'main'], { cwd: root, stdio: 'pipe', timeout: 120_000 });
  spawnSync('git', ['fetch', 'origin', `+refs/heads/${branch}:refs/remotes/origin/${branch}`], {
    cwd: root,
    stdio: 'pipe',
    timeout: 120_000,
  });

  const localExists =
    spawnSync('git', ['show-ref', '--verify', '--quiet', `refs/heads/${branch}`], {
      cwd: root,
    }).status === 0;
  const remoteExists =
    spawnSync('git', ['show-ref', '--verify', '--quiet', `refs/remotes/origin/${branch}`], {
      cwd: root,
    }).status === 0;

  if (localExists) {
    execFileSync('git', ['worktree', 'add', worktreePath, branch], {
      cwd: root,
      stdio: 'pipe',
    });
  } else if (remoteExists) {
    execFileSync(
      'git',
      ['worktree', 'add', '--track', '-b', branch, worktreePath, `origin/${branch}`],
      {
        cwd: root,
        stdio: 'pipe',
      },
    );
  } else {
    execFileSync('git', ['worktree', 'add', '-b', branch, worktreePath, 'origin/main'], {
      cwd: root,
      stdio: 'pipe',
    });
  }
}

/**
 * Run the profile provision command. Null is a no-op so a non-CRM target
 * is not forced through `make setup-worktree`.
 *
 * @param {string} worktreePath
 * @param {string} [root]
 */
export function setupWorktree(worktreePath, root = repoRoot()) {
  const command = projectHooks(root).provisionCommand;
  const argv = command ? commandArgv(command, worktreePath) : null;
  if (!argv) {
    return;
  }
  const result = spawnSync(argv.cmd, argv.args, {
    cwd: worktreePath,
    encoding: 'utf8',
    maxBuffer: 20 * 1024 * 1024,
  });
  if (result.status !== 0) {
    throw new Error(`${command} failed:\n${result.stderr || ''}\n${result.stdout || ''}`);
  }
}

/**
 * @param {string} worktreePath
 * @param {string} [root]
 * @returns {{ appUrl: string, port: number|null, raw: string }}
 */
export function startDev(worktreePath, root = repoRoot()) {
  const command = projectHooks(root).devCommand;
  const argv = command ? commandArgv(command, worktreePath) : null;
  if (!argv) {
    throw new Error('No devCommand in the fedor profile for this target.');
  }
  const result = spawnSync(argv.cmd, argv.args, {
    cwd: worktreePath,
    encoding: 'utf8',
    maxBuffer: 20 * 1024 * 1024,
  });
  const raw = `${result.stdout || ''}\n${result.stderr || ''}`;
  if (result.status !== 0) {
    throw new Error(`${command} failed:\n${raw}`);
  }
  const match = raw.match(/App URL:\s*(https?:\/\/\S+)/);
  const appUrl = match?.[1] ?? '';
  const portMatch = appUrl.match(/:(\d+)/);
  return {
    appUrl,
    port: portMatch ? Number(portMatch[1]) : null,
    raw,
  };
}

/**
 * @param {string} worktreePath
 * @param {string} [root]
 */
export function stopDev(worktreePath, root = repoRoot()) {
  const command = projectHooks(root).stopDevCommand;
  const argv = command ? commandArgv(command, worktreePath) : null;
  if (!argv) {
    return;
  }
  spawnSync(argv.cmd, argv.args, {
    cwd: worktreePath,
    encoding: 'utf8',
  });
}

/**
 * @param {string} root
 * @param {string} worktreePath
 * @param {string} branch
 */
export function removeWorktreeAndBranch(root, worktreePath, branch) {
  if (fs.existsSync(worktreePath)) {
    stopDev(worktreePath);
    const remove = spawnSync('git', ['worktree', 'remove', '--force', worktreePath], {
      cwd: root,
      encoding: 'utf8',
    });
    if (remove.status !== 0) {
      spawnSync('rm', ['-rf', worktreePath], { encoding: 'utf8' });
      spawnSync('git', ['worktree', 'prune'], { cwd: root });
    }
  }
  spawnSync('git', ['branch', '-D', branch], { cwd: root, encoding: 'utf8' });
  spawnSync('git', ['push', 'origin', '--delete', branch], { cwd: root, encoding: 'utf8' });
}

/**
 * @param {string} worktreePath
 * @param {Record<string, any>} slot
 */
export function writeSlotJson(worktreePath, slot) {
  ensureDir(slotDir(worktreePath));
  fs.writeFileSync(slotJsonPath(worktreePath), `${JSON.stringify(slot, null, 2)}\n`);
}

/**
 * @param {string} worktreePath
 */
export function readSlotJson(worktreePath) {
  const file = slotJsonPath(worktreePath);
  if (!fs.existsSync(file)) {
    return null;
  }
  return JSON.parse(fs.readFileSync(file, 'utf8'));
}

/**
 * @param {string} worktreePath
 */
export function worktreeHasUncommittedChanges(worktreePath) {
  if (!worktreePath || !fs.existsSync(worktreePath)) {
    return false;
  }
  const result = spawnSync('git', ['status', '--porcelain'], {
    cwd: worktreePath,
    encoding: 'utf8',
  });
  if (result.status !== 0) {
    return false;
  }
  return Boolean((result.stdout || '').trim());
}
