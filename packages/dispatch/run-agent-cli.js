#!/usr/bin/env node
/**
 * Detached agent run via a CLI binary (default: `cursor`).
 *
 * Usage:
 *   node run-agent-cli.js --worktree PATH --prompt-file FILE --meta-file FILE [--command BIN] [--agent-id ID]
 */
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import { agentCliCommand } from './lib/paths.js';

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
  const worktree = requireArg('--worktree');
  const promptFile = requireArg('--prompt-file');
  const metaFile = requireArg('--meta-file');
  const existingId = arg('--agent-id');
  const command = arg('--command') || agentCliCommand() || 'cursor';
  const prompt = fs.readFileSync(promptFile, 'utf8');
  const startedAt = new Date().toISOString();
  const agentId = existingId || `cli-${process.pid}`;
  const runId = `cli-run-${process.pid}`;

  const runningMeta = () => ({
    agentId,
    runId,
    status: 'running',
    pid: process.pid,
    startedAt,
    heartbeatAt: new Date().toISOString(),
    kind: 'cursor-cli',
    command,
  });
  writeMeta(metaFile, runningMeta());
  const heartbeat = setInterval(() => writeMeta(metaFile, runningMeta()), 30_000);
  heartbeat.unref?.();

  // Heuristic argv for Cursor agent CLI; override via FEDOR_AGENT_ARGS (JSON array).
  let extraArgs = ['agent', '--print', prompt];
  if (process.env.FEDOR_AGENT_ARGS) {
    try {
      extraArgs = JSON.parse(process.env.FEDOR_AGENT_ARGS);
    } catch {
      // keep default
    }
  }

  const child = spawn(command, extraArgs, {
    cwd: worktree,
    stdio: ['ignore', 'pipe', 'pipe'],
    env: process.env,
  });

  let stderr = '';
  child.stderr?.on('data', (chunk) => {
    stderr += chunk.toString();
  });

  const code = await new Promise((resolve) => {
    child.on('exit', (c) => resolve(c ?? 1));
    child.on('error', (err) => {
      stderr += err.message;
      resolve(1);
    });
  });

  clearInterval(heartbeat);
  if (code === 0) {
    writeMeta(metaFile, {
      agentId,
      runId,
      status: 'finished',
      pid: process.pid,
      startedAt,
      kind: 'cursor-cli',
    });
    process.exit(0);
  }
  writeMeta(metaFile, {
    agentId,
    runId,
    status: 'error',
    error: stderr.trim() || `CLI agent exited with ${code}`,
    pid: process.pid,
    startedAt,
    kind: 'cursor-cli',
  });
  process.exit(1);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
