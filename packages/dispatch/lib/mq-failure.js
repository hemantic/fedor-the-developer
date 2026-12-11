import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { classifyQualityFailure, failureSignature, fetchCiFailureExcerpt } from './ci-fail.js';
import { ghJson } from './gh.js';
import { ensureDir, slotDir } from './paths.js';

export const MERGE_QUEUE_FAILURE_FILE = 'mq-failure.md';
export const QUALITY_WORKFLOW = 'Quality';

const FORMAT_LOG =
  /\b(pint|prettier|rector|php-cs-fixer|style issue|code style|format check|FORMAT_FAILED)\b/i;

const ADVISORY_LOG =
  /\b(audit-php|composer audit|security advisory|advisories found|PKSA-|GHSA-)\b/i;

/**
 * @param {string} root
 * @param {string|number} runId
 * @returns {import('./ci-fail.js').CiJob[]}
 */
export function fetchQualityRunJobs(root, runId) {
  try {
    const detail = ghJson(['run', 'view', String(runId), '--json', 'jobs,status,conclusion'], {
      cwd: root,
    });
    const jobs = Array.isArray(detail?.jobs) ? detail.jobs : [];
    return jobs.map((job) => ({
      name: job.name,
      status: job.status,
      conclusion: job.conclusion,
    }));
  } catch {
    return [];
  }
}

/**
 * @param {string} root
 * @returns {import('./ci-fail.js').CiJob[]}
 */
export function fetchMainQualityRunJobs(root) {
  try {
    const listed = ghJson(
      [
        'run',
        'list',
        '--branch',
        'main',
        '--workflow',
        QUALITY_WORKFLOW,
        '--limit',
        '5',
        '--json',
        'databaseId,status,conclusion',
      ],
      { cwd: root },
    );
    const rows = Array.isArray(listed) ? listed : [];
    const completedFailed = rows.find(
      (run) =>
        String(run.status || '').toLowerCase() === 'completed' &&
        String(run.conclusion || '').toLowerCase() === 'failure',
    );
    const picked = completedFailed || rows[0];
    if (!picked?.databaseId) {
      return [];
    }
    return fetchQualityRunJobs(root, picked.databaseId);
  } catch {
    return [];
  }
}

/**
 * @param {{
 *   run?: { status?: string|null, conclusion?: string|null },
 *   jobs?: import('./ci-fail.js').CiJob[],
 *   baseRunJobs?: import('./ci-fail.js').CiJob[],
 *   logExcerpt?: string,
 * }} input
 */
export function classifyMergeQueueFailure(input) {
  const classification = classifyQualityFailure(input);
  const log = String(input.logExcerpt || '');
  const staticSummaryOnly =
    classification.failedChecks.length === 1 &&
    /^static summary$/i.test(classification.failedChecks[0] || '');
  if (staticSummaryOnly && log) {
    if (/\baudit-php\b/i.test(log)) {
      return {
        ...classification,
        failedChecks: ['Static / audit-php'],
        summary: 'Static failed inside audit-php (see log).',
      };
    }
    if (FORMAT_LOG.test(log)) {
      return {
        ...classification,
        failedChecks: ['Static / format'],
        summary: 'Static failed on formatting (see log).',
      };
    }
  }
  return classification;
}

/**
 * @param {{ failedChecks?: string[], logExcerpt?: string }} input
 */
export function looksAdvisoryFailure(input) {
  if (ADVISORY_LOG.test(String(input.logExcerpt || ''))) {
    return true;
  }
  const checks = input.failedChecks || [];
  return checks.some((name) => /audit-php/i.test(name) || /advisory/i.test(name));
}

/**
 * @param {{ failedChecks?: string[], logExcerpt?: string }} input
 */
export function looksFormatFailure(input) {
  if (looksAdvisoryFailure(input)) {
    return false;
  }
  if (FORMAT_LOG.test(String(input.logExcerpt || ''))) {
    return true;
  }
  const checks = input.failedChecks || [];
  return checks.some((name) => FORMAT_LOG.test(name) || /^static \/ format$/i.test(name));
}

/**
 * Files changed on the candidate since origin/main.
 *
 * @param {string} worktree
 * @param {string} mainSha
 */
export function batchDiffFromMain(worktree, mainSha) {
  if (!worktree || !mainSha || !fs.existsSync(worktree)) {
    return { files: [], touchesLockfile: false, touchesComposerJson: false };
  }
  try {
    const out = execFileSync('git', ['diff', '--name-only', `${mainSha}..HEAD`], {
      cwd: worktree,
      encoding: 'utf8',
      timeout: 60_000,
    }).trim();
    const files = out ? out.split('\n').filter(Boolean) : [];
    return {
      files,
      touchesLockfile: files.includes('composer.lock'),
      touchesComposerJson: files.includes('composer.json'),
    };
  } catch {
    return { files: [], touchesLockfile: false, touchesComposerJson: false };
  }
}

/**
 * Whether bisecting the batch is unlikely to help because main already fails the
 * same way or the batch did not touch dependency lockfiles.
 *
 * @param {{
 *   classification: { class: string, failedChecks: string[] },
 *   batchDiff: ReturnType<typeof batchDiffFromMain>,
 *   mainQualityFailed: boolean,
 *   advisoryFailure?: boolean,
 * }} input
 */
export function failureSharedWithMain(input) {
  const { classification, batchDiff, mainQualityFailed, advisoryFailure } = input;
  if (advisoryFailure && !batchDiff.touchesLockfile && !batchDiff.touchesComposerJson) {
    return true;
  }
  if (classification.class === 'inherited') {
    return !batchDiff.touchesLockfile && !batchDiff.touchesComposerJson;
  }
  if (!mainQualityFailed) {
    return false;
  }
  if (batchDiff.touchesLockfile || batchDiff.touchesComposerJson) {
    return false;
  }
  return true;
}

/**
 * @param {string} root
 * @param {string} mainSha
 */
export function mainQualityCurrentlyFailed(root, mainSha) {
  try {
    const rows = ghJson(
      [
        'run',
        'list',
        '--branch',
        'main',
        '--commit',
        mainSha,
        '--workflow',
        QUALITY_WORKFLOW,
        '--limit',
        '3',
        '--json',
        'status,conclusion',
      ],
      { cwd: root },
    );
    const list = Array.isArray(rows) ? rows : [];
    return list.some(
      (run) =>
        String(run.status || '').toLowerCase() === 'completed' &&
        String(run.conclusion || '').toLowerCase() === 'failure',
    );
  } catch {
    return false;
  }
}

/**
 * @param {string} root
 * @param {{
 *   run: { id?: number, status?: string|null, conclusion?: string|null },
 *   worktree?: string,
 *   mainSha?: string|null,
 * }} ctx
 */
export function analyzeMergeQueueFailure(root, ctx) {
  const worktree = ctx.worktree;
  if (!worktree) {
    throw new Error('analyzeMergeQueueFailure requires ctx.worktree');
  }
  const runId = ctx.run?.id;
  const jobs = runId ? fetchQualityRunJobs(root, runId) : [];
  const baseRunJobs = fetchMainQualityRunJobs(root);
  const logExcerpt =
    runId && worktree ? fetchCiFailureExcerpt(root, runId, { worktree, maxBytes: 16 * 1024 }) : '';
  const classification = classifyMergeQueueFailure({
    run: { status: ctx.run.status, conclusion: ctx.run.conclusion },
    jobs,
    baseRunJobs,
    logExcerpt,
  });
  const advisoryFailure = looksAdvisoryFailure({
    logExcerpt,
    failedChecks: classification.failedChecks,
  });
  const mainSha = ctx.mainSha || null;
  const batchDiff = mainSha
    ? batchDiffFromMain(worktree, mainSha)
    : batchDiffFromMain(worktree, 'origin/main');
  const mainFailed = mainSha ? mainQualityCurrentlyFailed(root, mainSha) : false;
  const shared = failureSharedWithMain({
    classification,
    batchDiff,
    mainQualityFailed: mainFailed || classification.class === 'inherited',
    advisoryFailure,
  });
  return {
    classification,
    jobs,
    baseRunJobs,
    logExcerpt,
    batchDiff,
    mainSha,
    shared,
    advisoryFailure,
    signature: failureSignature(classification.failedChecks),
  };
}

/**
 * Persist failure context for the supervisor prompt.
 *
 * @param {string} worktree
 * @param {Record<string, unknown>} ctx
 */
export function writeMergeQueueFailureBrief(worktree, ctx) {
  ensureDir(slotDir(worktree));
  const file = path.join(slotDir(worktree), MERGE_QUEUE_FAILURE_FILE);
  const lines = [
    '# Merge-queue Quality failure',
    '',
    `- Candidate SHA: ${ctx.candidateSha || '(unknown)'}`,
    `- origin/main: ${ctx.mainSha || '(unknown)'}`,
    ctx.qualityRunId ? `- Quality run: ${ctx.qualityRunId}` : null,
    `- Classification: ${ctx.failureClass || '(unknown)'}`,
    ctx.failureSummary ? `- Summary: ${ctx.failureSummary}` : null,
    ctx.signature ? `- Signature: ${ctx.signature}` : null,
    ctx.shared ? '- Shared with main: yes (do not bisect the batch)' : '- Shared with main: no',
    ctx.advisoryFailure ? '- Failure kind: composer audit / advisory (not format drift)' : null,
    '',
    '## Batch diff vs origin/main',
    '',
    ...(Array.isArray(ctx.batchFiles) && ctx.batchFiles.length
      ? ctx.batchFiles.map((f) => `- ${f}`)
      : ['- (no file diff)']),
    '',
    '## Failed log excerpt',
    '',
    '```',
    String(ctx.logExcerpt || '(empty)'),
    '```',
    '',
  ].filter((line) => line != null);
  fs.writeFileSync(file, lines.join('\n'));
}

/**
 * @param {string} worktree
 * @param {string} root
 * @param {number[]} issues
 * @param {{ timeoutMs?: number }} [opts]
 */
export function attemptFormatRepair(worktree, root, issues, opts = {}) {
  const timeoutMs = opts.timeoutMs ?? 20 * 60 * 1000;
  const prefix = issues.length ? `#${issues[0]} ` : '';
  const run = spawnSync('make', ['format'], {
    cwd: worktree,
    encoding: 'utf8',
    timeout: timeoutMs,
    env: process.env,
  });
  if (run.error || run.signal) {
    return {
      attempted: true,
      hadDiff: false,
      error: run.error?.message || `make format killed (${run.signal || 'timeout'})`,
    };
  }
  if (run.status !== 0) {
    return {
      attempted: true,
      hadDiff: false,
      error: String(run.stderr || run.stdout || 'make format failed').slice(0, 500),
    };
  }
  const status = execFileSync('git', ['status', '--porcelain'], {
    cwd: worktree,
    encoding: 'utf8',
    timeout: 60_000,
  }).trim();
  if (!status) {
    return { attempted: true, hadDiff: false };
  }
  execFileSync('git', ['add', '-A'], { cwd: worktree, timeout: 60_000 });
  execFileSync('git', ['commit', '-m', `${prefix}merge-queue: format candidate`], {
    cwd: worktree,
    timeout: 60_000,
  });
  const push = spawnSync('git', ['push', 'origin', `HEAD:refs/heads/merge-queue`], {
    cwd: worktree,
    encoding: 'utf8',
    env: { ...process.env, ALLOW_MAIN_PUSH: '0' },
    timeout: 120_000,
  });
  if (push.status !== 0) {
    return {
      attempted: true,
      hadDiff: true,
      error: String(push.stderr || push.stdout || 'push failed').slice(0, 500),
    };
  }
  const newSha = execFileSync('git', ['rev-parse', 'HEAD'], {
    cwd: worktree,
    encoding: 'utf8',
    timeout: 30_000,
  }).trim();
  return { attempted: true, hadDiff: true, newSha };
}
