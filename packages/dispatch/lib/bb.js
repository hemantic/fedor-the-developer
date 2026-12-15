/**
 * Thin CLI wrapper around the local `bb` binary (getbb.app).
 * No npm dependency on bb-app — every call is `execFile` + `--json`.
 */
import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { acquireLockAt } from './lock.js';
import {
  appName,
  bbAdapterConfig,
  bbProjectCachePath,
  bbProjectLockPath,
  ensureDir,
  repoRoot,
} from './paths.js';

/** Thread statuses that mean the turn is still in progress for dispatch. */
export const BB_RUNNING_STATUSES = new Set([
  'active',
  'starting',
  'provisioning',
  'turn-starting',
  'interaction',
  'stopping',
]);

/**
 * Resolve the bb binary. Prefer FEDOR_BB_COMMAND, then configured command on
 * PATH / absolute path, then `bb` on PATH, then ~/.bb/bin/bb.
 *
 * @param {{
 *   command?: string,
 *   env?: NodeJS.ProcessEnv,
 *   home?: string,
 *   which?: (bin: string) => string | null,
 *   existsSync?: (p: string) => boolean,
 * }} [opts]
 */
export function resolveBbBin(opts = {}) {
  const env = opts.env || process.env;
  if (env.FEDOR_BB_COMMAND?.trim()) {
    return env.FEDOR_BB_COMMAND.trim();
  }
  const which = opts.which || whichOnPath;
  const exists = opts.existsSync || fs.existsSync;
  const home = opts.home || os.homedir();
  const configured = (opts.command || 'bb').trim() || 'bb';
  const fallback = path.join(home, '.bb', 'bin', 'bb');

  /** @type {string[]} */
  const candidates = [];
  if (configured !== 'bb') {
    candidates.push(configured);
  }
  const fromPath = which('bb');
  if (fromPath) {
    candidates.push(fromPath);
  }
  candidates.push(fallback);

  for (const candidate of candidates) {
    if (!candidate) {
      continue;
    }
    if (path.isAbsolute(candidate) || candidate.includes(path.sep)) {
      if (exists(candidate)) {
        return candidate;
      }
      continue;
    }
    const resolved = which(candidate);
    if (resolved) {
      return resolved;
    }
  }
  return configured;
}

/**
 * @param {string} bin
 * @returns {string | null}
 */
function whichOnPath(bin) {
  try {
    const out = execFileSync('which', [bin], { encoding: 'utf8' }).trim();
    return out || null;
  } catch {
    return null;
  }
}

/**
 * @param {string} [root]
 */
export function bbEnv(root = repoRoot()) {
  const cfg = bbAdapterConfig(root);
  const env = { ...process.env };
  if (cfg.serverUrl) {
    env.BB_SERVER_URL = cfg.serverUrl;
  }
  return env;
}

/**
 * @param {string[]} args
 * @param {{
 *   root?: string,
 *   bin?: string,
 *   env?: NodeJS.ProcessEnv,
 *   timeout?: number,
 *   input?: string,
 * }} [opts]
 */
export function bb(args, opts = {}) {
  const root = opts.root || repoRoot();
  const cfg = bbAdapterConfig(root);
  const bin = opts.bin || resolveBbBin({ command: cfg.command, env: opts.env || process.env });
  const env = opts.env || bbEnv(root);
  const result = spawnSync(bin, args, {
    encoding: 'utf8',
    maxBuffer: 10 * 1024 * 1024,
    timeout: opts.timeout ?? 60_000,
    env,
    input: opts.input,
  });
  if (result.error) {
    const code = /** @type {NodeJS.ErrnoException} */ (result.error).code;
    if (code === 'ENOENT') {
      throw new Error(`bb binary not found (${bin})`);
    }
    throw result.error;
  }
  const stdout = (result.stdout || '').trim();
  const stderr = (result.stderr || '').trim();
  if (result.status !== 0) {
    let message = stderr || stdout || `bb ${args.join(' ')} failed`;
    try {
      const parsed = JSON.parse(stdout);
      if (parsed?.ok === false && parsed?.error) {
        const err = parsed.error;
        message = [err.code, err.message, err.hint].filter(Boolean).join(': ');
      }
    } catch {
      // keep message
    }
    if (/server_unreachable|ECONNREFUSED|not answer/i.test(`${message}\n${stderr}`)) {
      throw new Error(`bb server unreachable: ${message}`);
    }
    throw new Error(message);
  }
  return stdout;
}

/**
 * @param {string[]} args
 * @param {{ root?: string, bin?: string, env?: NodeJS.ProcessEnv, timeout?: number }} [opts]
 */
export function bbJson(args, opts = {}) {
  const out = bb(args.includes('--json') ? args : [...args, '--json'], opts);
  if (!out) {
    return null;
  }
  return JSON.parse(out);
}

/**
 * Map a BB thread status onto the dispatch run-meta status set.
 *
 * @param {string | null | undefined} status
 * @returns {'running'|'finished'|'error'|'cancelled'|'unknown'}
 */
export function mapBbThreadStatus(status) {
  if (!status) {
    return 'unknown';
  }
  if (BB_RUNNING_STATUSES.has(status)) {
    return 'running';
  }
  if (status === 'idle') {
    return 'finished';
  }
  if (status === 'error') {
    return 'error';
  }
  if (status === 'cancelled' || status === 'canceled') {
    return 'cancelled';
  }
  return 'unknown';
}

/**
 * Build argv for `bb thread spawn` (without the binary name).
 *
 * @param {{
 *   projectId: string,
 *   worktree: string,
 *   promptFile: string,
 *   provider: string,
 *   permissionMode?: string,
 *   model?: string,
 *   title?: string,
 * }} opts
 */
export function buildSpawnArgs(opts) {
  if (!opts.provider?.trim()) {
    throw new Error('adapters.agent.bb.provider is required when kind is bb');
  }
  /** @type {string[]} */
  const args = [
    'thread',
    'spawn',
    '--project',
    opts.projectId,
    '--provider',
    opts.provider.trim(),
    '--environment',
    opts.worktree,
    '--permission-mode',
    opts.permissionMode || 'full',
    '--prompt-file',
    opts.promptFile,
    '--json',
  ];
  if (opts.model?.trim()) {
    args.push('--model', opts.model.trim());
  }
  if (opts.title?.trim()) {
    args.push('--title', opts.title.trim());
  }
  return args;
}

/**
 * Build argv for `bb thread tell`.
 *
 * @param {{ threadId: string, messageFile: string, model?: string, permissionMode?: string }} opts
 */
export function buildTellArgs(opts) {
  /** @type {string[]} */
  const args = [
    'thread',
    'tell',
    opts.threadId,
    '--message-file',
    opts.messageFile,
    '--mode',
    'auto',
    '--json',
  ];
  if (opts.model?.trim()) {
    args.push('--model', opts.model.trim());
  }
  if (opts.permissionMode?.trim()) {
    args.push('--permission-mode', opts.permissionMode.trim());
  }
  return args;
}

/**
 * Normalize a filesystem path for comparing project sources.
 *
 * @param {string} p
 */
export function normalizeFsPath(p) {
  return path.resolve(p).replace(/\/+$/, '');
}

/**
 * Find a project whose default (or any) source path matches `repoPath`.
 *
 * @param {any[]} projects
 * @param {string} repoPath
 * @returns {string | null}
 */
export function findProjectIdByRoot(projects, repoPath) {
  const want = normalizeFsPath(repoPath);
  for (const project of projects || []) {
    const sources = project.sources || [];
    for (const source of sources) {
      if (source?.path && normalizeFsPath(source.path) === want) {
        return project.id || null;
      }
    }
  }
  return null;
}

/**
 * Ensure a BB project for the main checkout. Caches the id under dispatch home.
 *
 * @param {{
 *   root?: string,
 *   repoPath?: string,
 *   name?: string,
 *   projectId?: string,
 *   bbJson?: typeof bbJson,
 *   bb?: typeof bb,
 * }} [opts]
 * @returns {string}
 */
export function ensureBbProject(opts = {}) {
  const root = opts.root || repoRoot();
  const cfg = bbAdapterConfig(root);
  if (opts.projectId?.trim() || cfg.projectId?.trim()) {
    return (opts.projectId || cfg.projectId).trim();
  }

  const cacheFile = bbProjectCachePath(root);
  if (fs.existsSync(cacheFile)) {
    try {
      const cached = JSON.parse(fs.readFileSync(cacheFile, 'utf8'));
      if (cached?.projectId) {
        return cached.projectId;
      }
    } catch {
      // recreate
    }
  }

  const release = acquireLockAt(bbProjectLockPath(root), { waitMs: 30_000 });
  try {
    if (fs.existsSync(cacheFile)) {
      try {
        const cached = JSON.parse(fs.readFileSync(cacheFile, 'utf8'));
        if (cached?.projectId) {
          return cached.projectId;
        }
      } catch {
        // recreate
      }
    }

    const runJson = opts.bbJson || bbJson;
    const repoPath = path.resolve(opts.repoPath || root);
    const projects = runJson(['project', 'list'], { root }) || [];
    const existing = findProjectIdByRoot(Array.isArray(projects) ? projects : [], repoPath);
    if (existing) {
      writeBbProjectCache(root, existing, repoPath);
      return existing;
    }

    const name = opts.name || appName(root);
    const created = runJson(
      ['project', 'create', '--name', name, '--root', repoPath, '--json'],
      { root },
    );
    const id = created?.id;
    if (!id) {
      throw new Error('bb project create returned no id');
    }
    writeBbProjectCache(root, id, repoPath);
    return id;
  } finally {
    release();
  }
}

/**
 * @param {string} root
 * @param {string} projectId
 * @param {string} repoPath
 */
function writeBbProjectCache(root, projectId, repoPath) {
  ensureDir(path.dirname(bbProjectCachePath(root)));
  const file = bbProjectCachePath(root);
  const tmp = `${file}.tmp-${process.pid}`;
  fs.writeFileSync(
    tmp,
    `${JSON.stringify({ projectId, repoPath: normalizeFsPath(repoPath), at: new Date().toISOString() }, null, 2)}\n`,
  );
  fs.renameSync(tmp, file);
}

/**
 * @param {string} threadId
 * @param {{ root?: string }} [opts]
 */
export function showBbThread(threadId, opts = {}) {
  return bbJson(['thread', 'show', threadId, '--json'], opts);
}

/**
 * @param {string} threadId
 * @param {{ root?: string }} [opts]
 */
export function stopBbThread(threadId, opts = {}) {
  if (!threadId) {
    return null;
  }
  try {
    return bbJson(['thread', 'stop', threadId, '--json'], opts);
  } catch (err) {
    // Best effort: already stopped / unknown thread.
    if (/not found|already|no runtime/i.test(err.message || '')) {
      return null;
    }
    throw err;
  }
}

/**
 * Pull a human-readable error from a thread show payload.
 *
 * @param {any} show
 */
export function bbThreadErrorMessage(show) {
  const failed = show?.failedTurn || show?.thread?.failedTurn;
  if (failed?.message) {
    return String(failed.message);
  }
  if (failed?.reason) {
    return String(failed.reason);
  }
  const status = show?.thread?.status || show?.status;
  return status === 'error' ? 'bb thread status error' : '';
}

/**
 * Convert bb thread log events into chat-like messages for `cli.js chat`.
 *
 * @param {any[]} events
 * @returns {Array<{ type: string, text: string }>}
 */
export function messagesFromBbLog(events) {
  /** @type {Array<{ type: string, text: string }>} */
  const out = [];
  for (const event of events || []) {
    const data = event?.data || {};
    const type = event?.type || 'event';
    let text = '';
    if (typeof data.text === 'string') {
      text = data.text;
    } else if (typeof data.message === 'string') {
      text = data.message;
    } else if (typeof data.content === 'string') {
      text = data.content;
    } else if (Array.isArray(data.content)) {
      text = data.content
        .map((part) => (typeof part === 'string' ? part : part?.text || ''))
        .filter(Boolean)
        .join('\n');
    } else if (typeof data.prompt === 'string') {
      text = data.prompt;
    } else if (data.output != null) {
      text = typeof data.output === 'string' ? data.output : JSON.stringify(data.output, null, 2);
    }
    if (!text) {
      continue;
    }
    const role =
      /user|prompt|human|input/i.test(type) || data.role === 'user'
        ? 'user'
        : /assistant|agent|output|response/i.test(type) || data.role === 'assistant'
          ? 'assistant'
          : type;
    out.push({ type: role, text });
  }
  return out;
}

/**
 * @param {string} threadId
 * @param {{ root?: string, limit?: number }} [opts]
 */
export function readBbThreadMessages(threadId, opts = {}) {
  const limit = opts.limit ?? 200;
  const events = bbJson(['thread', 'log', threadId, '--json', '--limit', String(limit)], opts);
  return messagesFromBbLog(Array.isArray(events) ? events : []);
}

/**
 * Best-effort transcript tail for handoff.
 *
 * @param {{ threadId: string, root?: string, maxChars?: number }} opts
 */
export function bbTranscriptTail(opts) {
  try {
    const messages = readBbThreadMessages(opts.threadId, {
      root: opts.root,
      limit: 50,
    });
    const text = messages.map((m) => `${m.type}: ${m.text}`).join('\n\n');
    const max = opts.maxChars ?? 8000;
    return text.slice(-max);
  } catch (err) {
    return `(transcript unavailable: ${err.message})`;
  }
}
