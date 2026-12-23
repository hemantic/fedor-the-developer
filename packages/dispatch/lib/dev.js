import { spawnSync } from 'node:child_process';
import { DISPATCH_BOT_MARKER } from './comments.js';
import { commentIssue } from './gh.js';
import { withLockAt } from './lock.js';
import { lockPath } from './paths.js';
import { commandArgv, projectHooks } from './project-command.js';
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
 * `make dev` receives Make variables. Other commands can use {{APP_PORT}} and {{VITE_PORT}}.
 *
 * @param {string|null|undefined} command
 * @param {number} appPort
 * @param {number} vitePort
 */
function withPorts(command, appPort, vitePort) {
  if (!command) {
    return null;
  }
  if (command.includes('{{APP_PORT}}') || command.includes('{{VITE_PORT}}')) {
    return command
      .replaceAll('{{APP_PORT}}', String(appPort))
      .replaceAll('{{VITE_PORT}}', String(vitePort));
  }
  if (command.trim().startsWith('make ')) {
    const extra = [];
    if (appPort) {
      extra.push(`LOCAL_PORT=${appPort}`);
    }
    if (vitePort) {
      extra.push(`LOCAL_VITE_PORT=${vitePort}`);
    }
    return extra.length > 0 ? `${command} ${extra.join(' ')}` : command;
  }
  return command;
}

/**
 * @param {string} root
 * @param {number} issue
 */
export async function startSlotDev(root, issue) {
  const commandTemplate = projectHooks(root).devCommand;
  if (!commandTemplate) {
    throw new Error(
      'No devCommand in the fedor profile for this target. Set state-machine.devCommand, for example "make dev".',
    );
  }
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
  const command = withPorts(commandTemplate, appPort, vitePort);
  const argv = commandArgv(command, located.worktree);
  if (!argv) {
    throw new Error('devCommand is empty');
  }
  const result = spawnSync(argv.cmd, argv.args, {
    cwd: located.worktree,
    encoding: 'utf8',
    maxBuffer: 20 * 1024 * 1024,
  });
  const raw = `${result.stdout || ''}\n${result.stderr || ''}`;
  if (result.status !== 0) {
    throw new Error(`${command} failed:\n${raw}`);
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
  const template = projectHooks(root).stopDevCommand;
  if (!template) {
    return { issue, stopped: false };
  }
  const command = withPorts(template, slot.port || 0, slot.vitePort || 0);
  const argv = command ? commandArgv(command, slot.worktree) : null;
  if (argv) {
    spawnSync(argv.cmd, argv.args, { cwd: slot.worktree, encoding: 'utf8' });
  }
  return { issue, stopped: true };
}
