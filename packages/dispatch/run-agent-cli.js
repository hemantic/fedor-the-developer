#!/usr/bin/env node
/**
 * Detached Cursor CLI run. Spawned by the dispatcher so tick can exit.
 *
 * Usage:
 *   node run-agent-cli.js --worktree PATH --prompt-file FILE --meta-file FILE
 *     [--command BIN] [--agent-id ID] [--model ID] [--prompt-kind KIND]
 *     [--stage STAGE] [--issue N]
 *
 * Writes the same run-meta.json shape as run-agent.js. Auth is the local
 * `agent login` session; CURSOR_API_KEY is optional.
 */
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import {
  buildAgentCliArgs,
  chatIdFromCliEvent,
  cliTranscriptPath,
  createCliChat,
  isCliChatId,
  parseCliJsonLine,
  resolveAgentCliCommand,
} from './lib/cli-agent.js';
import { ensureDir, slotDir } from './lib/paths.js';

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
  const worktree = requireArg('--worktree');
  const promptFile = requireArg('--prompt-file');
  const metaFile = requireArg('--meta-file');
  const existingId = arg('--agent-id');
  const promptKind = arg('--prompt-kind') || null;
  const stage = arg('--stage') || promptKind || null;
  const issueRaw = arg('--issue');
  const issue = issueRaw != null ? Number(issueRaw) : null;
  const model = arg('--model') || null;
  const startedAt = new Date().toISOString();
  const prompt = fs.readFileSync(promptFile, 'utf8');

  ensureDir(slotDir(worktree));
  const transcriptFile = cliTranscriptPath(worktree);
  fs.writeFileSync(transcriptFile, '');

  let command;
  try {
    command = arg('--command') || resolveAgentCliCommand();
  } catch (err) {
    writeMeta(metaFile, {
      status: 'error',
      error: err.message,
      pid: process.pid,
      startedAt,
      kind: 'cursor-cli',
    });
    process.exit(1);
  }

  let chatId = isCliChatId(existingId) ? String(existingId) : null;
  if (!chatId) {
    try {
      chatId = createCliChat(command, worktree);
    } catch (err) {
      writeMeta(metaFile, {
        status: 'error',
        error: err.message,
        pid: process.pid,
        startedAt,
        kind: 'cursor-cli',
        command,
      });
      process.exit(1);
    }
  }

  const runId = `cli-run-${process.pid}`;
  const extraMeta = () => ({
    ...(model ? { model } : {}),
    ...(promptKind ? { prompt: promptKind } : {}),
    ...(stage ? { stage } : {}),
    ...(Number.isInteger(issue) ? { issue } : {}),
  });
  const runningMeta = () => ({
    agentId: chatId,
    runId,
    status: 'running',
    pid: process.pid,
    startedAt,
    heartbeatAt: new Date().toISOString(),
    kind: 'cursor-cli',
    command,
    ...extraMeta(),
  });
  writeMeta(metaFile, runningMeta());
  const heartbeat = setInterval(() => writeMeta(metaFile, runningMeta()), 30_000);
  heartbeat.unref?.();

  let extraArgs = buildAgentCliArgs({
    command,
    prompt,
    model,
    chatId,
    worktree,
  });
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
  let stdoutBuf = '';
  const transcript = fs.createWriteStream(transcriptFile, { flags: 'a' });

  const ingest = (chunk, isErr) => {
    const text = chunk.toString();
    transcript.write(text);
    if (isErr) {
      stderr += text;
      return;
    }
    stdoutBuf += text;
    const lines = stdoutBuf.split('\n');
    stdoutBuf = lines.pop() ?? '';
    for (const line of lines) {
      const event = parseCliJsonLine(line);
      const nextId = chatIdFromCliEvent(event);
      if (nextId) {
        chatId = nextId;
      }
    }
  };

  child.stdout?.on('data', (chunk) => ingest(chunk, false));
  child.stderr?.on('data', (chunk) => ingest(chunk, true));

  const code = await new Promise((resolve) => {
    child.on('exit', (c) => resolve(c ?? 1));
    child.on('error', (err) => {
      stderr += err.message;
      resolve(1);
    });
  });

  if (stdoutBuf) {
    const event = parseCliJsonLine(stdoutBuf);
    const nextId = chatIdFromCliEvent(event);
    if (nextId) {
      chatId = nextId;
    }
  }

  await new Promise((resolve) => transcript.end(resolve));
  clearInterval(heartbeat);

  if (code === 0) {
    writeMeta(metaFile, {
      agentId: chatId,
      runId,
      status: 'finished',
      pid: process.pid,
      startedAt,
      finishedAt: new Date().toISOString(),
      kind: 'cursor-cli',
      command,
      ...extraMeta(),
    });
    process.exit(0);
  }
  writeMeta(metaFile, {
    agentId: chatId,
    runId,
    status: 'error',
    error: stderr.trim() || `CLI agent exited with ${code}`,
    pid: process.pid,
    startedAt,
    finishedAt: new Date().toISOString(),
    kind: 'cursor-cli',
    command,
    ...extraMeta(),
  });
  process.exit(1);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
