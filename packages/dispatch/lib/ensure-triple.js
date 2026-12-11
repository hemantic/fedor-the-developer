import fs from 'node:fs';
import path from 'node:path';
import {
  appendProductDocsSection,
  clearCarried,
  pushCarry,
  remoteIssueBranch,
  validateCarry,
} from './carry.js';
import { decide } from './decide.js';
import { ensureDispatchLabels, gh, ghJson, setIssueLabels } from './gh.js';
import { LABEL_GO, LABEL_PLAN_REQUIRED, skipsPlan } from './labels.js';
import { withLockAt } from './lock.js';
import { lockPath, maxSlots } from './paths.js';
import {
  markProvisionRunning,
  provisionJobFromSlot,
  recordProvisionResult,
  registerProvisioningSlot,
  runProvision,
  spawnProvision,
} from './provision.js';
import { activeSlotCount, findSlot, loadRegistry, saveRegistry, upsertSlot } from './registry.js';
import { branchName, slugify } from './slug.js';
import { writeSlotJson } from './worktree.js';

/**
 * @typedef {object} TripleOptions
 * @property {string} root
 * @property {number} [issue]
 * @property {string} [title]
 * @property {string} [body]
 * @property {string} [slug]
 * @property {boolean} [plan]
 * @property {boolean} [startAgent]
 * @property {boolean} [detached]
 * @property {string[]} [carry]
 */

/**
 * Create the issue (when needed), register the slot, then set up the worktree.
 * The dev server is not started. `detached` returns as soon as the job is spawned.
 *
 * @param {TripleOptions} opts
 */
export async function ensureTriple(opts) {
  const prepared = await withLockAt(lockPath(opts.root), () => prepareTriple(opts), {
    waitMs: 60_000,
  });
  if (prepared.done) {
    return prepared.result;
  }

  const jobResult = await runProvision(prepared.job);
  return withLockAt(
    lockPath(opts.root),
    () => {
      const registry = loadRegistry(opts.root);
      const slot = findSlot(registry, prepared.result.issue);
      if (!slot) {
        throw new Error(`Slot #${prepared.result.issue} disappeared during provision`);
      }
      recordProvisionResult(registry, slot, jobResult);
      const decision = decide(slot, {
        runStatus: 'unknown',
        runTimedOut: false,
        launchInFlight: false,
        atCapacity: false,
        prClosedWithoutMerge: false,
        worktreeDirty: false,
        ciHoldExpired: false,
        operatorComments: [],
        approved: false,
        retryRequested: false,
        landRequested: false,
        pullRequest: 'none',
        issueClosed: false,
        hasPr: false,
        gate: 'absent',
        conflicting: false,
        worktreeExists: fs.existsSync(slot.worktree),
        provisionStatus: slot.provision?.status || 'error',
        provisionAlive: false,
        provisionAttempts: slot.provision?.attempts || 0,
        provisionBlocked: Boolean(slot.provision?.blocked),
        provisionInfra: Boolean(slot.provision?.infra && slot.provision?.status === 'error'),
        provisionError: slot.provision?.error || '',
        provisionReady: true,
        agentNeedsInput: false,
        resumesUsed: 0,
        maxResumes: 4,
        infraRunError: false,
        infraPaused: false,
      });
      if (!decision.actions.some((action) => action.type === 'cleanup')) {
        slot.phase = decision.phase;
      }
      upsertSlot(registry, slot);
      saveRegistry(registry, opts.root);
      if (fs.existsSync(slot.worktree)) {
        writeSlotJson(slot.worktree, {
          issue: slot.issue,
          branch: slot.branch,
          owner: slot.owner,
          phase: slot.phase,
          fast: slot.fast,
          agentId: slot.agentId,
          runId: slot.runId,
        });
      }
      return {
        ...prepared.result,
        phase: slot.phase,
        agentId: slot.agentId,
        appUrl: null,
        port: null,
      };
    },
    { waitMs: 60_000 },
  );
}

/**
 * @param {number} issue
 * @param {string[]} paths
 */
function carryCommitMessage(issue, paths) {
  const prd = paths.find((p) => /(?:^|\/)prds\/[^/]+\.md$/.test(p));
  if (prd) {
    return `#${issue} Add PRD-${path.basename(prd, '.md')}`;
  }
  return `#${issue} Add product docs`;
}

/**
 * @param {TripleOptions} opts
 */
function prepareTriple(opts) {
  const root = opts.root;
  const startAgent = opts.startAgent !== false;
  ensureDispatchLabels(root);
  const registry = loadRegistry(root);
  let issueNumber = opts.issue ? Number(opts.issue) : null;
  let title = opts.title ?? '';
  let body = opts.body ?? '';
  const planRequested = Boolean(opts.plan);
  let labelNames = [];

  const carryPaths =
    Array.isArray(opts.carry) && opts.carry.length ? validateCarry(root, opts.carry) : [];

  if (issueNumber) {
    const issue = ghJson(
      ['issue', 'view', String(issueNumber), '--json', 'number,title,body,labels'],
      { cwd: root },
    );
    title = title || issue.title;
    body = body || issue.body || title;
    labelNames = (issue.labels || []).map((label) => label.name);
    if (carryPaths.length) {
      const withDocs = appendProductDocsSection(body, carryPaths);
      if (withDocs !== body) {
        body = withDocs;
        gh(['issue', 'edit', String(issueNumber), '--body', body], { cwd: root });
      }
    }
  } else {
    if (!title) {
      throw new Error('ensure-triple requires --title or --issue');
    }
    body = body || title;
    if (carryPaths.length) {
      body = appendProductDocsSection(body, carryPaths);
    }
    const labels = [LABEL_GO];
    if (planRequested) {
      labels.push(LABEL_PLAN_REQUIRED);
    }
    const created = gh(
      [
        'issue',
        'create',
        '--title',
        title,
        '--body',
        body,
        ...labels.flatMap((label) => ['--label', label]),
      ],
      { cwd: root },
    );
    const match = created.match(/\/issues\/(\d+)/);
    if (!match) {
      throw new Error(`Could not parse issue number from: ${created}`);
    }
    issueNumber = Number(match[1]);
    labelNames = labels;
  }

  const slugSource = opts.slug || title;
  const resolvedBranch =
    remoteIssueBranch(root, issueNumber) || branchName(issueNumber, slugify(slugSource));

  if (carryPaths.length) {
    pushCarry(root, {
      branch: resolvedBranch,
      paths: carryPaths,
      message: carryCommitMessage(issueNumber, carryPaths),
    });
    clearCarried(root, carryPaths);
  }

  const fast = skipsPlan(labelNames, planRequested);
  const existing = findSlot(registry, issueNumber);
  if (existing?.worktree && fs.existsSync(existing.worktree)) {
    return {
      done: true,
      result: {
        deferred: false,
        reused: true,
        issue: issueNumber,
        branch: existing.branch,
        worktree: existing.worktree,
        appUrl: existing.appUrl ?? null,
        port: existing.port ?? null,
        agentId: existing.agentId,
        phase: existing.phase,
      },
    };
  }
  if (existing) {
    existing.phase = 'provisioning';
    existing.fast = fast;
    existing.autoAgent = startAgent;
    existing.branch = resolvedBranch;
    existing.provision = {
      ...(existing.provision || {}),
      status: 'queued',
      pid: null,
      nextAttemptAt: null,
    };
    const job = provisionJobFromSlot(existing, { root, title, body, startAgent });
    if (opts.detached) {
      markProvisionRunning(existing, spawnProvision(job));
      saveRegistry(registry, root);
      return {
        done: true,
        result: {
          deferred: false,
          reused: true,
          issue: issueNumber,
          branch: existing.branch,
          worktree: existing.worktree,
          phase: 'provisioning',
          appUrl: null,
          port: null,
        },
      };
    }
    saveRegistry(registry, root);
    return {
      done: false,
      job,
      result: {
        deferred: false,
        reused: true,
        issue: issueNumber,
        branch: existing.branch,
        worktree: existing.worktree,
        phase: 'provisioning',
      },
    };
  }

  if (activeSlotCount(registry) >= maxSlots()) {
    setIssueLabels(issueNumber, [LABEL_GO, ...(fast ? [] : [LABEL_PLAN_REQUIRED])], [], root);
    return {
      done: true,
      result: {
        deferred: true,
        issue: issueNumber,
        branch: resolvedBranch,
        reason: `Active slots at capacity (${maxSlots()}). Issue kept with label go.`,
      },
    };
  }

  const slot = registerProvisioningSlot(registry, {
    root,
    issue: issueNumber,
    title: slugSource,
    branch: resolvedBranch,
    fast,
    autoAgent: startAgent,
  });
  const job = provisionJobFromSlot(slot, { root, title, body, startAgent });
  if (opts.detached) {
    const pid = spawnProvision(job);
    markProvisionRunning(slot, pid);
    upsertSlot(registry, slot);
    saveRegistry(registry, root);
    return {
      done: true,
      result: {
        deferred: false,
        reused: false,
        issue: issueNumber,
        branch: slot.branch,
        worktree: slot.worktree,
        phase: 'provisioning',
        appUrl: null,
        port: null,
      },
    };
  }

  upsertSlot(registry, slot);
  saveRegistry(registry, root);
  return {
    done: false,
    job,
    result: {
      deferred: false,
      reused: false,
      issue: issueNumber,
      branch: slot.branch,
      worktree: slot.worktree,
      phase: 'provisioning',
    },
  };
}
