import { spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { buildInitialPrompt, startAgentRun } from './agent.js';
import { DISPATCH_BOT_MARKER } from './comments.js';
import { commentIssue, setIssueLabels } from './gh.js';
import { LABEL_CLAIMED, LABEL_GO } from './labels.js';
import { noteInfraFailure, provisionFailureOutcome } from './backoff.js';
import { ensureDir, provisionJobPath, provisionResultPath, worktreesBase } from './paths.js';
import { recordChatFromMeta, writeChatsJson } from './chats.js';
import { upsertSlot } from './registry.js';
import { branchName, slugify } from './slug.js';
import { dispatchCliInvocation } from './cli-command.js';
import { addWorktree, setupWorktree, writeSlotJson } from './worktree.js';

const PROVISION_JOB = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '../provision-job.js',
);

/**
 * @typedef {object} ProvisionJob
 * @property {string} root
 * @property {number} issue
 * @property {string} title
 * @property {string} body
 * @property {string} branch
 * @property {string} worktree
 * @property {boolean} fast
 * @property {Record<string, boolean>} steps
 * @property {string|null} [agentId]
 * @property {boolean} [startAgent]
 */

/**
 * @typedef {object} ProvisionResult
 * @property {number} issue
 * @property {boolean} ok
 * @property {boolean} infra
 * @property {string|null} error
 * @property {Record<string, boolean>} stepsDone
 * @property {string|null} [agentId]
 * @property {string|null} [runId]
 */

/**
 * Register the slot before any git or setup side effect.
 *
 * @param {import('./registry.js').Registry} registry
 * @param {{ issue: number, title: string, fast: boolean, root: string, branch?: string, autoAgent?: boolean }} fields
 */
export function registerProvisioningSlot(registry, fields) {
  const branch = fields.branch || branchName(fields.issue, slugify(fields.title));
  /** @type {import('./registry.js').Slot} */
  const slot = {
    issue: fields.issue,
    branch,
    worktree: path.join(worktreesBase(fields.root), branch),
    owner: 'sdk',
    phase: 'provisioning',
    claimedAt: new Date().toISOString(),
    fast: fields.fast,
    lastCommentId: 0,
    lastReviewCommentId: 0,
    resumesUsed: 0,
    autoAgent: fields.autoAgent !== false,
    provision: {
      status: 'queued',
      attempts: 0,
      steps: {},
      nextAttemptAt: null,
      pid: null,
      error: null,
      infra: false,
    },
  };
  upsertSlot(registry, slot);
  return slot;
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {{ root: string, title: string, body: string, startAgent?: boolean }} fields
 */
export function provisionJobFromSlot(slot, fields) {
  return {
    root: fields.root,
    issue: slot.issue,
    title: fields.title,
    body: fields.body || fields.title,
    branch: slot.branch,
    worktree: slot.worktree,
    fast: Boolean(slot.fast),
    steps: { ...(slot.provision?.steps || {}) },
    agentId: slot.primaryAgentId || slot.agentId || null,
    startAgent: fields.startAgent !== false && slot.autoAgent !== false,
  };
}

/**
 * @param {ProvisionJob} job
 * @returns {number}
 */
export function spawnProvision(job) {
  const jobFile = provisionJobPath(job.root, job.issue);
  ensureDir(path.dirname(jobFile));
  fs.writeFileSync(jobFile, `${JSON.stringify(job, null, 2)}\n`);
  const child = spawn(process.execPath, [PROVISION_JOB, '--job', jobFile], {
    detached: true,
    stdio: 'ignore',
    env: process.env,
  });
  child.unref();
  if (!child.pid) {
    throw new Error('Failed to spawn provision job');
  }
  return child.pid;
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {number} pid
 */
export function markProvisionRunning(slot, pid) {
  slot.provision = {
    ...(slot.provision || {}),
    status: 'running',
    pid,
    startedAt: new Date().toISOString(),
    error: null,
    infra: false,
    nextAttemptAt: null,
  };
}

/**
 * @param {ProvisionJob} job
 */
function banner(job) {
  return [
    DISPATCH_BOT_MARKER,
    `### Dispatch slot ready`,
    ``,
    `- **Issue:** #${job.issue}`,
    `- **Branch:** \`${job.branch}\``,
    `- **Worktree:** \`${job.worktree}\``,
    `- **Dev server:** not started. From the fedor checkout run \`${dispatchCliInvocation()} dev ${job.issue}\` when you want to look.`,
    ``,
    `Open the worktree in Cursor to review or take over (\`cli.js handoff\` stops the SDK agent).`,
    job.fast
      ? `Implementation started without a planning pause.`
      : `Label \`plan-required\`: a plan will be posted on this issue; approve with \`/approve\` or label \`approved\`.`,
  ].join('\n');
}

/**
 * Idempotent setup. Safe to run again after a partial failure.
 * Writes a result file for the next tick and returns the same object.
 *
 * @param {ProvisionJob} job
 */
export async function runProvision(job) {
  const steps = { ...(job.steps || {}) };
  const result = {
    issue: job.issue,
    ok: false,
    infra: false,
    error: null,
    stepsDone: steps,
    agentId: null,
    runId: null,
  };
  try {
    if (!steps.worktree) {
      addWorktree(job.root, job.branch, job.worktree);
      steps.worktree = true;
    }
    if (!steps.setup) {
      setupWorktree(job.worktree);
      steps.setup = true;
    }
    if (!steps.labels) {
      setIssueLabels(job.issue, [LABEL_CLAIMED], [LABEL_GO], job.root);
      steps.labels = true;
    }
    if (!steps.banner) {
      commentIssue(job.issue, banner(job), job.root);
      steps.banner = true;
    }
    if (job.startAgent !== false) {
      const prompt = buildInitialPrompt({
        worktree: job.worktree,
        issue: job.issue,
        title: job.title,
        body: job.body,
        fast: job.fast,
      });
      const started = await startAgentRun({
        worktree: job.worktree,
        prompt,
        agentId: job.agentId || undefined,
        promptKind: job.fast ? 'implement' : 'plan',
        stage: job.fast ? 'implement' : 'plan',
        issue: job.issue,
      });
      result.agentId = started.agentId;
      result.runId = started.runId;
    }
    result.ok = true;
  } catch (err) {
    result.ok = false;
    result.error = err.message || String(err);
    result.infra =
      /CURSOR_API_KEY|Timed out waiting for (?:SDK|agent)|ECONN|ENOTFOUND|EAI_AGAIN|fetch failed|network|server_unreachable|bb server|bb binary not found|adapters\.agent\.bb\.provider|claude binary not found|Not logged in|Invalid API key|credit balance/i.test(
        result.error,
      );
  }
  writeProvisionResult(job.root, result);
  if (fs.existsSync(job.worktree)) {
    writeSlotJson(job.worktree, {
      issue: job.issue,
      branch: job.branch,
      owner: 'sdk',
      phase: 'provisioning',
      fast: job.fast,
      agentId: result.agentId,
      runId: result.runId,
    });
  }
  return result;
}

/**
 * @param {string} root
 * @param {ProvisionResult} result
 */
export function writeProvisionResult(root, result) {
  const file = provisionResultPath(root, result.issue);
  ensureDir(path.dirname(file));
  const tmp = `${file}.tmp-${process.pid}`;
  fs.writeFileSync(tmp, `${JSON.stringify(result, null, 2)}\n`);
  fs.renameSync(tmp, file);
}

/**
 * Fold a finished provision job into the slot. Infrastructure failures pause
 * the dispatcher; other failures use the claim backoff and then block.
 *
 * @param {import('./registry.js').Registry} registry
 * @param {import('./registry.js').Slot} slot
 * @param {ProvisionResult} result
 */
export function recordProvisionResult(registry, slot, result) {
  slot.provision = {
    ...(slot.provision || {}),
    status: result.ok ? 'ok' : 'error',
    error: result.error || null,
    infra: Boolean(result.infra),
    steps: result.stepsDone || slot.provision?.steps || {},
    pid: null,
  };
  if (result.agentId) {
    recordChatFromMeta(slot, {
      agentId: result.agentId,
      kind: slot.fast ? 'implement' : 'plan',
    });
    slot.runId = result.runId;
    slot.launch = undefined;
    if (slot.worktree) {
      writeChatsJson(slot.worktree, slot);
    }
  }
  if (result.ok) {
    slot.provision.attempts = 0;
    slot.provision.nextAttemptAt = null;
    slot.provision.blocked = false;
    registry.infra = { consecutiveStartFailures: 0, pausedUntil: null };
    return;
  }
  if (result.infra) {
    registry.infra = noteInfraFailure(registry.infra);
    slot.provision.nextAttemptAt = new Date(Date.now() + 2 * 60 * 1000).toISOString();
    slot.provision.blocked = false;
    return;
  }
  const outcome = provisionFailureOutcome(slot.provision.attempts || 0);
  slot.provision.attempts = outcome.failures;
  slot.provision.blocked = outcome.blocked;
  slot.provision.nextAttemptAt = outcome.delayMs
    ? new Date(Date.now() + outcome.delayMs).toISOString()
    : null;
}

/**
 * @param {string} root
 * @param {number} issue
 */
export function readProvisionResult(root, issue) {
  const file = provisionResultPath(root, issue);
  if (!fs.existsSync(file)) {
    return null;
  }
  try {
    const result = JSON.parse(fs.readFileSync(file, 'utf8'));
    fs.unlinkSync(file);
    return result;
  } catch {
    return null;
  }
}
