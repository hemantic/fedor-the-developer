import { inspectRunMeta, spawnAgentRun } from './agent.js';
import { dispatchCliInvocation } from './cli-command.js';
import { ensureDispatchLabels, gh } from './gh.js';
import { LABEL_DISPATCH_IMPROVE } from './labels.js';
import {
  analyzeDispatchImprove,
  DEFAULT_PRIORITIES,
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
 * @param {string} root
 * @param {ImproveGoals} goals
 * @param {ReturnType<typeof analyzeDispatchImprove>} analysis
 */
export function buildImprovePrompt(root, goals, analysis) {
  const briefAbs = improveBriefPath(root);
  const outcomeAbs = improveOutcomePath(root);
  const priorityLines = goals.priorities.map((p, i) => `${i + 1}. ${p}`).join('\n');
  const candidateLines = (analysis.candidates || [])
    .map(
      (c, i) =>
        `${i + 1}. [${c.priority}] ${c.id} — ${c.title} (score=${c.score.toFixed(3)})\n   - ${c.evidence.join('\n   - ')}`,
    )
    .join('\n');
  return [
    'You are the dispatch self-improve agent for the target checkout.',
    'Once per day you diagnose the biggest dispatch bottleneck and open ONE GitHub issue.',
    'You do not implement the fix. You do not add the `go` label. You do not merge.',
    '',
    'Hard rules:',
    '- Work only from the improve brief and local dispatch metrics/logs.',
    '- Prefer the highest-priority bottleneck still present in the ranked candidates.',
    '- `manual_nudge_rate` follow-up share is gated on the rolling window (`follow_up_in_window`), not `follow_up_lifetime`. Lifetime figures are context only. Default windowDays is 7.',
    '- Operator priorities (highest first):',
    priorityLines || '- (defaults)',
    goals.notes ? `- Operator notes: ${goals.notes}` : '- Operator notes: (none)',
    '- Create exactly one GitHub issue with label `dispatch-improve` only (never `go`).',
    '- Issue body must include: bottleneck id, evidence bullets, proposed change, success metrics, risks.',
    '- Do not edit application product code. Dispatch script edits are out of scope for this run.',
    '- If there is no material bottleneck, write outcome status `no_change` and create no issue.',
    '- If an open `dispatch-improve` issue already covers the same bottleneck id, write `no_change` and reference it.',
    '',
    `Read the brief at: ${briefAbs}`,
    `Also useful: ${dispatchCliInvocation()} summary, health --json; heal launches under .dispatch/heal/.`,
    '',
    'Ranked candidates from the deterministic analyzer:',
    candidateLines || '- (none — consider no_change)',
    '',
    `When finished, write ${outcomeAbs} with:`,
    '{',
    '  "status": "done"|"no_change"|"needs_input"|"blocked",',
    '  "bottleneckId": "<id or null>",',
    '  "issue": <number|null>,',
    '  "title": "<issue title if created>",',
    '  "summary": "<one paragraph>",',
    '  "at": "<ISO>"',
    '}',
    'If you create the issue with gh, put its number in `issue`.',
  ].join('\n');
}

/**
 * @param {string} root
 * @param {{ force?: boolean, dryRun?: boolean, now?: Date, spawn?: typeof spawnAgentRun }} [opts]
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

  ensureDispatchLabels(root);

  // Skip spawning when an open improve issue already targets this bottleneck.
  const open = findOpenImproveIssue(root, analysis.bottleneck.id);
  if (open && !opts.force) {
    const row = {
      at: now.toISOString(),
      status: 'no_change',
      bottleneckId: analysis.bottleneck.id,
      issue: open,
      summary: `Open dispatch-improve issue #${open} already covers ${analysis.bottleneck.id}.`,
    };
    safeWriteFileAtomic(root, improveLastPath(root), `${JSON.stringify(row, null, 2)}\n`);
    appendImproveLaunch(root, { kind: 'analyze', result: 'duplicate', issue: open });
    return { started: false, skipped: 'duplicate_open_issue', issue: open, analysis, goals };
  }

  const outcome = improveOutcomePath(root);
  if (safeExists(root, outcome)) {
    safeUnlink(root, outcome);
  }

  const prompt = buildImprovePrompt(root, goals, analysis);
  safeWriteFileAtomic(root, improvePromptPath(root), `${prompt}\n`);
  const spawn = opts.spawn || spawnAgentRun;
  const launched = spawn({
    worktree: root,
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
    bottleneck: analysis.bottleneck.id,
  });
  safeWriteFileAtomic(
    root,
    improveLastPath(root),
    `${JSON.stringify(
      {
        at: now.toISOString(),
        status: 'running',
        bottleneckId: analysis.bottleneck.id,
        issue: null,
        summary: 'Improve agent spawned',
      },
      null,
      2,
    )}\n`,
  );
  return { started: true, pid: launched.pid, analysis, goals };
}

/**
 * @param {string} root
 * @param {string} bottleneckId
 * @returns {number|null}
 */
function findOpenImproveIssue(root, bottleneckId) {
  try {
    const raw = gh(
      [
        'issue',
        'list',
        '--label',
        LABEL_DISPATCH_IMPROVE,
        '--state',
        'open',
        '--limit',
        '20',
        '--json',
        'number,title,body',
      ],
      { cwd: root },
    );
    const rows = JSON.parse(raw || '[]');
    if (!Array.isArray(rows)) {
      return null;
    }
    const needle = `bottleneck id: ${bottleneckId}`.toLowerCase();
    const needle2 = `\`${bottleneckId}\``;
    for (const row of rows) {
      const text = `${row.title || ''}\n${row.body || ''}`.toLowerCase();
      if (
        text.includes(needle) ||
        text.includes(needle2.toLowerCase()) ||
        text.includes(bottleneckId)
      ) {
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

    let issue =
      typeof raw.issue === 'number'
        ? raw.issue
        : Number.parseInt(String(raw.issue || ''), 10) || null;
    if (status === 'done' && !issue && raw.title && raw.body) {
      issue = createImproveIssue(root, {
        title: String(raw.title),
        body: String(raw.body),
        bottleneckId: raw.bottleneckId ? String(raw.bottleneckId) : null,
      });
    }

    const summary = typeof raw.summary === 'string' ? raw.summary : status;
    const last = {
      at: typeof raw.at === 'string' ? raw.at : new Date().toISOString(),
      status,
      bottleneckId: raw.bottleneckId ?? null,
      issue,
      summary,
    };
    safeWriteFileAtomic(root, improveLastPath(root), `${JSON.stringify(last, null, 2)}\n`);
    appendImproveLaunch(root, {
      kind: 'agent',
      result: status,
      issue,
      bottleneck: raw.bottleneckId || null,
      summary,
    });
    if (status === 'done' && issue) {
      notifyOperator(root, `Dispatch improve proposed #${issue}: ${summary}`);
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
 * @param {{ title: string, body: string, bottleneckId?: string|null }} proposal
 * @returns {number|null}
 */
export function createImproveIssue(root, proposal) {
  ensureDispatchLabels(root);
  const body = [
    proposal.body.trim(),
    '',
    '---',
    `Bottleneck id: \`${proposal.bottleneckId || 'unspecified'}\``,
    '',
    '_Opened by the dispatch self-improve agent. Review, then add `go` if it should be claimed._',
  ].join('\n');
  const out = gh(
    [
      'issue',
      'create',
      '--title',
      proposal.title.slice(0, 200),
      '--body',
      body,
      '--label',
      LABEL_DISPATCH_IMPROVE,
    ],
    { cwd: root, timeout: 120_000 },
  );
  const match = String(out).match(/\/issues\/(\d+)/);
  if (match) {
    return Number(match[1]);
  }
  // gh may print just the URL or number depending on version.
  const asNum = Number.parseInt(String(out).trim(), 10);
  return Number.isInteger(asNum) ? asNum : null;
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
