import { spawnSync } from 'node:child_process';
import { DISPATCH_BOT_MARKER } from './comments.js';
import { commentIssue } from './gh.js';
import { withLockAt } from './lock.js';
import { lockPath } from './paths.js';
import { findSlot, loadRegistry, saveRegistry, upsertSlot } from './registry.js';
import { writeSlotJson } from './worktree.js';

/**
 * @param {number} start
 * @param {number} [span]
 */
export function choosePort(start, span = 300) {
  for (let port = start; port < start + span; port++) {
    const result = spawnSync('lsof', ['-nP', `-iTCP:${port}`, '-sTCP:LISTEN'], {
      encoding: 'utf8',
    });
    if (result.status !== 0 || !(result.stdout || '').trim()) {
      return port;
    }
  }
  throw new Error(`No free TCP port from ${start} to ${start + span - 1}`);
}

/**
 * @param {string} root
 * @param {number} issue
 */
export async function startSlotDev(root, issue) {
  const located = await withLockAt(lockPath(root), () => {
    const registry = loadRegistry(root);
    const slot = findSlot(registry, issue);
    if (!slot) {
      throw new Error(`No dispatch slot for #${issue}`);
    }
    return { worktree: slot.worktree, branch: slot.branch };
  });

  const appPort = choosePort(8001);
  const vitePort = choosePort(5173);
  const result = spawnSync(
    'make',
    ['dev', `LOCAL_PORT=${appPort}`, `LOCAL_VITE_PORT=${vitePort}`],
    {
      cwd: located.worktree,
      encoding: 'utf8',
      maxBuffer: 20 * 1024 * 1024,
    },
  );
  const raw = `${result.stdout || ''}\n${result.stderr || ''}`;
  if (result.status !== 0) {
    throw new Error(`make dev failed:\n${raw}`);
  }
  const match = raw.match(/App URL:\s*(https?:\/\/\S+)/);
  const appUrl = match?.[1] || `http://localhost:${appPort}`;

  await withLockAt(lockPath(root), () => {
    const registry = loadRegistry(root);
    const slot = findSlot(registry, issue);
    if (!slot) {
      return;
    }
    slot.port = appPort;
    slot.vitePort = vitePort;
    slot.appUrl = appUrl;
    upsertSlot(registry, slot);
    saveRegistry(registry, root);
    writeSlotJson(slot.worktree, {
      issue: slot.issue,
      branch: slot.branch,
      appUrl,
      owner: slot.owner,
      phase: slot.phase,
      fast: slot.fast,
      agentId: slot.agentId,
      runId: slot.runId,
      port: appPort,
      vitePort,
    });
  });

  commentIssue(
    issue,
    [DISPATCH_BOT_MARKER, `Dev server for #${issue} is up at ${appUrl}.`].join('\n'),
    root,
  );
  return { issue, appUrl, port: appPort, vitePort };
}

/**
 * @param {string} root
 * @param {number} issue
 */
export async function stopSlotDev(root, issue) {
  const slot = await withLockAt(lockPath(root), () => {
    const registry = loadRegistry(root);
    const found = findSlot(registry, issue);
    if (!found) {
      throw new Error(`No dispatch slot for #${issue}`);
    }
    return { worktree: found.worktree, port: found.port, vitePort: found.vitePort };
  });
  const args = ['stop-dev'];
  if (slot.port) {
    args.push(`LOCAL_PORT=${slot.port}`);
  }
  if (slot.vitePort) {
    args.push(`LOCAL_VITE_PORT=${slot.vitePort}`);
  }
  spawnSync('make', args, { cwd: slot.worktree, encoding: 'utf8' });
  return { issue, stopped: true };
}
