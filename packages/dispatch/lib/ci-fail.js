import fs from 'node:fs';
import path from 'node:path';
import { gh } from './gh.js';
import { ensureDir, slotDir } from './paths.js';

const FAILED = new Set([
  'FAILURE',
  'CANCELLED',
  'TIMED_OUT',
  'STARTUP_FAILURE',
  'failure',
  'cancelled',
  'timed_out',
  'startup_failure',
]);
const INFRA_JOB_NAMES = /preflight|runner|setup|checkout|set up job|complete job|post /i;
const LEAF_FAILURE = new Set(['FAILURE', 'TIMED_OUT', 'failure', 'timed_out']);
// Actions names the registry/image login step "Initialize containers". A later
// always() summary (Static summary) can also be red because checkout never ran.
const PRE_WORK_STEP = /^(set up job|initialize containers)$/i;
const REPORT_STEP = /^(stop containers|complete job|static summary|post .+)$/i;

/**
 * @typedef {object} CiStep
 * @property {string} [name]
 * @property {string} [conclusion]
 */

/**
 * @typedef {object} CiJob
 * @property {string} [name]
 * @property {string} [conclusion]
 * @property {string} [status]
 * @property {CiStep[]} [steps]
 */

/**
 * @param {{ run?: { status?: string|null, conclusion?: string|null }, jobs?: CiJob[], baseRunJobs?: CiJob[] }} input
 * @returns {{ class: 'infra'|'inherited'|'own', failedChecks: string[], summary: string }}
 */
export function classifyQualityFailure({ run, jobs, baseRunJobs } = {}) {
  const list = Array.isArray(jobs) ? jobs : [];
  const failed = list.filter((job) => FAILED.has(String(job.conclusion || '')));
  const failedChecks = failed.map((job) => job.name).filter(Boolean);
  const leafFailed = failed.filter((job) => LEAF_FAILURE.has(String(job.conclusion || '')));

  if ((run?.status === 'completed' || run?.conclusion) && list.length === 0) {
    return {
      class: 'infra',
      failedChecks: [],
      summary: 'Quality run completed with no jobs.',
    };
  }

  if (failed.length === 0) {
    return {
      class: 'infra',
      failedChecks: [],
      summary: 'Quality run failed without a leaf job failure.',
    };
  }

  if (leafFailed.length === 0) {
    return {
      class: 'infra',
      failedChecks,
      summary: `Only startup/cancelled failures: ${failedChecks.join(', ') || '(unnamed)'}.`,
    };
  }

  const startup = leafFailed.some((job) => failedBeforeWork(job));
  const allInfraNamed = leafFailed.every(
    (job) => INFRA_JOB_NAMES.test(job.name || '') || failedBeforeWork(job),
  );
  if (allInfraNamed) {
    return {
      class: 'infra',
      failedChecks,
      summary: startup
        ? `Container startup failed before the job ran: ${failedChecks.join(', ')}.`
        : `Runner/preflight-only failures: ${failedChecks.join(', ')}.`,
    };
  }

  const baseFailed = new Set(
    (Array.isArray(baseRunJobs) ? baseRunJobs : [])
      .filter((job) => FAILED.has(String(job.conclusion || '')))
      .map((job) => job.name)
      .filter(Boolean),
  );
  if (
    baseFailed.size &&
    failedChecks.length &&
    failedChecks.every((name) => baseFailed.has(name))
  ) {
    return {
      class: 'inherited',
      failedChecks,
      summary: `Same failures as origin/main: ${failedChecks.join(', ')}.`,
    };
  }

  return {
    class: 'own',
    failedChecks,
    summary: `Own Quality failures: ${failedChecks.join(', ') || '(unnamed)'}.`,
  };
}

/**
 * The job never reached a product step. Missing steps stay unclassified so a
 * name-only check rollup does not hide a real failure.
 *
 * @param {CiJob} job
 */
export function failedBeforeWork(job) {
  const steps = Array.isArray(job?.steps) ? job.steps : [];
  if (!steps.length) {
    return false;
  }
  const failed = steps.filter((step) => LEAF_FAILURE.has(String(step.conclusion || '')));
  if (!failed.length || !failed.some((step) => PRE_WORK_STEP.test(step.name || ''))) {
    return false;
  }
  return failed.every(
    (step) => PRE_WORK_STEP.test(step.name || '') || REPORT_STEP.test(step.name || ''),
  );
}

/**
 * Leaf failures need step detail before they can be called container startup.
 *
 * @param {CiJob[]} jobs
 */
export function jobsNeedStepDetail(jobs) {
  return (Array.isArray(jobs) ? jobs : []).some((job) =>
    LEAF_FAILURE.has(String(job.conclusion || '')),
  );
}

/**
 * @param {CiJob[]} jobs
 * @param {CiJob[] | null | undefined} detailedJobs
 * @returns {CiJob[]}
 */
export function mergeJobSteps(jobs, detailedJobs) {
  const stepsByName = new Map(
    (Array.isArray(detailedJobs) ? detailedJobs : [])
      .filter((job) => job?.name)
      .map((job) => [job.name, Array.isArray(job.steps) ? job.steps : []]),
  );
  return (Array.isArray(jobs) ? jobs : []).map((job) => {
    if (!stepsByName.has(job.name)) {
      return job;
    }
    return { ...job, steps: stepsByName.get(job.name) };
  });
}

/**
 * @param {string} worktree
 */
export function ciFailurePath(worktree) {
  return path.join(slotDir(worktree), 'ci-failure.md');
}

/**
 * @param {string} worktree
 */
export function clearCiFailure(worktree) {
  const file = ciFailurePath(worktree);
  if (fs.existsSync(file)) {
    fs.unlinkSync(file);
  }
}

/**
 * Write a truncated failed-log excerpt for the agent fix prompt.
 *
 * @param {string} root
 * @param {string|number} runId
 * @param {{ worktree: string, maxBytes?: number, ghFn?: typeof gh }} opts
 * @returns {string}
 */
export function fetchCiFailureExcerpt(root, runId, opts) {
  const maxBytes = opts.maxBytes ?? 8 * 1024;
  const run = String(runId);
  let log = '';
  try {
    const call = opts.ghFn || gh;
    log = call(['run', 'view', run, '--log-failed'], {
      cwd: root,
      timeout: 120_000,
      attempts: 2,
    });
  } catch (err) {
    log = `(failed to fetch run log: ${err.message})`;
  }
  if (log.length > maxBytes) {
    log = `${log.slice(0, maxBytes)}\n\n… truncated …\n`;
  }
  ensureDir(slotDir(opts.worktree));
  const body = [`# CI failure for run ${run}`, '', '```', log || '(empty)', '```', ''].join('\n');
  fs.writeFileSync(ciFailurePath(opts.worktree), body);
  return body;
}

/**
 * @param {string} root
 * @param {string|number} runId
 * @param {{ ghFn?: typeof gh }} [opts]
 */
export function rerunFailedJobs(root, runId, opts = {}) {
  const call = opts.ghFn || gh;
  call(['run', 'rerun', String(runId), '--failed'], { cwd: root, timeout: 60_000 });
}

/**
 * Stable signature for "same failure twice → stronger model".
 *
 * @param {string[]} failedChecks
 */
export function failureSignature(failedChecks) {
  return [...(failedChecks || [])].map(String).sort().join('|');
}
