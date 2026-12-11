import fs from 'node:fs';
import path from 'node:path';
import { remoteIssueBranch } from './carry.js';
import { ghJson } from './gh.js';
import { skipsPlan } from './labels.js';
import { worktreesBase } from './paths.js';
import { findSlot, upsertSlot } from './registry.js';
import { branchName, slugify } from './slug.js';
import { readSlotJson } from './worktree.js';

const RELEVANT = new Set([
  'go',
  '1. claimed',
  '2. plan',
  '3. review',
  'needs-input',
  'blocked',
  'plan-required',
  'approved',
]);

/**
 * A numbered worktree on disk, with whatever the dispatcher knows about it.
 *
 * @typedef {object} ReconcileWorktree
 * @property {number} issue
 * @property {string} branch
 * @property {string} path
 * @property {Record<string, any> | null} [slotJson]
 * @property {boolean} [issueOpen]
 * @property {string[]} [labels]
 * @property {string} [title]
 */

/**
 * @typedef {object} ReconcileIssue
 * @property {number} number
 * @property {string} title
 * @property {string[]} labels
 */

/**
 * @param {{ slots: { issue: number, phase?: string, worktreeExists?: boolean, provision?: { status?: string } }[], worktrees: ReconcileWorktree[], claimedIssues?: ReconcileIssue[] }} input
 */
export function planReconcile(input) {
  const actions = [];
  const seen = new Set((input.slots || []).map((slot) => slot.issue));
  for (const worktree of input.worktrees || []) {
    if (seen.has(worktree.issue)) {
      continue;
    }
    if (worktree.slotJson?.issue) {
      actions.push({
        type: 'adopt-slot',
        slot: worktree.slotJson,
        path: worktree.path,
        branch: worktree.branch,
      });
      seen.add(worktree.issue);
      continue;
    }
    const labels = worktree.labels || [];
    if (worktree.issueOpen && labels.some((label) => RELEVANT.has(label))) {
      actions.push({
        type: 'adopt-orphan',
        issue: worktree.issue,
        branch: worktree.branch,
        path: worktree.path,
        fast: skipsPlan(labels),
        title: worktree.title || worktree.branch,
      });
      seen.add(worktree.issue);
    }
  }
  for (const slot of input.slots || []) {
    if (
      slot.worktreeExists === false &&
      slot.phase !== 'cleanup' &&
      slot.provision?.status !== 'running'
    ) {
      actions.push({ type: 'reprovision', issue: slot.issue });
    }
  }
  for (const issue of input.claimedIssues || []) {
    if (!seen.has(issue.number)) {
      actions.push({
        type: 'adopt-claimed',
        issue: issue.number,
        title: issue.title,
        fast: skipsPlan(issue.labels || []),
      });
      seen.add(issue.number);
    }
  }
  return actions;
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {ReconcileIssue[]} claimedIssues issues still labelled claimed, from the tick read
 */
export function collectReconcileInput(root, registry, claimedIssues) {
  const base = worktreesBase(root);
  const worktrees = [];
  if (fs.existsSync(base)) {
    for (const name of fs.readdirSync(base)) {
      const match = name.match(/^(\d+)-/);
      if (!match) {
        continue;
      }
      const issue = Number(match[1]);
      const worktreePath = path.join(base, name);
      if (!fs.statSync(worktreePath).isDirectory()) {
        continue;
      }
      const slotJson = readSlotJson(worktreePath);
      let issueOpen = false;
      let labels = [];
      let title = name;
      if (!slotJson && !findSlot(registry, issue)) {
        try {
          const view = ghJson(['issue', 'view', String(issue), '--json', 'state,title,labels'], {
            cwd: root,
          });
          issueOpen = view?.state === 'OPEN';
          labels = (view?.labels || []).map((label) => label.name);
          title = view?.title || name;
        } catch {
          issueOpen = false;
        }
      }
      worktrees.push({
        issue,
        branch: name,
        path: worktreePath,
        slotJson: slotJson
          ? { ...slotJson, worktree: worktreePath, branch: slotJson.branch || name }
          : null,
        issueOpen,
        labels,
        title,
      });
    }
  }

  return {
    slots: registry.slots.map((slot) => ({
      ...slot,
      worktreeExists: slot.worktree ? fs.existsSync(slot.worktree) : false,
    })),
    worktrees,
    claimedIssues: claimedIssues || [],
  };
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {ReturnType<typeof planReconcile>} actions
 */
export function applyReconcile(root, registry, actions) {
  for (const action of actions) {
    if (action.type === 'adopt-slot') {
      const slot = {
        ...action.slot,
        worktree: action.path,
        branch: action.branch,
        owner: action.slot.owner || 'sdk',
        phase: action.slot.phase || 'implement',
      };
      upsertSlot(registry, /** @type {import('./registry.js').Slot} */ (slot));
      continue;
    }
    if (action.type === 'adopt-orphan') {
      upsertSlot(registry, {
        issue: action.issue,
        branch: action.branch,
        worktree: action.path,
        owner: 'sdk',
        phase: 'provisioning',
        fast: action.fast,
        claimedAt: new Date().toISOString(),
        lastCommentId: 0,
        lastReviewCommentId: 0,
        resumesUsed: 0,
        autoAgent: true,
        provision: {
          status: 'queued',
          attempts: 0,
          steps: { worktree: true },
          nextAttemptAt: null,
          pid: null,
        },
      });
      continue;
    }
    if (action.type === 'reprovision') {
      const slot = findSlot(registry, action.issue);
      if (!slot || slot.provision?.status === 'running') {
        continue;
      }
      slot.phase = 'provisioning';
      slot.provision = {
        ...(slot.provision || {}),
        status: 'queued',
        pid: null,
        nextAttemptAt: null,
      };
      continue;
    }
    if (action.type === 'adopt-claimed') {
      const branch =
        remoteIssueBranch(root, action.issue) ||
        branchName(action.issue, slugify(action.title || 'task'));
      upsertSlot(registry, {
        issue: action.issue,
        branch,
        worktree: path.join(worktreesBase(root), branch),
        owner: 'sdk',
        phase: 'provisioning',
        fast: action.fast,
        claimedAt: new Date().toISOString(),
        lastCommentId: 0,
        lastReviewCommentId: 0,
        resumesUsed: 0,
        autoAgent: true,
        provision: { status: 'queued', attempts: 0, steps: {}, nextAttemptAt: null, pid: null },
      });
    }
  }
}
