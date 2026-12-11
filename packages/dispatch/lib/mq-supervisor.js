import fs from 'node:fs';
import { buildMergeQueueSupervisorPrompt, inspectRunMeta, spawnAgentRun } from './agent.js';
import { gh } from './gh.js';
import { QUALITY_WORKFLOW } from './mq-failure.js';
import {
  dispatchHome,
  ensureDir,
  mergeQueueSupervisorMetaPath,
  mergeQueueSupervisorOutcomePath,
  mergeQueueSupervisorPromptPath,
  modelId,
} from './paths.js';

/**
 * @typedef {object} TrainSupervisorState
 * @property {'running'|'failed'|'blocked'|'needs_input'} status
 * @property {string} candidateSha
 * @property {string|null} [mainSha]
 * @property {number|null} [qualityRunId]
 * @property {number[]} issues
 * @property {string} [startedAt]
 * @property {number} [pid]
 * @property {boolean} [shared]
 * @property {boolean} [advisoryFailure]
 * @property {string} [failureSummary]
 *
 * @typedef {object} ActiveBatchRef
 * @property {string} candidateSha
 * @property {number[]} issues
 * @property {number} [qualityRunId]
 * @property {boolean} [formatRepairAttempted]
 * @property {number|null} [handledFailureRunId]
 *
 * @typedef {object} MergeQueueRef
 * @property {ActiveBatchRef|null} [active]
 * @property {TrainSupervisorState|null} [trainSupervisor]
 * @property {{ pausedClaiming: boolean, reason: string|null }} mainGuard
 */

/**
 * @param {string} root
 */
function readSupervisorMeta(root) {
  const file = mergeQueueSupervisorMetaPath(root);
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
 * @param {string} root
 * @param {string} worktree
 * @param {MergeQueueRef} queue
 * @param {ActiveBatchRef} active
 * @param {ReturnType<typeof import('./mq-failure.js').analyzeMergeQueueFailure>} analysis
 * @param {(root: string, message: string) => void} log
 * @param {{ spawn?: typeof spawnAgentRun }} [opts]
 */
export function spawnMergeQueueSupervisor(root, worktree, queue, active, analysis, log, opts = {}) {
  ensureDir(dispatchHome(root));
  const metaFile = mergeQueueSupervisorMetaPath(root);
  const existing = readSupervisorMeta(root);
  const inspected = inspectRunMeta(existing);
  if (inspected.status === 'running') {
    return { spawned: false, skipped: 'supervisor_running' };
  }

  const outcomeFile = mergeQueueSupervisorOutcomePath(root);
  if (fs.existsSync(outcomeFile)) {
    fs.unlinkSync(outcomeFile);
  }

  const prompt = buildMergeQueueSupervisorPrompt({
    candidateSha: active.candidateSha,
    mainSha: analysis.mainSha || '',
    qualityRunId: active.qualityRunId,
    issues: active.issues,
    failureSummary: analysis.classification.summary,
    failureClass: analysis.classification.class,
    shared: analysis.shared,
    advisoryFailure: analysis.advisoryFailure,
  });
  const spawn = opts.spawn || spawnAgentRun;
  const launched = spawn({
    worktree,
    prompt,
    model: modelId(),
    promptKind: 'merge-queue-supervisor',
    stage: 'merge-queue-supervisor',
    promptFile: mergeQueueSupervisorPromptPath(root),
    metaFile,
    clearSlotOutcome: false,
  });
  queue.trainSupervisor = {
    status: 'running',
    candidateSha: active.candidateSha,
    mainSha: analysis.mainSha || null,
    qualityRunId: active.qualityRunId || null,
    issues: [...active.issues],
    startedAt: new Date().toISOString(),
    pid: launched.pid,
    shared: Boolean(analysis.shared),
    advisoryFailure: Boolean(analysis.advisoryFailure),
    failureSummary: analysis.classification.summary,
  };
  log(
    root,
    `merge-queue: supervisor spawned for candidate ${active.candidateSha.slice(0, 7)} (${analysis.classification.class})`,
  );
  return { spawned: true, pid: launched.pid };
}

/**
 * @param {string} root
 * @param {MergeQueueRef} queue
 * @param {ActiveBatchRef|null} active
 * @param {Record<string, unknown>} summary
 * @param {(root: string, message: string) => void} log
 */
export function tickMergeQueueSupervisor(root, queue, active, summary, log) {
  if (!queue.trainSupervisor?.status) {
    return;
  }
  const meta = readSupervisorMeta(root);
  const inspected = inspectRunMeta(meta);
  if (inspected.status === 'running') {
    return;
  }

  const outcomeFile = mergeQueueSupervisorOutcomePath(root);
  if (!fs.existsSync(outcomeFile)) {
    if (inspected.status === 'error') {
      queue.trainSupervisor.status = 'failed';
      queue.mainGuard.pausedClaiming = true;
      queue.mainGuard.reason =
        queue.trainSupervisor.failureSummary || 'merge-queue supervisor failed to start';
      log(root, 'merge-queue: supervisor run failed to start');
    }
    return;
  }

  let raw = null;
  try {
    raw = JSON.parse(fs.readFileSync(outcomeFile, 'utf8'));
  } catch {
    raw = null;
  }
  fs.unlinkSync(outcomeFile);

  const status = String(raw?.status || '');
  const summaryText = typeof raw?.summary === 'string' ? raw.summary : status;
  if (status === 'done' && active && raw?.newCandidateSha) {
    active.candidateSha = String(raw.newCandidateSha);
    active.handledFailureRunId = null;
    queue.trainSupervisor = null;
    queue.mainGuard.pausedClaiming = false;
    queue.mainGuard.reason = null;
    summary.mergeQueueSupervisor = { result: 'repaired', sha: active.candidateSha };
    log(
      root,
      `merge-queue: supervisor pushed candidate ${active.candidateSha.slice(0, 7)}; waiting for Quality`,
    );
    return;
  }

  if (status === 'done' && active && !raw?.newCandidateSha) {
    queue.trainSupervisor = null;
    summary.mergeQueueSupervisor = { result: 'done', summary: summaryText };
    log(root, `merge-queue: supervisor finished without push (${summaryText})`);
    return;
  }

  if (status === 'no_change' && active) {
    active.handledFailureRunId = null;
    queue.trainSupervisor = null;
    queue.mainGuard.pausedClaiming = false;
    queue.mainGuard.reason = null;
    summary.mergeQueueSupervisor = { result: 'no_change', summary: summaryText };
    if (raw?.retryQuality) {
      try {
        gh(['workflow', 'run', QUALITY_WORKFLOW, '--ref', 'merge-queue'], {
          cwd: root,
          timeout: 60_000,
        });
        summary.mergeQueueSupervisorRedispatched = true;
        log(root, `merge-queue: supervisor no_change; dispatched Quality (${summaryText})`);
      } catch (err) {
        log(
          root,
          `merge-queue: supervisor no_change but Quality dispatch failed: ${err.message || err}`,
        );
      }
    } else {
      log(root, `merge-queue: supervisor no_change (${summaryText})`);
    }
    return;
  }

  queue.trainSupervisor.status = /** @type {TrainSupervisorState['status']} */ (
    status || 'blocked'
  );
  queue.mainGuard.pausedClaiming = true;
  queue.mainGuard.reason = summaryText || 'merge-queue supervisor needs attention';
  summary.mergeQueueSupervisor = { result: status, summary: summaryText };

  if (status === 'needs_input' && typeof raw?.question === 'string') {
    summary.mergeQueueSupervisorQuestion = raw.question;
  }

  log(root, `merge-queue: supervisor stopped (${status}): ${summaryText}`);
}
