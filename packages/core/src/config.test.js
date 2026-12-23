import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { clearConfigCache, deepMerge, loadFedorConfig } from './config.js';
import { defaultsDir, skillRoot } from './package-root.js';

test('deepMerge replaces arrays and merges objects', () => {
  const merged = deepMerge(
    { a: 1, nested: { x: 1, y: 2 }, list: [1] },
    { nested: { y: 9 }, list: [2, 3] },
  );
  assert.deepEqual(merged, { a: 1, nested: { x: 1, y: 9 }, list: [2, 3] });
});

test('deepMerge respects replaceKeys wholesale', () => {
  const merged = deepMerge(
    { transitions: [{ from: 'a' }], other: 1 },
    { transitions: [{ from: 'b' }], other: 2 },
    new Set(['transitions']),
  );
  assert.deepEqual(merged.transitions, [{ from: 'b' }]);
  assert.equal(merged.other, 2);
});

test('loadFedorConfig uses skill defaults', () => {
  clearConfigCache();
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-cfg-'));
  const cfg = loadFedorConfig(tmp, { skillDefaultsDir: defaultsDir() });
  assert.equal(cfg.stateMachine.labels.go, 'go');
  assert.equal(cfg.adapters.agent.kind, 'cursor-sdk');
  assert.equal(cfg.adapters.agent.bb.permissionMode, 'full');
  assert.equal(cfg.adapters.agent.bb.provider, '');
  assert.equal(cfg.intake.deploy.enabled, false);
  assert.equal(cfg.intake.shipGate.forbiddenPathPrefixes.length, 0);
});

test('repo .fedor overlay wins over defaults', () => {
  clearConfigCache();
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-cfg-'));
  const fedor = path.join(tmp, '.fedor');
  fs.mkdirSync(fedor);
  fs.writeFileSync(
    path.join(fedor, 'state-machine.json'),
    JSON.stringify({ maxSlots: 2, labels: { go: 'start' } }),
  );
  const cfg = loadFedorConfig(tmp, { skillDefaultsDir: defaultsDir() });
  assert.equal(cfg.stateMachine.maxSlots, 2);
  assert.equal(cfg.stateMachine.labels.go, 'start');
  assert.equal(cfg.stateMachine.labels.claimed, '1. claimed');
});

test('example profile keeps project hooks and ingress scope', () => {
  clearConfigCache();
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-example-'));
  const cfg = loadFedorConfig(tmp, {
    skillDefaultsDir: defaultsDir(),
    configDir: path.join(skillRoot(), 'templates/examples/example'),
  });
  assert.equal(cfg.stateMachine.provisionCommand, 'make setup-worktree');
  assert.equal(cfg.stateMachine.devCommand, 'make dev');
  assert.equal(cfg.stateMachine.stopDevCommand, 'make stop-dev');
  assert.equal(cfg.stateMachine.formatCommand, 'make format');
  assert.equal(cfg.stateMachine.prepushCommand, 'bash scripts/prepush.sh');
  assert.equal(cfg.stateMachine.composerVendorGate, true);
  assert.equal(cfg.stateMachine.worktreesBase, 'cursor');
  assert.equal(cfg.stateMachine.serviceName, '');
  assert.equal(cfg.intake.serviceName, '');
  assert.equal(cfg.stateMachine.ciGate.workflowName, 'Quality');
  assert.equal(cfg.intake.sentry.project, 'example-app');
  assert.equal(cfg.intake.grafana.app, 'example-app');
  assert.equal(cfg.intake.aikido.enabled, true);
  assert.equal(cfg.intake.aikido.repoName, 'example-app');
  assert.deepEqual(cfg.intake.aikido.severities, ['critical', 'high']);
});

test('lampa-classes example profile runs the Cursor CLI adapter', () => {
  clearConfigCache();
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-lampa-'));
  const cfg = loadFedorConfig(tmp, {
    skillDefaultsDir: defaultsDir(),
    configDir: path.join(skillRoot(), 'templates/examples/lampa-classes'),
  });
  assert.equal(cfg.adapters.agent.kind, 'cursor-cli');
  assert.equal(cfg.adapters.agent.command, 'agent');
  fs.rmSync(tmp, { recursive: true, force: true });
});
