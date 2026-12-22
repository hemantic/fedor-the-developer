import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { buildReleasePrompt, cancelActiveRun, spawnAgentRun, transcriptTail } from './agent.js';
import { ghJson } from './gh.js';
import { withLockAt } from './lock.js';
import { lockPath, mainCheckoutFromCwd, slotJsonPath } from './paths.js';
import { agentIdForLaunch, ensureChatCatalog } from './chats.js';
import { findSlot, loadRegistry, saveRegistry, upsertSlot } from './registry.js';
import { readSlotJson, writeSlotJson } from './worktree.js';

export const SDK_HANDOFF_REFUSAL =
  'This process is the dispatch SDK agent. Do not hand off. Finish the task and write .dispatch/outcome.json with status done, needs_input, no_change, or blocked. Owner stays sdk.';

/**
 * @param {number} pid
 * @returns {{ command: string, ppid: number }}
 */
function psProcess(pid) {
  const command = execFileSync('ps', ['-o', 'command=', '-p', String(pid)], {
    encoding: 'utf8',
  }).trim();
  const ppid = Number.parseInt(
    execFileSync('ps', ['-o', 'ppid=', '-p', String(pid)], { encoding: 'utf8' }).trim(),
    10,
  );
  return { command, ppid: Number.isFinite(ppid) ? ppid : 0 };
}

/**
 * The SDK run must not take its own slot. A chat takeover does not have
 * DISPATCH_SDK_RUN and is not a child of run-agent.js.
 *
 * @param {NodeJS.ProcessEnv} [env]
 * @param {(pid: number) => { command?: string, ppid?: number }} [readProcess]
 * @returns {string | null}
 */
export function sdkSelfHandoffBlock(env = process.env, readProcess = psProcess) {
  if (env.DISPATCH_SDK_RUN === '1') {
    return SDK_HANDOFF_REFUSAL;
  }
  let pid = process.ppid;
  for (let i = 0; i < 12 && pid > 1; i += 1) {
    let info;
    try {
      info = readProcess(pid);
    } catch {
      break;
    }
    if (
      info?.command?.includes('run-agent.js') ||
      info?.command?.includes('run-agent-cli.js') ||
      info?.command?.includes('run-agent-bb.js')
    ) {
      return SDK_HANDOFF_REFUSAL;
    }
    pid = info?.ppid || 0;
  }
  return null;
}

/**
 * Transfer ownership of the current worktree slot from SDK → chat.
 *
 * @param {{ worktree?: string, root?: string, env?: NodeJS.ProcessEnv, commandOf?: (pid: number) => { command?: string, ppid?: number } }} [opts]
 */
export async function handoff(opts = {}) {
  const blocked = sdkSelfHandoffBlock(opts.env || process.env, opts.commandOf);
  if (blocked) {
    return { refused: true, reason: blocked };
  }
  const worktree = path.resolve(opts.worktree || process.cwd());
  const root = opts.root || mainCheckoutFromCwd(worktree);
  return withLockAt(lockPath(root), () => handoffUnlocked(worktree, root), { waitMs: 30_000 });
}

/**
 * Give a chat-owned slot back to the SDK agent.
 *
 * @param {{ worktree?: string, root?: string, issue?: number }} opts
 */
export async function releaseToAgent(opts = {}) {
  const worktree = opts.worktree ? path.resolve(opts.worktree) : null;
  const root = opts.root || (worktree ? mainCheckoutFromCwd(worktree) : mainCheckoutFromCwd());
  return withLockAt(
    lockPath(root),
    () => {
      const registry = loadRegistry(root);
      const local = worktree ? readSlotJson(worktree) : null;
      const issue = opts.issue || local?.issue;
      if (!issue) {
        throw new Error('release needs --issue or a worktree with .dispatch/slot.json');
      }
      const slot = findSlot(registry, issue);
      if (!slot) {
        throw new Error(`No dispatch slot for #${issue}`);
      }
      const view = ghJson(['issue', 'view', String(issue), '--json', 'title'], { cwd: root });
      ensureChatCatalog(slot);
      slot.owner = 'sdk';
      slot.resumesUsed = 0;
      slot.prepushResumesUsed = 0;
      slot.conflictResumesUsed = 0;
      slot.ciLastChanceUsed = false;
      slot.autoAgent = true;
      if (slot.phase !== 'plan') {
        slot.phase = 'implement';
      }
      const launched = spawnAgentRun({
        worktree: slot.worktree,
        prompt: buildReleasePrompt({ issue: slot.issue, title: view?.title || slot.branch }),
        agentId: agentIdForLaunch(slot, 'release'),
        promptKind: 'release',
        stage: slot.phase,
        issue: slot.issue,
      });
      slot.launch = { pid: launched.pid, startedAt: new Date().toISOString() };
      upsertSlot(registry, slot);
      saveRegistry(registry, root);
      writeSlotJson(slot.worktree, {
        ...(local || {}),
        issue: slot.issue,
        branch: slot.branch,
        owner: 'sdk',
        phase: slot.phase,
        agentId: slot.agentId,
        primaryAgentId: slot.primaryAgentId,
        runId: slot.runId,
        appUrl: slot.appUrl,
      });
      return { issue: slot.issue, phase: slot.phase, worktree: slot.worktree };
    },
    { waitMs: 30_000 },
  );
}

async function handoffUnlocked(worktree, root) {
  const local = readSlotJson(worktree);
  if (!local?.issue) {
    throw new Error(`No .dispatch/slot.json in ${worktree}`);
  }

  const registry = loadRegistry(root);
  const slot = findSlot(registry, local.issue) || {
    issue: local.issue,
    branch: local.branch,
    worktree,
    owner: 'sdk',
    phase: local.phase || 'implement',
    agentId: local.agentId,
    runId: local.runId,
    appUrl: local.appUrl,
    fast: local.fast,
  };

  if (slot.agentId) {
    await cancelActiveRun({
      agentId: slot.agentId,
      runId: slot.runId,
      worktree,
    });
  }

  const issue = ghJson(
    ['issue', 'view', String(slot.issue), '--json', 'number,title,body,labels,url'],
    { cwd: root },
  );

  let transcript = '';
  if (slot.agentId) {
    transcript = await transcriptTail({
      agentId: slot.agentId,
      worktree,
    });
  }

  const briefing = [
    `# Handoff briefing for #${slot.issue}`,
    '',
    `Title: ${issue.title}`,
    `URL: ${issue.url}`,
    `Branch: ${slot.branch}`,
    `App URL: ${slot.appUrl || '(unknown)'}`,
    `Previous owner: sdk → chat`,
    `Phase: ${slot.phase}`,
    '',
    '## Issue body',
    '',
    issue.body || '(empty)',
    '',
    '## Labels',
    '',
    (issue.labels || []).map((l) => `- ${l.name}`).join('\n') || '(none)',
    '',
    '## SDK transcript (tail)',
    '',
    transcript || '(none)',
    '',
    '## Operator rules',
    '',
    `- Every commit subject starts with \`#${slot.issue} \`.`,
    `- PR body includes \`Fixes #${slot.issue}\`.`,
    '- Do not merge; operator merges on GitHub or via /merge-worktree.',
    '- Read `.dispatch/inbox.md` each turn for new issue comments.',
    '- `cli.js release` hands the slot back to the SDK agent. A chat slot does not occupy a worker.',
  ].join('\n');

  const dispatchDir = path.join(worktree, '.dispatch');
  fs.mkdirSync(dispatchDir, { recursive: true });
  fs.writeFileSync(path.join(dispatchDir, 'briefing.md'), `${briefing}\n`);
  if (!fs.existsSync(path.join(dispatchDir, 'inbox.md'))) {
    fs.writeFileSync(path.join(dispatchDir, 'inbox.md'), '# Issue comment inbox\n\n');
  }

  slot.owner = 'chat';
  upsertSlot(registry, slot);
  saveRegistry(registry, root);
  writeSlotJson(worktree, {
    ...local,
    ...slot,
    owner: 'chat',
  });

  return {
    issue: slot.issue,
    worktree,
    briefing: path.join(dispatchDir, 'briefing.md'),
    slotJson: slotJsonPath(worktree),
  };
}
