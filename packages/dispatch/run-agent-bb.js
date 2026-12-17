#!/usr/bin/env node
/**
 * Long-lived BB thread watcher. Spawned detached by the dispatcher so tick can exit.
 *
 * Usage:
 *   node run-agent-bb.js --worktree PATH --prompt-file FILE --meta-file FILE
 *     [--agent-id THREAD_ID] [--model ID] [--prompt-kind KIND] [--stage STAGE] [--issue N]
 *     [--root REPO] [--title TITLE]
 *
 * Writes the same run-meta.json shape as run-agent.js (agentId = BB thread id).
 */
import fs from 'node:fs';
import path from 'node:path';
import {
  bbJson,
  bbThreadErrorMessage,
  buildSpawnArgs,
  buildTellArgs,
  ensureBbProject,
  mapBbThreadStatus,
  showBbThread,
} from './lib/bb.js';
import { bbAdapterConfig, repoRoot } from './lib/paths.js';

const POLL_MS = 2_000;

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

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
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
  const titleArg = arg('--title');
  const cfg = bbAdapterConfig(root);
  // stateMachine.model (composer-*) must not leak into BB; only adapters.agent.bb.model.
  const model = (arg('--model') || cfg.model || '').trim();
  const provider = (cfg.provider || '').trim();
  if (!provider) {
    writeMeta(metaFile, {
      status: 'error',
      error: 'adapters.agent.bb.provider is required when kind is bb',
      kind: 'bb',
      pid: process.pid,
      startedAt: new Date().toISOString(),
    });
    process.exit(1);
  }

  const startedAt = new Date().toISOString();
  let threadId = existingId || null;
  let settled = false;

  const runningMeta = () => ({
    agentId: threadId,
    runId: threadId,
    status: 'running',
    pid: process.pid,
    startedAt,
    heartbeatAt: new Date().toISOString(),
    kind: 'bb',
    model: model || undefined,
    ...(promptKind ? { prompt: promptKind } : {}),
    ...(stage ? { stage } : {}),
    ...(Number.isInteger(issue) ? { issue } : {}),
  });

  try {
    const projectId = ensureBbProject({ root });
    if (existingId) {
      bbJson(
        buildTellArgs({
          threadId: existingId,
          messageFile: promptFile,
          model: model || undefined,
          permissionMode: cfg.permissionMode,
        }),
        { root },
      );
      threadId = existingId;
    } else {
      const title =
        titleArg ||
        (Number.isInteger(issue) && /** @type {number} */ (issue) > 0
          ? `fedor #${issue}`
          : 'fedor dispatch');
      const spawned = bbJson(
        buildSpawnArgs({
          projectId,
          worktree,
          promptFile,
          provider,
          permissionMode: cfg.permissionMode,
          model: model || undefined,
          title,
        }),
        { root },
      );
      threadId = spawned?.id || spawned?.thread?.id;
      if (!threadId) {
        throw new Error('bb thread spawn returned no id');
      }
    }

    writeMeta(metaFile, runningMeta());
    const heartbeat = setInterval(() => {
      if (!settled && threadId) {
        writeMeta(metaFile, runningMeta());
      }
    }, 30_000);
    heartbeat.unref?.();

    try {
      for (;;) {
        const show = showBbThread(threadId, { root });
        const status = show?.thread?.status || show?.status;
        const mapped = mapBbThreadStatus(status);
        if (mapped === 'running') {
          writeMeta(metaFile, runningMeta());
          await sleep(POLL_MS);
          continue;
        }
        settled = true;
        clearInterval(heartbeat);
        const finishedAt = new Date().toISOString();
        if (mapped === 'error') {
          writeMeta(metaFile, {
            agentId: threadId,
            runId: threadId,
            status: 'error',
            error: bbThreadErrorMessage(show) || 'bb thread status error',
            pid: process.pid,
            startedAt,
            finishedAt,
            kind: 'bb',
            model: model || undefined,
            ...(promptKind ? { prompt: promptKind } : {}),
            ...(stage ? { stage } : {}),
            ...(Number.isInteger(issue) ? { issue } : {}),
          });
          process.exitCode = 2;
          return;
        }
        writeMeta(metaFile, {
          agentId: threadId,
          runId: threadId,
          status: mapped === 'cancelled' ? 'cancelled' : 'finished',
          pid: process.pid,
          startedAt,
          finishedAt,
          kind: 'bb',
          model: model || undefined,
          ...(promptKind ? { prompt: promptKind } : {}),
          ...(stage ? { stage } : {}),
          ...(Number.isInteger(issue) ? { issue } : {}),
        });
        return;
      }
    } finally {
      clearInterval(heartbeat);
    }
  } catch (err) {
    settled = true;
    writeMeta(metaFile, {
      agentId: threadId,
      runId: threadId,
      status: 'error',
      error: err.message || String(err),
      pid: process.pid,
      startedAt,
      finishedAt: new Date().toISOString(),
      kind: 'bb',
      model: model || undefined,
      ...(promptKind ? { prompt: promptKind } : {}),
      ...(stage ? { stage } : {}),
      ...(Number.isInteger(issue) ? { issue } : {}),
    });
    process.exitCode = 2;
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
