import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import {
  buildClaudePrintArgs,
  claudeProjectDirName,
  findClaudeSessionFile,
  messagesFromClaudeEvents,
  parseClaudeStreamLine,
  readClaudeSessionMessages,
  resolveClaudeBin,
  usageFromClaudeEvent,
} from './claude.js';

const watcher = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '../run-agent-claude.js',
);

test('resolveClaudeBin prefers an existing FEDOR_CLAUDE_COMMAND', () => {
  assert.equal(
    resolveClaudeBin({
      command: 'claude',
      env: { FEDOR_CLAUDE_COMMAND: '/custom/claude' },
      which: () => '/usr/bin/claude',
      existsSync: (p) => p === '/custom/claude',
    }),
    '/custom/claude',
  );
});

test('resolveClaudeBin falls back to ~/.local/bin/claude', () => {
  const home = '/tmp/fake-home';
  assert.equal(
    resolveClaudeBin({
      command: 'claude',
      env: {},
      home,
      which: () => null,
      existsSync: (p) => p === path.join(home, '.local', 'bin', 'claude'),
    }),
    path.join(home, '.local', 'bin', 'claude'),
  );
});

test('resolveClaudeBin returns null when nothing exists', () => {
  assert.equal(
    resolveClaudeBin({
      command: 'claude',
      env: {},
      home: '/tmp/no-claude',
      which: () => null,
      existsSync: () => false,
    }),
    null,
  );
});

test('buildClaudePrintArgs bypasses permissions and omits an empty model', () => {
  const args = buildClaudePrintArgs({
    sessionId: '11111111-1111-1111-1111-111111111111',
    permissionMode: 'bypassPermissions',
  });
  assert.ok(args.includes('--dangerously-skip-permissions'));
  assert.ok(args.includes('--permission-prompts'));
  assert.ok(args.includes('none'));
  assert.ok(args.includes('--session-id'));
  assert.ok(!args.includes('--model'));
  assert.ok(!args.includes('--resume'));
  assert.ok(!args.includes('composer-2.5'));
});

test('buildClaudePrintArgs resumes without a new session id', () => {
  const args = buildClaudePrintArgs({
    resumeId: 'thr_existing',
    model: 'opus',
    permissionMode: 'acceptEdits',
  });
  assert.ok(args.includes('--resume'));
  assert.equal(args[args.indexOf('--resume') + 1], 'thr_existing');
  assert.ok(!args.includes('--session-id'));
  assert.ok(!args.includes('--dangerously-skip-permissions'));
  assert.equal(args[args.indexOf('--model') + 1], 'opus');
});

test('parseClaudeStreamLine reads a result and folds cache tokens into input', () => {
  const parsed = parseClaudeStreamLine(
    JSON.stringify({
      type: 'result',
      subtype: 'success',
      is_error: false,
      session_id: 'sess-1',
      usage: { input_tokens: 3, cache_read_input_tokens: 2, output_tokens: 4 },
    }),
  );
  assert.equal(parsed?.done, true);
  assert.equal(parsed?.ok, true);
  assert.equal(parsed?.sessionId, 'sess-1');
  assert.deepEqual(parsed?.usage, { input: 5, output: 4 });
  assert.deepEqual(usageFromClaudeEvent({}), null);
});

test('parseClaudeStreamLine treats a failed result as an error', () => {
  const parsed = parseClaudeStreamLine(
    JSON.stringify({
      type: 'result',
      subtype: 'error_during_execution',
      is_error: true,
      errors: ['Not logged in'],
    }),
  );
  assert.equal(parsed?.ok, false);
  assert.equal(parsed?.error, 'Not logged in');
  assert.equal(parseClaudeStreamLine('not json'), null);
});

test('claude project dir replaces non-alphanumeric characters', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'claude-cwd-'));
  assert.equal(claudeProjectDirName(dir), path.resolve(dir).replace(/[^a-zA-Z0-9]/g, '-'));
});

test('readClaudeSessionMessages skips thinking and finds the session file', () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'claude-home-'));
  const cwd = fs.mkdtempSync(path.join(os.tmpdir(), 'claude-wt-'));
  const sessionId = '22222222-2222-2222-2222-222222222222';
  const dir = path.join(home, '.claude', 'projects', claudeProjectDirName(cwd));
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(
    path.join(dir, `${sessionId}.jsonl`),
    [
      JSON.stringify({
        type: 'assistant',
        message: { content: [{ type: 'thinking', thinking: 'secret' }] },
      }),
      JSON.stringify({
        type: 'user',
        message: { content: 'fix the bug' },
      }),
      JSON.stringify({
        type: 'assistant',
        message: {
          content: [
            { type: 'text', text: 'done' },
            { type: 'tool_use', name: 'Bash' },
          ],
        },
      }),
      '',
    ].join('\n'),
  );
  const messages = readClaudeSessionMessages(sessionId, { cwd, home });
  assert.deepEqual(messages, [
    { type: 'user', text: 'fix the bug' },
    { type: 'assistant', text: 'done\ntool: Bash' },
  ]);
  assert.equal(findClaudeSessionFile('../etc/passwd', { home, cwd }), null);
  assert.deepEqual(messagesFromClaudeEvents([]), []);
});

test('the claude watcher records the session id and usage', async () => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'claude-run-'));
  const fake = path.join(tmp, 'fake-claude.js');
  fs.writeFileSync(
    fake,
    `#!/usr/bin/env node
const chunks = [];
process.stdin.on('data', (chunk) => chunks.push(chunk));
process.stdin.on('end', () => {
  const prompt = Buffer.concat(chunks).toString();
  if (!prompt.includes('PING')) {
    process.stderr.write('missing prompt');
    process.exit(1);
  }
  if (process.argv.includes('composer-2.5') || !process.argv.includes('--dangerously-skip-permissions')) {
    process.stderr.write('bad argv ' + process.argv.join(' '));
    process.exit(1);
  }
  const sid = process.argv[process.argv.indexOf('--session-id') + 1];
  process.stdout.write(JSON.stringify({ type: 'system', subtype: 'init', session_id: sid }) + '\\n');
  process.stdout.write(JSON.stringify({
    type: 'result',
    subtype: 'success',
    is_error: false,
    session_id: sid,
    usage: { input_tokens: 3, cache_read_input_tokens: 1, output_tokens: 4 },
  }) + '\\n');
});
`,
  );
  fs.chmodSync(fake, 0o755);
  fs.mkdirSync(path.join(tmp, '.fedor'));
  fs.writeFileSync(
    path.join(tmp, '.fedor', 'adapters.json'),
    JSON.stringify({ agent: { kind: 'claude-code' } }),
  );
  const promptFile = path.join(tmp, 'prompt.txt');
  const metaFile = path.join(tmp, 'run-meta.json');
  fs.writeFileSync(promptFile, 'PING implement the issue');

  const child = spawn(
    process.execPath,
    [
      watcher,
      '--worktree',
      tmp,
      '--prompt-file',
      promptFile,
      '--meta-file',
      metaFile,
      '--root',
      tmp,
      '--prompt-kind',
      'implement',
      '--issue',
      '12',
    ],
    {
      env: { ...process.env, FEDOR_CLAUDE_COMMAND: fake },
    },
  );
  const code = await new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      child.kill('SIGKILL');
      reject(new Error('watcher timed out'));
    }, 10_000);
    child.on('error', reject);
    child.on('exit', (exitCode) => {
      clearTimeout(timer);
      resolve(exitCode);
    });
  });
  assert.equal(code, 0);
  const meta = JSON.parse(fs.readFileSync(metaFile, 'utf8'));
  assert.equal(meta.status, 'finished');
  assert.equal(meta.kind, 'claude-code');
  assert.equal(meta.prompt, 'implement');
  assert.equal(meta.issue, 12);
  assert.match(meta.agentId, /^[0-9a-f-]{36}$/i);
  assert.equal(meta.runId, meta.agentId);
  assert.deepEqual(meta.usage, { input: 4, output: 4 });
  assert.equal(meta.model, undefined);
});
