import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { clearConfigCache } from '@fedor/core';
import { resolveAgentsGuidance } from './prompts.js';

test('resolveAgentsGuidance uses base prompts when repo has no AGENTS.md', () => {
  clearConfigCache();
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-prompts-'));
  const lines = resolveAgentsGuidance(tmp);
  assert.ok(
    lines.some((line) => /base rules|No repo AGENTS/i.test(line) || line.includes('Worktrees')),
  );
});

test('resolveAgentsGuidance prefers repo AGENTS.md', () => {
  clearConfigCache();
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-prompts-'));
  fs.writeFileSync(path.join(tmp, 'AGENTS.md'), '# Project rules\nBe careful.\n');
  const lines = resolveAgentsGuidance(tmp);
  assert.ok(lines.some((line) => line.includes('AGENTS.md')));
  assert.ok(!lines.some((line) => /No repo AGENTS/i.test(line)));
});
