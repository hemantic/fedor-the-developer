import assert from 'node:assert/strict';
import test from 'node:test';
import { commandArgv } from './project-command.js';

test('commandArgv resolves a relative script under the worktree', () => {
  const argv = commandArgv('bash scripts/prepush.sh', '/work/slot');
  assert.deepEqual(argv, { cmd: 'bash', args: ['/work/slot/scripts/prepush.sh'] });
});

test('commandArgv keeps make targets and variable assignments', () => {
  const argv = commandArgv('make dev LOCAL_PORT=8001', '/work/slot');
  assert.deepEqual(argv, { cmd: 'make', args: ['dev', 'LOCAL_PORT=8001'] });
});

test('commandArgv returns null for an empty hook', () => {
  assert.equal(commandArgv(null, '/work/slot'), null);
  assert.equal(commandArgv('   ', '/work/slot'), null);
});
