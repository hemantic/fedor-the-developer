import { execFileSync, spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { buildReviewPrompt } from './agent.js';
import { codexReviewModelId, ensureDir, slotDir } from './paths.js';

const RESOLVE_SCOPE_SCRIPT = '.agents/skills/review-changes/scripts/resolve-scope.sh';

/**
 * @param {string} worktree
 */
export function reviewDonePath(worktree) {
  return path.join(slotDir(worktree), 'review-done');
}

/**
 * @param {string} worktree
 * @param {string} [headSha]
 */
export function reviewDoneForHead(worktree, headSha) {
  const file = reviewDonePath(worktree);
  if (!fs.existsSync(file) || !headSha) {
    return false;
  }
  try {
    return fs.readFileSync(file, 'utf8').trim() === headSha;
  } catch {
    return false;
  }
}

/**
 * @param {string} worktree
 * @param {string} headSha
 */
export function markReviewDone(worktree, headSha) {
  ensureDir(slotDir(worktree));
  fs.writeFileSync(reviewDonePath(worktree), `${headSha}\n`);
}

/**
 * Current HEAD SHA, or empty string when git is unavailable.
 *
 * @param {string} worktree
 */
export function headSha(worktree) {
  try {
    return execFileSync('git', ['rev-parse', 'HEAD'], {
      cwd: worktree,
      encoding: 'utf8',
    }).trim();
  } catch {
    return '';
  }
}

/**
 * Codex binary for the review. launchd PATH does not include nvm, so prefer
 * the `codex` installed next to the node that is running the dispatcher.
 *
 * @param {NodeJS.ProcessEnv} [env]
 * @param {string} [execPath]
 */
export function resolveCodexBin(env = process.env, execPath = process.execPath) {
  const configured = env.DISPATCH_CODEX_BIN?.trim();
  if (configured) {
    return configured;
  }
  const sibling = path.join(path.dirname(execPath), 'codex');
  if (fs.existsSync(sibling)) {
    return sibling;
  }
  return 'codex';
}

/**
 * @param {string} bin
 * @param {NodeJS.ProcessEnv} [env]
 */
export function codexBinExists(bin, env = process.env) {
  if (path.isAbsolute(bin)) {
    return fs.existsSync(bin);
  }
  for (const dir of (env.PATH || '').split(path.delimiter)) {
    if (dir && fs.existsSync(path.join(dir, bin))) {
      return true;
    }
  }
  return false;
}

/**
 * @param {{ worktree: string, model: string, lastMessageFile: string }} opts
 */
export function codexReviewArgs(opts) {
  return [
    'exec',
    '--model',
    opts.model,
    '--cd',
    opts.worktree,
    '--dangerously-bypass-approvals-and-sandbox',
    '--color',
    'never',
    '--json',
    '--output-last-message',
    opts.lastMessageFile,
    '-',
  ];
}

/**
 * Detached `codex exec` for the autonomous review. Unsandboxed: the review
 * commits fixes and posts a GitHub comment, and launchd has no TTY to approve
 * those commands. Same trust boundary as the Cursor SDK agent.
 *
 * @param {{ worktree: string, prompt: string, model: string, bin?: string }} opts
 * @returns {{ pid: number, model: string }}
 */
export function spawnCodexReview(opts) {
  const bin = opts.bin || resolveCodexBin();
  if (!codexBinExists(bin)) {
    throw Object.assign(new Error(`Codex CLI not found at ${bin}`), { code: 'ENOENT' });
  }
  const dir = slotDir(opts.worktree);
  ensureDir(dir);
  const promptFile = path.join(dir, 'review-prompt.txt');
  const logFile = path.join(dir, 'review-codex.log');
  const lastMessageFile = path.join(dir, 'review-last.txt');
  fs.writeFileSync(promptFile, opts.prompt);
  const logFd = fs.openSync(logFile, 'a');
  const promptFd = fs.openSync(promptFile, 'r');
  const pathPrefix = [path.dirname(process.execPath)];
  if (path.isAbsolute(bin)) {
    pathPrefix.unshift(path.dirname(bin));
  }
  const env = {
    ...process.env,
    PATH: [...pathPrefix, process.env.PATH || ''].filter(Boolean).join(path.delimiter),
  };
  try {
    fs.writeSync(logFd, `\n--- codex review ${new Date().toISOString()} model=${opts.model} ---\n`);
    const child = spawn(
      bin,
      codexReviewArgs({
        worktree: opts.worktree,
        model: opts.model,
        lastMessageFile,
      }),
      {
        detached: true,
        stdio: [promptFd, logFd, logFd],
        cwd: opts.worktree,
        env,
      },
    );
    child.once('error', (err) => {
      fs.appendFileSync(logFile, `spawn error: ${err?.message || err}\n`);
    });
    child.unref();
    if (!child.pid) {
      throw new Error('Failed to spawn the Codex review');
    }
    return { pid: child.pid, model: opts.model };
  } finally {
    fs.closeSync(promptFd);
    fs.closeSync(logFd);
  }
}

/**
 * @param {string} worktree
 */
export function resolveSelfReviewScopeScript(worktree) {
  return path.join(worktree, RESOLVE_SCOPE_SCRIPT);
}

/**
 * @param {string} worktree
 * @param {(worktree: string, script: string) => string} [run]
 * @returns {{ ok: true, scope: string } | { ok: false, error: string }}
 */
export function resolveSelfReviewScope(worktree, run) {
  const script = resolveSelfReviewScopeScript(worktree);
  const exec =
    run ||
    ((cwd, scriptPath) =>
      execFileSync('bash', [scriptPath, 'self-review'], {
        cwd,
        encoding: 'utf8',
        stdio: ['ignore', 'pipe', 'pipe'],
      }));
  try {
    const out = exec(worktree, script);
    const line = out.split('\n').find((row) => row.startsWith('SCOPE='));
    const scope = line ? line.slice('SCOPE='.length).trim() : '';
    return { ok: true, scope };
  } catch (err) {
    const message =
      err instanceof Error
        ? err.message
        : typeof err === 'object' && err && 'stderr' in err
          ? String(/** @type {{ stderr?: Buffer }} */ (err).stderr || err)
          : String(err);
    return { ok: false, error: message };
  }
}

/**
 * Decide whether the tick should call `maybeSpawnReviewer` for this gate.
 *
 * @param {{
 *   phase: string,
 *   gate: string,
 *   phaseChanged: boolean,
 *   worktreeHead: string,
 *   reviewGreenSha?: string,
 * }} opts
 * @returns {{ eligible: boolean, greenSha?: string, entering?: boolean, reason?: string }}
 */
export function reviewSpawnEligibility(opts) {
  if (opts.phase !== 'review' || opts.gate !== 'green' || !opts.worktreeHead) {
    return { eligible: false, reason: 'not-review-green' };
  }
  if (opts.phaseChanged) {
    return { eligible: true, greenSha: opts.worktreeHead, entering: true };
  }
  if (!opts.reviewGreenSha) {
    return { eligible: true, greenSha: opts.worktreeHead, entering: true };
  }
  if (opts.worktreeHead !== opts.reviewGreenSha) {
    return { eligible: false, reason: 'head-moved' };
  }
  return { eligible: true, greenSha: opts.reviewGreenSha, entering: false };
}

/**
 * One-shot autonomous review on a green Quality SHA. Codex CLI, not an SDK chat.
 *
 * @param {{
 *   worktree: string,
 *   issue: number,
 *   title?: string,
 *   body?: string,
 *   head?: string,
 *   model?: string,
 *   bin?: string,
 *   spawn?: typeof spawnCodexReview,
 *   resolveScope?: (worktree: string) => { ok: true, scope: string } | { ok: false, error: string },
 * }} opts
 * @returns {{ started: boolean, pid?: number, model?: string, skipped?: string, error?: string }}
 */
export function maybeSpawnReviewer(opts) {
  const sha = opts.head !== undefined ? opts.head : headSha(opts.worktree);
  if (!sha) {
    return { started: false, skipped: 'no-head' };
  }
  if (reviewDoneForHead(opts.worktree, sha)) {
    return { started: false, skipped: 'already-done' };
  }

  const scopeFn = opts.resolveScope || ((wt) => resolveSelfReviewScope(wt));
  const scopeResult = scopeFn(opts.worktree);
  if (scopeResult.ok === false) {
    return {
      started: false,
      skipped: 'scope-failed',
      error: scopeResult.error,
    };
  }
  if (scopeResult.scope === 'empty') {
    markReviewDone(opts.worktree, sha);
    return { started: false, skipped: 'scope-empty' };
  }

  const reviewModel = opts.model || codexReviewModelId();
  const prompt = buildReviewPrompt({
    issue: opts.issue,
    title: opts.title,
    body: opts.body,
    headSha: sha,
    reviewModel,
  });

  const spawnReview = opts.spawn || spawnCodexReview;
  try {
    const launched = spawnReview({
      worktree: opts.worktree,
      prompt,
      model: reviewModel,
      bin: opts.bin,
    });
    // Marker is written up front so the next tick does not start a second review
    // while this one is still running and CI is in flight.
    markReviewDone(opts.worktree, sha);
    return { started: true, pid: launched.pid, model: reviewModel };
  } catch (err) {
    const missing = err?.code === 'ENOENT';
    return {
      started: false,
      skipped: missing ? 'codex-missing' : 'spawn-failed',
      error: err?.message || String(err),
      model: reviewModel,
    };
  }
}
