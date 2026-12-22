import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {
  buildAgentCliArgs,
  chatIdFromCliEvent,
  createChatArgs,
  createCliChat,
  findCliExecutable,
  isCliChatId,
  parseCreatedChatId,
  readCliTranscriptMessages,
  resolveAgentCliCommand,
  textFromCliEvent,
} from './cli-agent.js';

const CHAT_ID = '8d26b777-d363-4834-88fb-27196524a516';

function withTempDir(fn) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-cli-'));
  try {
    return fn(dir);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

function writeFakeCli(dir, body) {
  const file = path.join(dir, 'agent');
  fs.writeFileSync(file, `#!/bin/sh\n${body}\n`);
  fs.chmodSync(file, 0o755);
  return file;
}

test('schema default cursor falls through to agent when cursor is missing', () => {
  withTempDir((dir) => {
    const agent = writeFakeCli(dir, 'echo "$0 $@"');
    const found = resolveAgentCliCommand('cursor', {
      PATH: dir,
      FEDOR_AGENT_COMMAND: '',
    });
    assert.equal(found, agent);
  });
});

test('FEDOR_AGENT_COMMAND wins when that binary exists', () => {
  withTempDir((dir) => {
    const custom = path.join(dir, 'custom-agent');
    fs.writeFileSync(custom, '#!/bin/sh\nexit 0\n');
    fs.chmodSync(custom, 0o755);
    writeFakeCli(dir, 'exit 0');
    const found = resolveAgentCliCommand('agent', {
      PATH: dir,
      FEDOR_AGENT_COMMAND: custom,
    });
    assert.equal(found, custom);
  });
});

test('missing CLI binary is an infra error', () => {
  withTempDir((dir) => {
    const prevHome = process.env.HOME;
    process.env.HOME = dir;
    try {
      assert.throws(
        () =>
          resolveAgentCliCommand('definitely-missing-agent-bin', {
            PATH: '/no/such/cli/dir',
            FEDOR_AGENT_COMMAND: '',
          }),
        /CLI agent binary not found/,
      );
    } finally {
      if (prevHome === undefined) {
        delete process.env.HOME;
      } else {
        process.env.HOME = prevHome;
      }
    }
  });
});

test('agent binary gets print/force flags and resume only for a real chat id', () => {
  const args = buildAgentCliArgs({
    command: '/Users/user/.local/bin/agent',
    prompt: 'Implement the issue',
    model: 'composer-2.5',
    chatId: CHAT_ID,
    worktree: '/tmp/slot',
  });
  assert.deepEqual(args.slice(0, 3), ['--print', '--force', '--trust']);
  assert.equal(args.includes('agent'), false);
  assert.ok(args.includes('--resume'));
  assert.ok(args.includes(CHAT_ID));
  assert.ok(args.includes('--model'));
  assert.ok(args.includes('composer-2.5'));
  assert.equal(args.at(-1), 'Implement the issue');

  const fresh = buildAgentCliArgs({
    command: '/usr/local/bin/cursor',
    prompt: 'Plan it',
    chatId: 'cli-123',
  });
  assert.equal(fresh[0], 'agent');
  assert.equal(fresh.includes('--resume'), false);
});

test('create-chat argv matches the wrapper vs the CLI binary', () => {
  assert.deepEqual(createChatArgs('/bin/agent'), ['create-chat']);
  assert.deepEqual(createChatArgs('/usr/local/bin/cursor'), ['agent', 'create-chat']);
});

test('createCliChat reads the UUID from the fake CLI', () => {
  withTempDir((dir) => {
    const command = writeFakeCli(dir, `echo ${CHAT_ID}`);
    assert.equal(createCliChat(command, dir, { PATH: dir }), CHAT_ID);
  });
});

test('stream-json events expose chat ids and assistant text', () => {
  assert.equal(isCliChatId(CHAT_ID), true);
  assert.equal(isCliChatId('cli-99'), false);
  assert.equal(parseCreatedChatId(`noise\n${CHAT_ID}\n`), CHAT_ID);
  assert.equal(chatIdFromCliEvent({ type: 'system', session_id: CHAT_ID }), CHAT_ID);
  assert.equal(
    textFromCliEvent({
      type: 'assistant',
      message: { content: [{ type: 'text', text: 'hello' }] },
    }),
    'hello',
  );
});

test('cli transcript messages parse stream-json lines', () => {
  withTempDir((dir) => {
    const slot = path.join(dir, '.dispatch');
    fs.mkdirSync(slot);
    fs.writeFileSync(
      path.join(slot, 'cli-transcript.log'),
      `${JSON.stringify({ type: 'system', session_id: CHAT_ID })}\n${JSON.stringify({
        type: 'assistant',
        message: { content: [{ type: 'text', text: 'done' }] },
      })}\n`,
    );
    assert.deepEqual(readCliTranscriptMessages(dir), [{ type: 'assistant', text: 'done' }]);
  });
});

test('findCliExecutable accepts an absolute path', () => {
  withTempDir((dir) => {
    const command = writeFakeCli(dir, 'exit 0');
    assert.equal(findCliExecutable(command), command);
  });
});

test('run-agent-cli.js records a finished fake CLI run without CURSOR_API_KEY', () => {
  withTempDir((dir) => {
    const worktree = path.join(dir, 'slot');
    fs.mkdirSync(path.join(worktree, '.dispatch'), { recursive: true });
    const promptFile = path.join(worktree, '.dispatch', 'prompt.txt');
    const metaFile = path.join(worktree, '.dispatch', 'run-meta.json');
    fs.writeFileSync(promptFile, 'Reply with ok.\n');
    const command = writeFakeCli(
      dir,
      `
if [ "$1" = "create-chat" ]; then
  echo ${CHAT_ID}
  exit 0
fi
echo '{"type":"system","session_id":"${CHAT_ID}"}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"ok"}]}}'
exit 0
`,
    );
    const env = { ...process.env, FEDOR_AGENT_COMMAND: command };
    delete env.CURSOR_API_KEY;
    execFileSync(
      process.execPath,
      [
        path.resolve(path.dirname(new URL(import.meta.url).pathname), '../run-agent-cli.js'),
        '--worktree',
        worktree,
        '--prompt-file',
        promptFile,
        '--meta-file',
        metaFile,
        '--command',
        command,
        '--model',
        'composer-2.5',
      ],
      { cwd: path.resolve('.'), env, encoding: 'utf8' },
    );
    const meta = JSON.parse(fs.readFileSync(metaFile, 'utf8'));
    assert.equal(meta.status, 'finished');
    assert.equal(meta.kind, 'cursor-cli');
    assert.equal(meta.agentId, CHAT_ID);
    assert.equal(meta.model, 'composer-2.5');
    const transcript = fs.readFileSync(path.join(worktree, '.dispatch', 'cli-transcript.log'), 'utf8');
    assert.match(transcript, /"text":"ok"/);
  });
});
