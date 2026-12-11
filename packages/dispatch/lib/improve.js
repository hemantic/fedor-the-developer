import { skillRoot } from '@fedor/core';
import { inspectRunMeta, spawnAgentRun } from './agent.js';
import { dispatchCliInvocation } from './cli-command.js';
import { gh } from './gh.js';
import {
  analyzeDispatchImprove,
  DEFAULT_PRIORITIES,
  improveOwner,
  normalizePriorities,
} from './improve-analyze.js';
import { notifyOperator } from './notify.js';
import {
  ensureDir,
  improveBriefPath,
  improveDir,
  improveGoalsPath,
  improveIntervalMs,
  improveLastPath,
  improveLaunchesPath,
  improveOutcomePath,
  improvePromptPath,
  improveRunMetaPath,
  modelId,
} from './paths.js';
import {
  safeAppendFile,
  safeExists,
  safeReadFile,
  safeRename,
  safeUnlink,
  safeWriteFileAtomic,
} from './safe-fs.js';

/**
 * @typedef {object} ImproveGoals
 * @property {import('./improve-analyze.js').ImprovePriority[]} priorities
 * @property {number} [windowDays]
 * @property {string} [notes]
 */

/**
 * @param {string} root
 * @returns {ImproveGoals}
 */
export function loadImproveGoals(root) {
  ensureDir(improveDir(root));
  const file = improveGoalsPath(root);
  if (!safeExists(root, file)) {
    const defaults = defaultGoals();
    writeImproveGoals(root, defaults);
    return defaults;
  }
  try {
    const raw = JSON.parse(safeReadFile(root, file, 'utf8'));
    return {
      priorities: normalizePriorities(raw?.priorities),
      windowDays:
        Number.isFinite(Number(raw?.windowDays)) && Number(raw.windowDays) > 0
          ? Number(raw.windowDays)
          : 7,
      notes: typeof raw?.notes === 'string' ? raw.notes : '',
    };
  } catch {
    return defaultGoals();
  }
}

/**
 * @param {string} root
 * @param {ImproveGoals} goals
 */
export function writeImproveGoals(root, goals) {
  ensureDir(improveDir(root));
  const payload = {
    priorities: normalizePriorities(goals.priorities),
    windowDays:
      Number.isFinite(Number(goals.windowDays)) && Number(goals.windowDays) > 0
        ? Number(goals.windowDays)
        : 7,
    notes: typeof goals.notes === 'string' ? goals.notes : '',
  };
  safeWriteFileAtomic(root, improveGoalsPath(root), `${JSON.stringify(payload, null, 2)}\n`);
  return payload;
}

function defaultGoals() {
  return {
    priorities: [...DEFAULT_PRIORITIES],
    windowDays: 7,
    notes: '',
  };
}

/**
 * @param {string} root
 */
export function loadImproveLast(root) {
  const file = improveLastPath(root);
  if (!safeExists(root, file)) {
    return null;
  }
  try {
    return JSON.parse(safeReadFile(root, file, 'utf8'));
  } catch {
    return null;
  }
}

/**
 * @param {string} root
 * @param {Record<string, unknown>} row
 */
function appendImproveLaunch(root, row) {
  ensureDir(improveDir(root));
  safeAppendFile(
    root,
    improveLaunchesPath(root),
    `${JSON.stringify({ at: new Date().toISOString(), ...row })}\n`,
  );
}

/**
 * @param {ReturnType<typeof analyzeDispatchImprove>} analysis
 * @param {ImproveGoals} goals
 */
export function writeImproveBrief(root, analysis, goals) {
  ensureDir(improveDir(root));
  const payload = {
    at: analysis.at,
    goals,
    windowDays: analysis.windowDays,
    priorities: analysis.priorities,
    stats: analysis.stats,
    candidates: analysis.candidates,
    bottleneck: analysis.bottleneck,
  };
  safeWriteFileAtomic(root, improveBriefPath(root), `${JSON.stringify(payload, null, 2)}\n`);
  return payload;
}

/**
 * @param {string} root Project checkout whose metrics this run reads.
 * @param {ImproveGoals} goals
 * @param {ReturnType<typeof analyzeDispatchImprove>} analysis
 * @param {{ owner: import('./improve-analyze.js').ImproveOwner, destination: string, candidate: { id: string, title: string } }} target
 */
export function buildImprovePrompt(root, goals, analysis, target) {
  const briefAbs = improveBriefPath(root);
  const outcomeAbs = improveOutcomePath(root);
  const priorityLines = goals.priorities.map((p, i) => `${i + 1}. ${p}`).join('\n');
  const candidateLines = (analysis.candidates || [])
    .map(
      (c, i) =>
        `${i + 1}. [${c.owner}] [${c.priority}] ${c.id} — ${c.title} (score=${c.score.toFixed(3)})\n   - ${c.evidence.join('\n   - ')}`,
    )
    .join('\n');
  const harness = target.owner === 'harness';
  return [
    harness
      ? 'You are the dispatch self-improve agent in the Fedor dispatcher checkout.'
      : 'You are the dispatch self-improve agent in the target project checkout.',
    `Fix one bottleneck (${target.candidate.id}: ${target.candidate.title}) and open one pull request in this checkout.`,
    'Do not merge. Do not add the `go` label.',
    '',
    'Hard rules:',
    `- This run's owner is \`${target.owner}\`. Work only in ${target.destination}.`,
    harness
      ? '- Edit the dispatcher (this Fedor repo). Do not edit the target project checkout.'
      : "- Edit this project's process only: AGENTS.md, project skills, and project commands. Do not edit the Fedor checkout and do not change product behavior beyond that process.",
    '- Read metrics only from the brief below. Do not copy run history, metrics, or heal logs into this repo or into any other project.',
    `- Branch from the default branch. Name it \`improve/${target.candidate.id}\`.`,
    `- Push the branch and run \`gh pr create\`. The PR body must contain a line \`Bottleneck id: ${target.candidate.id}\`.`,
    '- `manual_nudge_rate` follow-up share is gated on the rolling window (`follow_up_in_window`), not `follow_up_lifetime`. Lifetime figures are context only. Default windowDays is 7.',
    '- Operator priorities (highest first):',
    priorityLines || '- (defaults)',
    goals.notes ? `- Operator notes: ${goals.notes}` : '- Operator notes: (none)',
    '- If you cannot make a safe change, write outcome status `no_change` or `blocked` and do not open a pull request.',
    '',
    `Project metrics root (do not relocate): ${root}`,
    `Read the brief at: ${briefAbs}`,
    `Also useful: ${dispatchCliInvocation()} summary, health --json.`,
    '',
    'Ranked candidates from the deterministic analyzer (fix only the chosen id):',
    candidateLines || '- (none — consider no_change)',
    '',
    `When finished, write ${outcomeAbs} with:`,
    '{',
    '  "status": "done"|"no_change"|"needs_input"|"blocked",',
    '  "bottleneckId": "<id or null>",',
    `  "owner": "${target.owner}",`,
    '  "pr": <number|null>,',
    '  "summary": "<one paragraph>",',
    '  "at": "<ISO>"',
    '}',
    'Put the pull request number in `pr`. Leave `pr` null when you open none.',
  ].join('\n');
}

/**
 * @param {string} root
 * @param {{
 *   force?: boolean,
 *   dryRun?: boolean,
 *   now?: Date,
 *   spawn?: typeof spawnAgentRun,
 *   fedorRoot?: string,
 *   findOpen?: (repoDir: string, bottleneckId: string) => number | null,
 * }} [opts]
 */
export function runImprove(root, opts = {}) {
  ensureDir(improveDir(root));
  const now = opts.now || new Date();
  const goals = loadImproveGoals(root);
  const last = loadImproveLast(root);
  const interval = improveIntervalMs();
  const lastAt = Date.parse(String(last?.at || '')) || 0;
  if (!opts.force && lastAt && now.getTime() - lastAt < interval) {
    return {
      started: false,
      skipped: 'interval',
      nextEligibleAt: new Date(lastAt + interval).toISOString(),
      last,
    };
  }

  const metaFile = improveRunMetaPath(root);
  const existing = readRunMeta(root, metaFile);
  const inspected = inspectRunMeta(existing, now.getTime());
  if (inspected.status === 'running' && !opts.force) {
    return { started: false, skipped: 'improve_running', last };
  }

  const analysis = analyzeDispatchImprove(root, {
    windowDays: goals.windowDays,
    now,
    priorities: goals.priorities,
  });
  writeImproveBrief(root, analysis, goals);

  if (opts.dryRun) {
    appendImproveLaunch(root, {
      kind: 'analyze',
      result: 'dry_run',
      bottleneck: analysis.bottleneck?.id || null,
    });
    return { started: false, skipped: 'dry_run', analysis, goals };
  }

  if (!analysis.bottleneck) {
    const row = {
      at: now.toISOString(),
      status: 'no_change',
      bottleneckId: null,
      issue: null,
      summary: 'No material bottleneck in the current window.',
    };
    safeWriteFileAtomic(root, improveLastPath(root), `${JSON.stringify(row, null, 2)}\n`);
    appendImproveLaunch(root, { kind: 'analyze', result: 'no_change' });
    return { started: false, skipped: 'no_bottleneck', analysis, goals };
  }

  const fedorRoot = opts.fedorRoot || skillRoot();
  const findOpen = opts.findOpen || findOpenImproveChange;
  /** @type {{ id: string, owner: import('./improve-analyze.js').ImproveOwner, title: string } | null} */
  let chosen = null;
  /** @type {string | null} */
  let destination = null;
  /** @type {{ id: string, pr: number } | null} */
  let covered = null;
  for (const candidate of analysis.candidates) {
    const owner = candidate.owner || improveOwner(candidate.id);
    const repoDir = owner === 'harness' ? fedorRoot : root;
    const open = opts.force ? null : findOpen(repoDir, candidate.id);
    if (open) {
      covered = covered || { id: candidate.id, pr: open };
      continue;
    }
    chosen = { id: candidate.id, owner, title: candidate.title };
    destination = repoDir;
    break;
  }
  if (!chosen || !destination) {
    const row = {
      at: now.toISOString(),
      status: 'no_change',
      bottleneckId: covered?.id || analysis.bottleneck.id,
      pr: covered?.pr || null,
      summary: covered
        ? `Open pull request #${covered.pr} already covers ${covered.id}.`
        : 'No uncovered bottleneck in the current window.',
    };
    safeWriteFileAtomic(root, improveLastPath(root), `${JSON.stringify(row, null, 2)}\n`);
    appendImproveLaunch(root, {
      kind: 'analyze',
      result: covered ? 'duplicate' : 'no_change',
      bottleneck: covered?.id || null,
      pr: covered?.pr || null,
    });
    return {
      started: false,
      skipped: covered ? 'duplicate_open_pr' : 'no_bottleneck',
      pr: covered?.pr || null,
      analysis,
      goals,
    };
  }

  const outcome = improveOutcomePath(root);
  if (safeExists(root, outcome)) {
    safeUnlink(root, outcome);
  }

  const prompt = buildImprovePrompt(root, goals, analysis, {
    owner: chosen.owner,
    destination,
    candidate: chosen,
  });
  safeWriteFileAtomic(root, improvePromptPath(root), `${prompt}\n`);
  const spawn = opts.spawn || spawnAgentRun;
  const launched = spawn({
    worktree: destination,
    prompt,
    model: modelId(),
    promptKind: 'improve',
    stage: 'improve',
    promptFile: improvePromptPath(root),
    metaFile,
    clearSlotOutcome: false,
  });
  appendImproveLaunch(root, {
    kind: 'agent',
    result: 'spawned',
    pid: launched.pid,
    bottleneck: chosen.id,
    owner: chosen.owner,
    destination,
  });
  safeWriteFileAtomic(
    root,
    improveLastPath(root),
    `${JSON.stringify(
      {
        at: now.toISOString(),
        status: 'running',
        bottleneckId: chosen.id,
        owner: chosen.owner,
        pr: null,
        summary: 'Improve agent spawned',
      },
      null,
      2,
    )}\n`,
  );
  return { started: true, pid: launched.pid, owner: chosen.owner, destination, analysis, goals };
}

/**
 * Open pull request in `repoDir` whose title or body names this bottleneck.
 * History stays in the project that produced the metrics; this only looks at
 * the destination repo's open PRs.
 *
 * @param {string} repoDir
 * @param {string} bottleneckId
 * @returns {number|null}
 */
function findOpenImproveChange(repoDir, bottleneckId) {
  try {
    const raw = gh(
      ['pr', 'list', '--state', 'open', '--limit', '30', '--json', 'number,title,body'],
      { cwd: repoDir },
    );
    const rows = JSON.parse(raw || '[]');
    if (!Array.isArray(rows)) {
      return null;
    }
    const needle = `bottleneck id: ${bottleneckId}`.toLowerCase();
    const needle2 = `\`${bottleneckId}\``;
    for (const row of rows) {
      const text = `${row.title || ''}\n${row.body || ''}`.toLowerCase();
      if (text.includes(needle) || text.includes(needle2.toLowerCase())) {
        return Number(row.number) || null;
      }
    }
    return null;
  } catch {
    return null;
  }
}

/**
 * Consume improve/outcome.json after the SDK agent finishes (called from the
 * daemon tick path, same pattern as heal).
 *
 * @param {string} root
 */
export function consumeImproveOutcome(root) {
  const file = improveOutcomePath(root);
  if (!safeExists(root, file)) {
    return null;
  }
  try {
    const raw = JSON.parse(safeReadFile(root, file, 'utf8'));
    if (!raw || typeof raw !== 'object') {
      return null;
    }
    const status = String(raw.status || '');
    if (!['done', 'no_change', 'needs_input', 'blocked'].includes(status)) {
      return null;
    }

    const pr =
      typeof raw.pr === 'number' ? raw.pr : Number.parseInt(String(raw.pr || ''), 10) || null;
    const owner = raw.owner === 'project' || raw.owner === 'harness' ? raw.owner : null;

    const summary = typeof raw.summary === 'string' ? raw.summary : status;
    const last = {
      at: typeof raw.at === 'string' ? raw.at : new Date().toISOString(),
      status,
      bottleneckId: raw.bottleneckId ?? null,
      owner,
      pr,
      summary,
    };
    safeWriteFileAtomic(root, improveLastPath(root), `${JSON.stringify(last, null, 2)}\n`);
    appendImproveLaunch(root, {
      kind: 'agent',
      result: status,
      pr,
      owner,
      bottleneck: raw.bottleneckId || null,
      summary,
    });
    if (status === 'done' && pr) {
      notifyOperator(root, `Dispatch improve opened PR #${pr}: ${summary}`);
    } else if (status === 'needs_input' || status === 'blocked') {
      notifyOperator(root, `Dispatch improve ${status}: ${summary}`);
    }
    safeRename(root, file, `${file}.consumed-${Date.now()}`);
    return last;
  } catch {
    return null;
  }
}

/**
 * @param {string} root
 * @param {string} file
 */
function readRunMeta(root, file) {
  if (!safeExists(root, file)) {
    return null;
  }
  try {
    return JSON.parse(safeReadFile(root, file, 'utf8'));
  } catch {
    return null;
  }
}

/**
 * @param {string} root
 */
export function improveStatus(root) {
  return {
    goals: loadImproveGoals(root),
    last: loadImproveLast(root),
    intervalMs: improveIntervalMs(),
    briefExists: safeExists(root, improveBriefPath(root)),
  };
}
