#!/usr/bin/env node
/**
 * Detached Claude Code turn. Spawned so the dispatcher tick can exit.
 *
 * Usage:
 *   node run-agent-claude.js --worktree PATH --prompt-file FILE --meta-file FILE
 *     [--agent-id SESSION] [--prompt-kind KIND] [--stage STAGE] [--issue N] [--root REPO]
 *
 * Writes the same run-meta.json shape as run-agent.js. agentId is the Claude
 * session id (`--session-id` on a new chat, `--resume` on a follow-up).
 * Cursor catalog model ids are ignored; the model is adapters.agent.claude.model.
 */
import { spawn } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { buildClaudePrintArgs, parseClaudeStreamLine, resolveClaudeBin } from './lib/claude.js';
import { claudeAdapterConfig, repoRoot } from './lib/paths.js';

function arg(name) {
  const idx = process.argv.indexOf(name);
  if (idx === -1) {
    return null;
  }
  return process.argv[idx + 1] ?? null;
}

function requireArg(name) {
  const v = arg(name);
  if (!v) {
    console.error(`Missing ${name}`);
    process.exit(1);
  }
  return v;
}

function writeMeta(file, data) {
  const tmp = `${file}.tmp-${process.pid}`;
  fs.writeFileSync(tmp, `${JSON.stringify(data, null, 2)}\n`);
  fs.renameSync(tmp, file);
}

async function main() {
  process.env.DISPATCH_SDK_RUN = '1';
  const worktree = path.resolve(requireArg('--worktree'));
  const promptFile = requireArg('--prompt-file');
  const metaFile = requireArg('--meta-file');
  const existingId = arg('--agent-id');
  const promptKind = arg('--prompt-kind') || null;
  const stage = arg('--stage') || promptKind || null;
  const issueRaw = arg('--issue');
  const issue = issueRaw != null ? Number(issueRaw) : null;
  const root = path.resolve(arg('--root') || repoRoot());
  const cfg = claudeAdapterConfig(root);
  const model = (cfg.model || '').trim();
  let sessionId = existingId || crypto.randomUUID();
  const startedAt = new Date().toISOString();

  const base = () => ({
    agentId: sessionId,
    runId: sessionId,
    pid: process.pid,
    startedAt,
    kind: 'claude-code',
    model: model || undefined,
    ...(promptKind ? { prompt: promptKind } : {}),
    ...(stage ? { stage } : {}),
    ...(Number.isInteger(issue) ? { issue } : {}),
  });

  const bin = resolveClaudeBin({ command: cfg.command, env: process.env });
  if (!bin) {
    writeMeta(metaFile, {
      ...base(),
      status: 'error',
      error: `claude binary not found (${cfg.command || 'claude'})`,
    });
    process.exit(1);
  }

  const prompt = fs.readFileSync(promptFile, 'utf8');
  const args = buildClaudePrintArgs({
    sessionId: existingId ? undefined : sessionId,
    resumeId: existingId || undefined,
    model: model || undefined,
    permissionMode: cfg.permissionMode,
  });

  let settled = false;
  /** @type {{ ok?: boolean, error?: string, usage?: { input?: number, output?: number } | null } | null} */
  let result = null;
  let stderr = '';

  const runningMeta = () => ({
    ...base(),
    status: 'running',
    heartbeatAt: new Date().toISOString(),
  });

  const child = spawn(bin, args, {
    cwd: worktree,
    stdio: ['pipe', 'pipe', 'pipe'],
    env: process.env,
  });

  /** @type {number | null} */
  let code = null;
  /** @type {Error | null} */
  let spawnError = null;
  const exited = new Promise((resolve, reject) => {
    child.on('error', reject);
    child.on('close', (exitCode) => resolve(exitCode ?? 1));
  });

  child.stderr?.on('data', (chunk) => {
    stderr = (stderr + chunk.toString()).slice(-4000);
  });
  child.stdin?.on('error', () => {});

  let buffer = '';
  let announced = false;
  /**
   * @param {string} line
   */
  const handleLine = (line) => {
    const parsed = parseClaudeStreamLine(line);
    if (!parsed) {
      return;
    }
    if (parsed.sessionId) {
      sessionId = parsed.sessionId;
    }
    if (parsed.done) {
      result = parsed;
    }
    if (!announced && (parsed.sessionId || parsed.done)) {
      announced = true;
      writeMeta(metaFile, runningMeta());
    }
  };
  child.stdout?.on('data', (chunk) => {
    buffer += chunk.toString();
    let nl = buffer.indexOf('\n');
    while (nl >= 0) {
      handleLine(buffer.slice(0, nl));
      buffer = buffer.slice(nl + 1);
      nl = buffer.indexOf('\n');
    }
  });

  child.stdin?.end(prompt);

  const heartbeat = setInterval(() => {
    if (!settled && announced) {
      writeMeta(metaFile, runningMeta());
    }
  }, 30_000);
  heartbeat.unref?.();

  try {
    code = await exited;
    if (buffer.trim()) {
      handleLine(buffer);
      buffer = '';
    }
  } catch (err) {
    spawnError = err;
  } finally {
    settled = true;
    clearInterval(heartbeat);
  }

  const finishedAt = new Date().toISOString();
  if (spawnError) {
    const missing = /** @type {NodeJS.ErrnoException} */ (spawnError).code === 'ENOENT';
    writeMeta(metaFile, {
      ...base(),
      status: 'error',
      error: missing ? `claude binary not found (${bin})` : spawnError.message,
      finishedAt,
    });
    process.exitCode = 2;
    return;
  }

  const failed = (result && result.ok === false) || code !== 0;
  const error = failed ? result?.error || stderr.trim() || `claude exited ${code}` : '';
  writeMeta(metaFile, {
    ...base(),
    status: failed ? 'error' : 'finished',
    ...(error ? { error } : {}),
    finishedAt,
    ...(result?.usage ? { usage: result.usage } : {}),
  });
  if (failed) {
    process.exitCode = 2;
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
