import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {
  buildSpawnArgs,
  buildTellArgs,
  findProjectIdByRoot,
  mapBbThreadStatus,
  messagesFromBbLog,
  normalizeFsPath,
  resolveBbBin,
} from './bb.js';

test('resolveBbBin prefers FEDOR_BB_COMMAND', () => {
  assert.equal(
    resolveBbBin({
      command: 'bb',
      env: { FEDOR_BB_COMMAND: '/custom/bb' },
      which: () => '/usr/bin/bb',
      existsSync: () => true,
    }),
    '/custom/bb',
  );
});

test('resolveBbBin falls back to ~/.bb/bin/bb when PATH has no bb', () => {
  const home = '/tmp/fake-home';
  assert.equal(
    resolveBbBin({
      command: 'bb',
      env: {},
      home,
      which: () => null,
      existsSync: (p) => p === path.join(home, '.bb', 'bin', 'bb'),
    }),
    path.join(home, '.bb', 'bin', 'bb'),
  );
});

test('resolveBbBin uses an absolute configured command when it exists', () => {
  assert.equal(
    resolveBbBin({
      command: '/opt/bb',
      env: {},
      which: () => null,
      existsSync: (p) => p === '/opt/bb',
    }),
    '/opt/bb',
  );
});

test('buildSpawnArgs requires provider and omits empty model', () => {
  assert.throws(
    () =>
      buildSpawnArgs({
        projectId: 'proj_1',
        worktree: '/tmp/wt',
        promptFile: '/tmp/prompt.txt',
        provider: '',
      }),
    /provider is required/,
  );

  const withoutModel = buildSpawnArgs({
    projectId: 'proj_1',
    worktree: '/tmp/wt',
    promptFile: '/tmp/prompt.txt',
    provider: 'codex',
    permissionMode: 'full',
    title: 'fedor #12',
  });
  assert.ok(!withoutModel.includes('--model'));
  assert.deepEqual(
    withoutModel.slice(0, 12),
    [
      'thread',
      'spawn',
      '--project',
      'proj_1',
      '--provider',
      'codex',
      '--environment',
      '/tmp/wt',
      '--permission-mode',
      'full',
      '--prompt-file',
      '/tmp/prompt.txt',
    ],
  );
  assert.ok(withoutModel.includes('--title'));
  assert.ok(withoutModel.includes('fedor #12'));
  assert.ok(withoutModel.includes('--json'));
});

test('buildSpawnArgs passes model only when set', () => {
  const args = buildSpawnArgs({
    projectId: 'proj_1',
    worktree: '/tmp/wt',
    promptFile: '/tmp/p',
    provider: 'claude-code',
    model: 'opus',
  });
  const idx = args.indexOf('--model');
  assert.ok(idx >= 0);
  assert.equal(args[idx + 1], 'opus');
  assert.ok(!args.includes('composer-2.5'));
});

test('buildTellArgs targets an existing thread', () => {
  const args = buildTellArgs({
    threadId: 'thr_1',
    messageFile: '/tmp/msg.txt',
    model: 'fast',
    permissionMode: 'auto',
  });
  assert.equal(args[0], 'thread');
  assert.equal(args[1], 'tell');
  assert.equal(args[2], 'thr_1');
  assert.ok(args.includes('--message-file'));
  assert.ok(args.includes('--mode'));
  assert.ok(args.includes('auto'));
  assert.ok(args.includes('--model'));
  assert.ok(args.includes('fast'));
});

test('mapBbThreadStatus covers running idle error', () => {
  assert.equal(mapBbThreadStatus('active'), 'running');
  assert.equal(mapBbThreadStatus('starting'), 'running');
  assert.equal(mapBbThreadStatus('provisioning'), 'running');
  assert.equal(mapBbThreadStatus('turn-starting'), 'running');
  assert.equal(mapBbThreadStatus('interaction'), 'running');
  assert.equal(mapBbThreadStatus('idle'), 'finished');
  assert.equal(mapBbThreadStatus('error'), 'error');
  assert.equal(mapBbThreadStatus('cancelled'), 'cancelled');
  assert.equal(mapBbThreadStatus('weird'), 'unknown');
  assert.equal(mapBbThreadStatus(null), 'unknown');
});

test('findProjectIdByRoot matches normalized source paths', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'bb-proj-'));
  const id = findProjectIdByRoot(
    [
      {
        id: 'proj_a',
        sources: [{ path: `${dir}/` }],
      },
    ],
    dir,
  );
  assert.equal(id, 'proj_a');
  assert.equal(normalizeFsPath(`${dir}/`), normalizeFsPath(dir));
  assert.equal(findProjectIdByRoot([], dir), null);
});

test('messagesFromBbLog extracts text rows', () => {
  const messages = messagesFromBbLog([
    { type: 'user.message', data: { text: 'hello' } },
    { type: 'assistant.message', data: { content: [{ text: 'world' }] } },
    { type: 'noise', data: {} },
  ]);
  assert.deepEqual(messages, [
    { type: 'user', text: 'hello' },
    { type: 'assistant', text: 'world' },
  ]);
});
