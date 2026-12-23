import { execFileSync, spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { bbTranscriptTail, readBbThreadMessages, stopBbThread } from './bb.js';
import { chatsCatalogLine } from './chats.js';
import { readCliTranscriptMessages, readCliTranscriptTail } from './cli-agent.js';
import { DISPATCH_AGENT_MARKER, DISPATCH_NEEDS_INPUT_MARKER } from './comments.js';
import { pidAlive } from './lock.js';
import { clearOutcome } from './outcome.js';
import {
  agentAdapterKind,
  ensureDir,
  mergeQueueSupervisorOutcomePath,
  freshChatBodyMaxChars,
  modelId,
  repoRoot,
  runTimeoutMs,
  slotDir,
} from './paths.js';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const RUN_AGENT = path.resolve(__dirname, '../run-agent.js');
const RUN_AGENT_BB = path.resolve(__dirname, '../run-agent-bb.js');
const RUN_AGENT_CLI = path.resolve(__dirname, '../run-agent-cli.js');

const RUN_STALE_MS = 5 * 60 * 1000;

function outcomeContractLines() {
  return [
    'Before exit, write `.dispatch/outcome.json` with shape `{ "status": "done"|"needs_input"|"no_change"|"blocked", "summary"?: string, "question"?: string, "at": "<iso>" }`, then stop. The dispatcher publishes.',
  ];
}

function agentFooter() {
  return [
    `If you comment on the issue, the first line must be ${DISPATCH_AGENT_MARKER}.`,
    `If you need an operator decision, post one issue comment whose first line is ${DISPATCH_NEEDS_INPUT_MARKER}, write the question, and stop.`,
    ...outcomeContractLines(),
  ];
}

/**
 * Every dispatcher prompt is the owned agent. The issue-worker skill also
 * matches a worktree with slot.json and tells a chat to run handoff first.
 * That step must not win over this prompt.
 */
export function sdkAgentLines(issue, root = repoRoot()) {
  const prefix = Number.isInteger(issue) ? `#${issue} ` : '#N ';
  const kind = agentAdapterKind(root);
  const identity =
    kind === 'bb'
      ? 'You are the dispatch agent. Stay the dispatch owner: do not run `cli.js handoff` and do not change `.dispatch/slot.json` owner to `chat`.'
      : kind === 'cursor-cli'
        ? 'You are the dispatch CLI agent. Stay the CLI owner: do not run `cli.js handoff` and do not change `.dispatch/slot.json` owner to `chat`.'
        : 'You are the dispatch SDK agent. Stay the SDK owner: do not run `cli.js handoff` and do not change `.dispatch/slot.json` owner to `chat`.';
  return [
    identity,
    `Work only in this worktree. Commit subjects start with "${prefix}".`,
    'Do not open, update, merge, or wait on the pull request or GitHub Actions. The dispatcher publishes and watches CI.',
    chatsCatalogLine(),
  ];
}

function sdkPrompt(lines, issue) {
  return [...sdkAgentLines(issue), '', ...lines].join('\n');
}

/**
 * Fresh repair chats spin up without thread history. Inlining the full GitHub
 * issue body on every fix-ci / prepush / conflict launch duplicates text the
 * worktree already reflects and burns input tokens on carry-heavy issues.
 *
 * @param {number} issue
 * @param {string} [body]
 */
export function freshChatIssueBody(issue, body) {
  const text = String(body || '').trim();
  if (!text) {
    return '';
  }
  const max = freshChatBodyMaxChars();
  if (text.length <= max) {
    return text;
  }
  return [
    text.slice(0, max),
    '',
    `… (issue body truncated at ${max} chars; run \`gh issue view ${issue}\` for the full text.)`,
  ].join('\n');
}

/**
 * Lazy-load @cursor/sdk so status helpers work after install.
 */
async function loadSdk() {
  return import('@cursor/sdk');
}

function requireApiKey() {
  const key = process.env.CURSOR_API_KEY?.trim();
  if (!key) {
    throw new Error('CURSOR_API_KEY is not set');
  }
  return key;
}

/** SDK launches need a key. BB and the logged-in Cursor CLI do not. */
function adapterNeedsApiKey(root = repoRoot()) {
  const kind = agentAdapterKind(root);
  return kind !== 'bb' && kind !== 'cursor-cli';
}

function isCliRun(root, worktree) {
  return agentAdapterKind(root) === 'cursor-cli' || readRunMeta(worktree)?.kind === 'cursor-cli';
}

/**
 * @param {{ worktree: string, issue: number, title: string, body: string, fast: boolean }} opts
 */
export function buildInitialPrompt(opts) {
  const prefix = `#${opts.issue}`;
  if (opts.fast) {
    return sdkPrompt(
      [`Implement GitHub issue ${prefix}: ${opts.title}`, '', opts.body, '', ...agentFooter()],
      opts.issue,
    );
  }

  return sdkPrompt(
    [
      `Plan GitHub issue ${prefix}: ${opts.title}`,
      '',
      opts.body,
      '',
      'Do not edit application code. Post exactly one plan as a GitHub issue comment, then stop and wait for approval.',
      ...agentFooter(),
    ],
    opts.issue,
  );
}

/**
 * @param {{ worktree: string, issue: number, title: string, body: string }} opts
 */
export function buildImplementPrompt(opts) {
  const prefix = `#${opts.issue}`;
  return sdkPrompt(
    [
      `Plan approved for ${prefix}: ${opts.title}. Implement it now.`,
      '',
      opts.body,
      '',
      'Follow the approved plan on the issue.',
      ...agentFooter(),
    ],
    opts.issue,
  );
}

/**
 * One-shot agent when a merge-queue train fails Quality.
 *
 * @param {{
 *   candidateSha: string,
 *   mainSha: string,
 *   qualityRunId?: number|null,
 *   issues?: number[],
 *   failureSummary?: string,
 *   failureClass?: string,
 *   shared?: boolean,
 *   advisoryFailure?: boolean,
 * }} opts
 */
export function buildMergeQueueSupervisorPrompt(opts) {
  const outcomeAbs = mergeQueueSupervisorOutcomePath(repoRoot());
  const issueList = (opts.issues || []).map((n) => `#${n}`).join(', ') || '(batch)';
  return [
    'You supervise a failed merge-queue train candidate. This worktree tracks the `merge-queue` branch.',
    'Do not run `cli.js handoff`. Do not change issue dispatch slots.',
    `Batch issues: ${issueList}.`,
    `Candidate SHA: ${opts.candidateSha}. origin/main: ${opts.mainSha || '(unknown)'}.`,
    opts.qualityRunId ? `Failed Quality run id: ${opts.qualityRunId}.` : '',
    opts.failureClass ? `Classification: ${opts.failureClass}.` : '',
    opts.failureSummary ? `Summary: ${opts.failureSummary}` : '',
    opts.shared
      ? 'The failure is shared with origin/main or the batch did not touch composer.lock — do not blame a single PR.'
      : 'The failure may be caused by combining queued pull requests.',
    '',
    'Read `.dispatch/mq-failure.md` for the failed job log excerpt (not only the Static summary job name).',
    opts.advisoryFailure
      ? 'This is a composer audit / advisory failure. Do not run `make format` or commit formatter-only fixes.'
      : 'You may repair format drift: run full `make format` (Rector, Pint, Prettier), commit, and `git push origin HEAD:refs/heads/merge-queue`.',
    'For `composer audit` failures, run `composer audit --locked` in this worktree. Compare installed versions to Packagist advisory ranges (false positives happen when Composer prints overly broad ranges).',
    'Do not bump dependencies inside the 72-hour release cooldown to paper over a feed glitch. Do not blanket-ignore audit.',
    'If `composer audit --locked` is clean on the same lockfile as origin/main, stop with `"status": "no_change"`, `"retryQuality": true`, and a short summary — the dispatcher will re-run Quality on merge-queue.',
    'If origin/main must change first, stop with a specific reason (not a style diff).',
    '',
    `When finished, write \`${outcomeAbs}\` with:`,
    '{ "status": "done"|"needs_input"|"blocked"|"no_change", "summary": "...", "question"?: "...", "newCandidateSha"?: "<40-char sha after push>", "retryQuality"?: true, "at": "<ISO>" }',
    'Set newCandidateSha only after a successful push to merge-queue. Do not write `.dispatch/outcome.json` in this worktree.',
  ]
    .filter((line, index, arr) => !(line === '' && arr[index - 1] === ''))
    .join('\n');
}

/**
 * Fix CI after the dispatcher classified an own failure.
 * Fresh chat: include a capped issue-body excerpt for context; logs live in the worktree.
 *
 * @param {{ issue: number, title: string, body?: string, failedChecks?: string[] }} opts
 */
export function buildFixCiPrompt(opts) {
  const prefix = `#${opts.issue}`;
  const body = freshChatIssueBody(opts.issue, opts.body);
  const lines = [
    `Fix CI for GitHub issue ${prefix}: ${opts.title}.`,
    '',
    body,
    '',
    'Read `.dispatch/ci-failure.md` for the failed log excerpt and fix the failures.',
  ];
  if (opts.failedChecks?.length) {
    lines.push('', `Failing checks: ${opts.failedChecks.join(', ')}.`);
  }
  lines.push('', ...agentFooter());
  return sdkPrompt(
    lines.filter((line, i, arr) => !(line === '' && arr[i - 1] === '')),
    opts.issue,
  );
}

/**
 * The previous SDK run stopped before the dispatcher could publish or CI went red.
 *
 * @param {{ issue: number, title: string, hasPr: boolean, failedChecks?: string[] }} opts
 */
export function buildResumePrompt(opts) {
  const prefix = `#${opts.issue}`;
  const lines = [
    `Continue GitHub issue ${prefix}: ${opts.title}.`,
    'The previous run stopped before the work was ready to publish. Keep existing commits and uncommitted changes; finish the task.',
  ];
  if (!opts.hasPr) {
    lines.push(
      'There is no open pull request yet. Finish the implementation; the dispatcher will open one.',
    );
  } else if (opts.failedChecks?.length) {
    lines.push(`Quality failed. Failing checks: ${opts.failedChecks.join(', ')}.`);
  }
  lines.push(...agentFooter());
  return sdkPrompt(lines, opts.issue);
}

/**
 * Operator asked for an implementation change after planning.
 *
 * @param {{ issue: number, title: string, relay: string }} opts
 */
export function buildOperatorFollowUpPrompt(opts) {
  const prefix = `#${opts.issue}`;
  return sdkPrompt(
    [
      `Operator comments on GitHub issue ${prefix}: ${opts.title}.`,
      'Apply them. Keep existing commits and uncommitted work.',
      ...agentFooter(),
      '',
      opts.relay,
    ],
    opts.issue,
  );
}

/**
 * Follow-up while the slot is still in planning. The model posts a new plan
 * only when the relayed text asks for a change.
 *
 * @param {string} relay
 * @param {number} [issue]
 */
export function buildPlanRevisionPrompt(relay, issue) {
  return sdkPrompt(
    [
      'Operator comments below.',
      'Post a revised plan only if they explicitly ask to change the plan. If they do not, stop without commenting.',
      'Do not edit application code.',
      ...agentFooter(),
      '',
      relay,
    ],
    issue,
  );
}

function metaPath(worktree) {
  return path.join(slotDir(worktree), 'run-meta.json');
}

function promptPath(worktree) {
  return path.join(slotDir(worktree), 'prompt.txt');
}

/**
 * @param {string[]} args
 * @param {{ promptKind?: string, stage?: string, issue?: number, model?: string, agentId?: string }} meta
 */
function pushRunMetaArgs(args, meta) {
  if (meta.agentId) {
    args.push('--agent-id', meta.agentId);
  }
  if (meta.model) {
    args.push('--model', meta.model);
  }
  if (meta.promptKind) {
    args.push('--prompt-kind', meta.promptKind);
  }
  if (meta.stage) {
    args.push('--stage', meta.stage);
  }
  if (Number.isInteger(meta.issue) && /** @type {number} */ (meta.issue) > 0) {
    args.push('--issue', String(meta.issue));
  }
}

function runAgentScript(root = repoRoot()) {
  const kind = agentAdapterKind(root);
  if (kind === 'bb') {
    return RUN_AGENT_BB;
  }
  if (kind === 'cursor-cli') {
    return RUN_AGENT_CLI;
  }
  return RUN_AGENT;
}

/**
 * BB ignores Cursor/composer model ids from strongerModel launches.
 * The watcher reads adapters.agent.bb.model itself.
 *
 * @param {string | undefined} model
 * @param {string} [root]
 */
function modelForLaunch(model, root = repoRoot()) {
  if (agentAdapterKind(root) === 'bb') {
    return undefined;
  }
  return model;
}

/**
 * Spawn a detached local SDK run. Returns as soon as meta has agentId/runId
 * or after a short timeout with whatever is available.
 *
 * @param {{ worktree: string, prompt: string, agentId?: string, model?: string, promptKind?: string, stage?: string, issue?: number }} opts
 * @returns {Promise<{ agentId: string, runId: string }>}
 */
export async function startAgentRun({
  worktree,
  prompt,
  agentId,
  model,
  promptKind,
  stage,
  issue,
}) {
  const root = repoRoot();
  const kind = agentAdapterKind(root);
  if (adapterNeedsApiKey(root)) {
    requireApiKey();
  }
  ensureDir(slotDir(worktree));
  clearOutcome(worktree);
  const promptFile = promptPath(worktree);
  const metaFile = metaPath(worktree);
  fs.writeFileSync(promptFile, prompt);
  if (fs.existsSync(metaFile)) {
    fs.unlinkSync(metaFile);
  }

  const args = [
    runAgentScript(root),
    '--worktree',
    worktree,
    '--prompt-file',
    promptFile,
    '--meta-file',
    metaFile,
  ];
  if (kind === 'bb') {
    args.push('--root', root);
  }
  pushRunMetaArgs(args, {
    agentId,
    model: modelForLaunch(model, root),
    promptKind,
    stage,
    issue,
  });

  const child = spawn(process.execPath, args, {
    detached: true,
    stdio: 'ignore',
    env: process.env,
  });
  child.unref();

  const deadline = Date.now() + 60_000;
  while (Date.now() < deadline) {
    if (fs.existsSync(metaFile)) {
      try {
        const meta = JSON.parse(fs.readFileSync(metaFile, 'utf8'));
        if (meta.agentId && meta.runId) {
          return { agentId: meta.agentId, runId: meta.runId };
        }
        if (meta.status === 'error') {
          throw new Error(meta.error || 'agent run failed to start');
        }
      } catch (err) {
        if (/agent run failed|SDK run failed/i.test(err.message)) {
          throw err;
        }
      }
    }
    await new Promise((r) => setTimeout(r, 250));
  }

  throw new Error('Timed out waiting for agent run to start (run-meta.json)');
}

/**
 * Merge the base branch and resolve conflicts. Alias kept for callers.
 * Fresh chat: include a capped issue-body excerpt for context.
 *
 * @param {{ issue: number, title: string, body?: string }} opts
 */
export function buildFixConflictPrompt(opts) {
  const prefix = `#${opts.issue}`;
  const body = freshChatIssueBody(opts.issue, opts.body);
  return sdkPrompt(
    [
      `The pull request for ${prefix}: ${opts.title} conflicts with the base branch.`,
      '',
      body,
      '',
      "Merge `origin/main`, resolve every conflict, keep this branch's intent, and leave the tree ready to publish.",
      ...agentFooter(),
    ].filter((line, i, arr) => !(line === '' && arr[i - 1] === '')),
    opts.issue,
  );
}

/** @deprecated Use buildFixConflictPrompt */
export function buildConflictPrompt(opts) {
  return buildFixConflictPrompt(opts);
}

/**
 * Operator took the worktree and handed it back.
 *
 * @param {{ issue: number, title: string }} opts
 */
export function buildReleasePrompt(opts) {
  const prefix = `#${opts.issue}`;
  return sdkPrompt(
    [
      `The operator returned GitHub issue ${prefix}: ${opts.title} to you.`,
      'Continue from the current worktree. Keep existing commits and uncommitted changes.',
      ...agentFooter(),
    ],
    opts.issue,
  );
}

/**
 * Fix a failed local prepush gate.
 * Fresh chat: include a capped issue-body excerpt for context.
 *
 * @param {{ issue: number, title: string, body?: string }} opts
 */
export function buildFixPrepushPrompt(opts) {
  const prefix = `#${opts.issue}`;
  const body = freshChatIssueBody(opts.issue, opts.body);
  return sdkPrompt(
    [
      `Local prepush failed for ${prefix}: ${opts.title}.`,
      '',
      body,
      '',
      'Read `.dispatch/prepush-failure.md`, fix the reported problems, and leave the tree ready to publish.',
      ...agentFooter(),
    ].filter((line, i, arr) => !(line === '' && arr[i - 1] === '')),
    opts.issue,
  );
}

/**
 * Autonomous review after Quality is green, run by the Codex CLI. Does not write
 * outcome.json (that would look like an implement finish to the next tick).
 *
 * @param {{ issue: number, title?: string, body?: string, headSha: string, reviewModel: string }} opts
 */
export function buildReviewPrompt(opts) {
  const prefix = `#${opts.issue}`;
  return [
    `Autonomous self-review for ${prefix}${opts.title ? `: ${opts.title}` : ''} at ${opts.headSha}.`,
    '',
    opts.body || '',
    '',
    'You are Codex CLI on this worktree, not a Cursor agent. There is no Cursor Task tool.',
    'Read `.agents/skills/review-changes/SKILL.md` section 5 (Autonomous mode), including the dispatch Codex exception, and the track list in section 2.',
    'In this single `codex exec` session cover all seven tracks yourself: Backend, Frontend, ACL, Tests, Duplication, Database, and Documentation.',
    'Do not call `spawn_agent`, start Codex subagents, or fan out into child Codex threads.',
    'Triage every finding and fix what it marks Fix. Commit those fixes.',
    `Commit subjects start with "${prefix} ".`,
    'Post one separate GitHub issue comment with the findings table and the reviewer model. No fix plan in that comment.',
    `You are the reviewer run on model "${opts.reviewModel}". Name that model in the review comment.`,
    'If the author model family is also GPT, put `Same-family review: dispatch review is pinned to Codex Astra` between the model line and the table.',
    'Do not write `.dispatch/outcome.json`. Do not run `cli.js handoff`. Do not open, update, merge, or wait on the pull request or GitHub Actions.',
    'When finished, stop. The dispatcher records the review marker.',
  ]
    .filter((line, i, arr) => !(line === '' && arr[i - 1] === ''))
    .join('\n');
}

/**
 * Start a detached SDK run and return immediately. The run id appears in
 * run-meta.json; the caller must not block the tick on it.
 *
 * @param {{
 *   worktree: string,
 *   prompt: string,
 *   agentId?: string,
 *   model?: string,
 *   promptKind?: string,
 *   stage?: string,
 *   issue?: number,
 *   promptFile?: string,
 *   metaFile?: string,
 *   clearSlotOutcome?: boolean,
 * }} opts
 * @returns {{ pid: number }}
 */
export function spawnAgentRun({
  worktree,
  prompt,
  agentId,
  model,
  promptKind,
  stage,
  issue,
  promptFile: promptFileOpt,
  metaFile: metaFileOpt,
  clearSlotOutcome = true,
}) {
  const root = repoRoot();
  const kind = agentAdapterKind(root);
  if (adapterNeedsApiKey(root)) {
    requireApiKey();
  }
  const promptFile = promptFileOpt || promptPath(worktree);
  const metaFile = metaFileOpt || metaPath(worktree);
  ensureDir(path.dirname(promptFile));
  ensureDir(path.dirname(metaFile));
  if (clearSlotOutcome) {
    ensureDir(slotDir(worktree));
    clearOutcome(worktree);
  }
  fs.writeFileSync(promptFile, prompt);
  if (fs.existsSync(metaFile)) {
    fs.unlinkSync(metaFile);
  }
  const args = [
    runAgentScript(root),
    '--worktree',
    worktree,
    '--prompt-file',
    promptFile,
    '--meta-file',
    metaFile,
  ];
  if (kind === 'bb') {
    args.push('--root', root);
  }
  pushRunMetaArgs(args, {
    agentId,
    model: modelForLaunch(model, root),
    promptKind,
    stage: stage || promptKind || undefined,
    issue,
  });
  const child = spawn(process.execPath, args, {
    detached: true,
    stdio: 'ignore',
    env: process.env,
    cwd: worktree,
  });
  child.unref();
  if (!child.pid) {
    throw new Error('Failed to spawn the agent run');
  }
  return { pid: child.pid };
}

/**
 * @param {{ agentId?: string, worktree: string, prompt: string, model?: string }} opts
 */
export async function sendFollowUp(opts) {
  return startAgentRun({
    worktree: opts.worktree,
    prompt: opts.prompt,
    agentId: opts.agentId,
    model: opts.model,
  });
}

/**
 * Process death, a stale heartbeat, and SDK startup failures are infrastructure.
 * An agent that finished with an error is a task failure.
 *
 * @param {string} [message]
 */
export function isInfraRunError(message) {
  return /CURSOR_API_KEY|Timed out waiting for (?:SDK|agent)|run process exited|run heartbeat is stale|ECONNRESET|ECONNREFUSED|ENOTFOUND|EAI_AGAIN|fetch failed|network|socket|server_unreachable|bb server|bb binary not found|CLI agent binary not found|CLI create-chat failed|adapters\.agent\.bb\.provider/i.test(
    message || '',
  );
}

const RUN_STATUSES = new Set(['running', 'finished', 'error', 'cancelled', 'unknown']);

/**
 * Anything the SDK or an old meta file reports outside the known set is
 * `unknown`, so callers can match on the status exhaustively.
 *
 * @param {unknown} status
 * @returns {'running'|'finished'|'error'|'cancelled'|'unknown'}
 */
export function normalizeRunStatus(status) {
  return RUN_STATUSES.has(/** @type {string} */ (status))
    ? /** @type {'running'|'finished'|'error'|'cancelled'|'unknown'} */ (status)
    : 'unknown';
}

/**
 * @param {Record<string, any> | null | undefined} meta
 * @param {number} [now]
 * @param {{ timeoutMs?: number, staleMs?: number, pidAlive?: (pid: number) => boolean }} [opts]
 * @returns {{ status: import('./decide.js').Observations['runStatus'], timedOut: boolean, infra: boolean, error?: string }}
 */
export function inspectRunMeta(meta, now = Date.now(), opts = {}) {
  const timeoutMs = opts.timeoutMs ?? runTimeoutMs();
  const staleMs = opts.staleMs ?? RUN_STALE_MS;
  const alive = opts.pidAlive ?? pidAlive;
  if (!meta || !meta.status) {
    return { status: /** @type {const} */ ('unknown'), timedOut: false, infra: false };
  }
  if (meta.status === 'running') {
    const started = Date.parse(meta.startedAt || '') || now;
    const timedOut = now - started > timeoutMs;
    if (meta.pid && !alive(meta.pid)) {
      return {
        status: /** @type {const} */ ('error'),
        timedOut,
        infra: true,
        error: 'run process exited',
      };
    }
    const beat = Date.parse(meta.heartbeatAt || '') || started;
    if (now - beat > staleMs) {
      return {
        status: /** @type {const} */ ('error'),
        timedOut,
        infra: true,
        error: 'run heartbeat is stale',
      };
    }
    return { status: /** @type {const} */ ('running'), timedOut, infra: false };
  }
  const error = meta.error || '';
  return {
    status: normalizeRunStatus(meta.status),
    timedOut: false,
    infra: meta.status === 'error' && isInfraRunError(error),
    error,
  };
}

/**
 * @param {{ agentId: string, runId?: string, worktree: string }} opts
 */
export async function cancelActiveRun(opts) {
  const root = repoRoot();
  if (agentAdapterKind(root) === 'bb' || readRunMeta(opts.worktree)?.kind === 'bb') {
    stopBbThread(opts.agentId || opts.runId, { root });
    return;
  }
  if (isCliRun(root, opts.worktree)) {
    stopLocalRun(opts.worktree);
    return;
  }

  const { Agent } = await loadSdk();
  const apiKey = requireApiKey();
  // @cursor/sdk types omit agentId and apiKey on the local-runtime calls.
  /** @type {any} */
  const local = { runtime: 'local', agentId: opts.agentId, apiKey, cwd: opts.worktree };
  // listRuns takes the agent id positionally; it never carried one in options.
  /** @type {any} */
  const listLocal = { runtime: 'local', apiKey, cwd: opts.worktree };

  if (opts.runId) {
    try {
      await Agent.cancelRun(opts.runId, local);
      return;
    } catch {
      // fall through
    }
  }

  try {
    const runs = await Agent.listRuns(opts.agentId, { ...listLocal, limit: 5 });
    const items = /** @type {any[]} */ (runs?.items ?? runs ?? []);
    for (const run of items) {
      if (run.status === 'running') {
        if (typeof run.cancel === 'function') {
          await run.cancel();
        } else if (run.id) {
          await Agent.cancelRun(run.id, local);
        }
      }
    }
  } catch {
    // best effort
  }
}

/**
 * Stop the detached run-agent process for this worktree. A cancelled run
 * must not keep rewriting run-meta.json.
 *
 * @param {string} worktree
 */
export function stopLocalRun(worktree) {
  const meta = readRunMeta(worktree);
  const pid = meta?.pid;
  if (pid && pidAlive(pid)) {
    let command = '';
    try {
      command = execFileSync('ps', ['-p', String(pid), '-o', 'command='], { encoding: 'utf8' });
    } catch {
      command = '';
    }
    if (
      command.includes('run-agent.js') ||
      command.includes('run-agent-bb.js') ||
      command.includes('run-agent-cli.js')
    ) {
      try {
        process.kill(-pid, 'SIGKILL');
      } catch {
        try {
          process.kill(pid, 'SIGKILL');
        } catch {
          // already gone
        }
      }
    }
  }
  if (meta?.kind === 'bb' && meta?.agentId) {
    try {
      stopBbThread(meta.agentId, { root: repoRoot() });
    } catch {
      // best effort
    }
  }
  if (meta?.status === 'running') {
    const file = metaPath(worktree);
    const next = { ...meta, status: 'finished', stoppedAt: new Date().toISOString() };
    delete next.heartbeatAt;
    const tmp = `${file}.tmp-${process.pid}`;
    fs.writeFileSync(tmp, `${JSON.stringify(next, null, 2)}\n`);
    fs.renameSync(tmp, file);
  }
}

export function readRunMeta(worktree) {
  const file = metaPath(worktree);
  if (!fs.existsSync(file)) {
    return null;
  }
  try {
    return JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch {
    return null;
  }
}

/**
 * Status of the slot's SDK run. A live heartbeat is trusted; a dead pid or a
 * stale heartbeat is an infrastructure error. Meta written before heartbeats
 * existed falls back to the SDK.
 *
 * @param {{ worktree: string, agentId?: string, runId?: string, launchPid?: number }} opts
 * @returns {Promise<{ status: import('./decide.js').Observations['runStatus'], timedOut: boolean, infra: boolean, launchInFlight: boolean, error?: string }>}
 */
/**
 * Clear a dead provision spawn pid that never wrote run-meta.
 *
 * @param {{ launch?: { pid?: number } }} slot
 * @param {{ runId?: string } | null | undefined} runMeta
 * @param {(pid: number) => boolean} [pidAliveFn]
 * @returns {boolean}
 */
export function clearDeadLaunchPid(slot, runMeta, pidAliveFn = pidAlive) {
  if (!slot.launch?.pid || runMeta?.runId) {
    return false;
  }
  if (pidAliveFn(slot.launch.pid)) {
    return false;
  }
  slot.launch = undefined;
  return true;
}

export async function describeRun(opts) {
  const meta = readRunMeta(opts.worktree);
  if (opts.launchPid && !meta?.runId) {
    if (pidAlive(opts.launchPid)) {
      return {
        status: /** @type {const} */ ('running'),
        timedOut: false,
        infra: false,
        launchInFlight: true,
        error: '',
      };
    }
    return {
      status: /** @type {const} */ ('error'),
      timedOut: false,
      infra: true,
      launchInFlight: false,
      error: 'run process exited',
    };
  }
  const inspected = inspectRunMeta(meta);
  if (meta?.status === 'running' && !meta.pid && opts.runId && opts.agentId) {
    try {
      const { Agent } = await loadSdk();
      // @cursor/sdk types omit agentId and apiKey on the local-runtime calls.
      /** @type {any} */
      const local = {
        runtime: 'local',
        agentId: opts.agentId,
        apiKey: requireApiKey(),
        cwd: opts.worktree,
      };
      const run = await Agent.getRun(opts.runId, local);
      return {
        status: normalizeRunStatus(run?.status),
        timedOut: inspected.timedOut,
        infra: false,
        launchInFlight: false,
        error: '',
      };
    } catch {
      return { ...inspected, launchInFlight: false };
    }
  }
  return { ...inspected, launchInFlight: false };
}

/**
 * @returns {Promise<'running'|'finished'|'error'|'cancelled'|'unknown'>}
 */
export async function getRunStatus(opts) {
  const described = await describeRun(opts);
  return normalizeRunStatus(described.status);
}

/**
 * Best-effort transcript tail for handoff briefing.
 */
export async function transcriptTail({ agentId, worktree, maxChars = 8000 }) {
  if (!agentId) {
    return '';
  }
  const root = repoRoot();
  if (agentAdapterKind(root) === 'bb' || readRunMeta(worktree)?.kind === 'bb') {
    return bbTranscriptTail({ threadId: agentId, root, maxChars });
  }
  if (isCliRun(root, worktree)) {
    return readCliTranscriptTail(worktree, maxChars);
  }
  try {
    const { Agent } = await loadSdk();
    const apiKey = requireApiKey();
    // @cursor/sdk types omit apiKey on the local-runtime calls.
    /** @type {any} */
    const local = { runtime: 'local', cwd: worktree, apiKey, limit: 1 };
    const runs = await Agent.listRuns(agentId, local);
    const items = /** @type {any[]} */ (runs?.items ?? runs ?? []);
    const run = items[0];
    if (!run) {
      return '';
    }
    if (run.supports?.('conversation')) {
      const convo = await run.conversation();
      const text = typeof convo === 'string' ? convo : JSON.stringify(convo, null, 2);
      return text.slice(-maxChars);
    }
    return `Last run id=${run.id} status=${run.status}`;
  } catch (err) {
    return `(transcript unavailable: ${err.message})`;
  }
}

/**
 * Read another chat's messages for `cli.js chat`. Does not inject into prompts.
 *
 * @param {{ agentId: string, worktree?: string, limit?: number }} opts
 * @returns {Promise<Array<{ type: string, text: string }>>}
 */
export async function readAgentChatMessages(opts) {
  if (!opts.agentId) {
    throw new Error('agent id is required');
  }
  const root = repoRoot();
  if (agentAdapterKind(root) === 'bb' || readRunMeta(opts.worktree || '')?.kind === 'bb') {
    return readBbThreadMessages(opts.agentId, { root, limit: opts.limit ?? 200 });
  }
  if (isCliRun(root, opts.worktree || '')) {
    return readCliTranscriptMessages(opts.worktree || '', opts.limit ?? 200);
  }
  const { Agent } = await loadSdk();
  const apiKey = requireApiKey();
  /** @type {any} */
  const local = {
    runtime: 'local',
    cwd: opts.worktree || process.cwd(),
    apiKey,
    limit: opts.limit ?? 200,
  };
  const messages = await /** @type {any} */ (Agent).getAgentMessages(opts.agentId, local);
  return (messages || []).map((entry) => {
    const message = entry?.message;
    let text = '';
    if (typeof message === 'string') {
      text = message;
    } else if (message && typeof message === 'object') {
      if (typeof message.content === 'string') {
        text = message.content;
      } else if (Array.isArray(message.content)) {
        text = message.content
          .map((part) => (typeof part === 'string' ? part : part?.text || ''))
          .filter(Boolean)
          .join('\n');
      } else {
        text = JSON.stringify(message, null, 2);
      }
    }
    return { type: entry?.type || 'unknown', text };
  });
}

export { modelId };
