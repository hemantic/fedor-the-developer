#!/usr/bin/env node
/**
 * Long-lived local SDK run. Spawned detached by the dispatcher so tick can exit.
 *
 * Usage:
 *   node run-agent.js --worktree PATH --prompt-file FILE [--agent-id ID] --meta-file FILE
 *     [--model ID] [--prompt-kind KIND] [--stage STAGE] [--issue N]
 *
 * Writes { agentId, runId, status, prompt, model, startedAt, finishedAt, usage? }
 * to meta-file when the run starts and again when it ends.
 */
import fs from 'node:fs';
import { Agent } from '@cursor/sdk';
import { modelId } from './lib/paths.js';
import { extractUsage } from './lib/run-usage.js';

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
  // Shells this run starts inherit the flag. `cli.js handoff` refuses it,
  // so the SDK agent cannot take its own slot by following issue-worker.
  process.env.DISPATCH_SDK_RUN = '1';
  const worktree = requireArg('--worktree');
  const promptFile = requireArg('--prompt-file');
  const metaFile = requireArg('--meta-file');
  const existingId = arg('--agent-id');
  const model = arg('--model') || modelId();
  const promptKind = arg('--prompt-kind') || null;
  const stage = arg('--stage') || promptKind || null;
  const issueRaw = arg('--issue');
  const issue = issueRaw != null ? Number(issueRaw) : null;
  const apiKey = process.env.CURSOR_API_KEY?.trim();
  if (!apiKey) {
    writeMeta(metaFile, { status: 'error', error: 'CURSOR_API_KEY is not set' });
    process.exit(1);
  }

  const prompt = fs.readFileSync(promptFile, 'utf8');
  // `project` is the worktree. `user` is this machine's ~/.cursor/ layer
  // (user rules, user skills, ~/.cursor/mcp.json).
  const local = { cwd: worktree, settingSources: ['project', 'user'] };

  const agent = existingId
    ? await Agent.resume(existingId, {
        apiKey,
        model: { id: model },
        local,
      })
    : await Agent.create({
        apiKey,
        model: { id: model },
        local,
      });

  const run = await agent.send(prompt);
  const startedAt = new Date().toISOString();
  let settled = false;
  const runningMeta = () => ({
    agentId: agent.agentId,
    runId: run.id,
    status: 'running',
    pid: process.pid,
    startedAt,
    heartbeatAt: new Date().toISOString(),
    model,
    ...(promptKind ? { prompt: promptKind } : {}),
    ...(stage ? { stage } : {}),
    ...(Number.isInteger(issue) ? { issue } : {}),
  });
  writeMeta(metaFile, runningMeta());
  const heartbeat = setInterval(() => {
    if (!settled) {
      writeMeta(metaFile, runningMeta());
    }
  }, 30_000);
  heartbeat.unref?.();

  try {
    if (run.supports?.('stream')) {
      for await (const _ of run.stream()) {
        // drain
      }
    }
    const result = await run.wait();
    settled = true;
    const finishedAt = new Date().toISOString();
    const usage = extractUsage(result);
    writeMeta(metaFile, {
      agentId: agent.agentId,
      runId: run.id,
      status: result.status ?? 'finished',
      pid: process.pid,
      startedAt,
      finishedAt,
      model,
      ...(promptKind ? { prompt: promptKind } : {}),
      ...(stage ? { stage } : {}),
      ...(Number.isInteger(issue) ? { issue } : {}),
      ...(usage ? { usage } : {}),
    });
  } catch (err) {
    settled = true;
    writeMeta(metaFile, {
      agentId: agent.agentId,
      runId: run.id,
      status: 'error',
      error: err.message,
      pid: process.pid,
      startedAt,
      finishedAt: new Date().toISOString(),
      model,
      ...(promptKind ? { prompt: promptKind } : {}),
      ...(stage ? { stage } : {}),
      ...(Number.isInteger(issue) ? { issue } : {}),
    });
    process.exitCode = 2;
  } finally {
    clearInterval(heartbeat);
    try {
      await agent[Symbol.asyncDispose]?.();
    } catch {
      // ignore
    }
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
