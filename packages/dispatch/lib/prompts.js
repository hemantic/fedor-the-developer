import fs from 'node:fs';
import path from 'node:path';
import { defaultsDir, getFedorConfig, skillRoot } from '@fedor/core';
import { ciGate, modelId, reviewModelId } from './paths.js';
import { DISPATCH_AGENT_MARKER, DISPATCH_NEEDS_INPUT_MARKER } from './comments.js';

/**
 * @param {string} root
 * @returns {string[]}
 */
export function resolveAgentsGuidance(root) {
  const cfg = getFedorConfig(root);
  const lines = [];
  let found = false;
  for (const rel of cfg.prompts.agentsFiles) {
    const file = path.join(root, rel);
    if (fs.existsSync(file)) {
      found = true;
      lines.push(`Read and follow ${rel}.`);
    }
  }
  for (const rel of cfg.prompts.extraIncludes) {
    const file = path.join(root, rel);
    if (fs.existsSync(file)) {
      found = true;
      lines.push(`Also follow ${rel}.`);
    }
  }
  if (!found && cfg.prompts.useBaseWhenMissing) {
    const base = path.join(defaultsDir(), 'prompts', 'base-agents.md');
    if (fs.existsSync(base)) {
      lines.push('No repo AGENTS.md found — follow these base rules:');
      lines.push(fs.readFileSync(base, 'utf8').trim());
    }
  }
  return lines;
}

/**
 * @param {string} [root]
 */
export function ciGateLabel(root) {
  const gate = ciGate(root);
  return gate.statusContext || `${gate.workflowName} / ${gate.checkName}`;
}

/**
 * @param {string} [root]
 */
export function selfReviewLine(root) {
  const skill = path.join(skillRoot(), 'skills', 'review-changes', 'SKILL.md');
  const skillHint = fs.existsSync(skill)
    ? `skills/review-changes/SKILL.md (section 5)`
    : `review-changes skill (autonomous mode)`;
  return [
    `Before ci-gate, self-review with review-changes in autonomous mode (${skillHint}): triage every finding, fix what it marks Fix, then post one separate GitHub issue comment with the findings table and the reviewer model. No fix plan in that comment.`,
    `You run on ${modelId(root)}; launch every review track subagent with model "${reviewModelId(root)}". Name that model in the review comment.`,
  ].join(' ');
}

export function agentFooter() {
  return [
    `If you comment on the issue, the first line must be ${DISPATCH_AGENT_MARKER}`,
    `If you are blocked on a question only the operator can answer, post one issue comment whose first line is ${DISPATCH_NEEDS_INPUT_MARKER}, write the question, and stop. Do not guess past a missing product decision.`,
  ];
}

/**
 * @param {number} [issue]
 */
export function syncBeforeWorkLines(issue) {
  const lines = [
    'Before any other work, update this worktree. Do not start the task until both updates finish:',
    '- `git fetch origin`. If `origin/<current-branch>` exists, merge it (`git merge origin/<current-branch>`). Keep uncommitted changes: if the tree is dirty, stash including untracked files, merge, then restore the stash.',
    "- Then merge `origin/main` into this branch. Keep this branch's intent and take upstream changes that do not contradict it.",
    '- If a merge conflict is ambiguous, post one needs-input comment and stop.',
  ];
  if (issue) {
    lines.splice(3, 0, `- Commit subjects, including a merge commit, start with "#${issue} ".`);
  }
  return lines;
}

/**
 * @param {string} root
 */
export function ciGateInstruction(root) {
  return `follow the ci-gate skill: format, commit, push, open/update PR, wait for green ${ciGateLabel(root)}`;
}
