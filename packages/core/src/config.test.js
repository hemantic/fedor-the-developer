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
  assert.equal(cfg.adapters.agent.claude.permissionMode, 'bypassPermissions');
  assert.equal(cfg.adapters.agent.claude.model, '');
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

test('zetique example profile keeps CRM hooks and its own service name', () => {
  clearConfigCache();
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-zetique-'));
  const cfg = loadFedorConfig(tmp, {
    skillDefaultsDir: defaultsDir(),
    configDir: path.join(skillRoot(), 'templates/examples/zetique'),
  });
  assert.equal(cfg.stateMachine.provisionCommand, 'make setup-worktree');
  assert.equal(cfg.stateMachine.devCommand, 'make dev');
  assert.equal(cfg.stateMachine.stopDevCommand, 'make stop-dev');
  assert.equal(cfg.stateMachine.formatCommand, 'make format');
  assert.equal(cfg.stateMachine.prepushCommand, 'bash scripts/prepush.sh');
  assert.equal(cfg.stateMachine.composerVendorGate, true);
  assert.equal(cfg.stateMachine.worktreesBase, 'cursor');
  assert.equal(cfg.stateMachine.serviceName, 'com.zetique-crm.dispatch');
  assert.equal(cfg.intake.serviceName, 'com.zetique-crm.intake');
  assert.equal(cfg.stateMachine.ciGate.workflowName, 'Quality');
  assert.equal(cfg.intake.sentry.project, 'zetique-crm');
  assert.equal(cfg.intake.sentry.regionUrl, 'https://us.sentry.io');
  assert.equal(cfg.intake.grafana.app, 'zetique-crm');
  assert.equal(cfg.intake.grafana.composeProject, 'zetique-crm-prod');
  assert.equal(cfg.intake.dependabot.enabled, true);
  assert.equal(cfg.intake.aikido.enabled, true);
  assert.equal(cfg.intake.aikido.repoName, 'zetique-crm');
});

test('defaults keep dependabot on and external inputs off', () => {
  clearConfigCache();
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-cfg-dep-'));
  const cfg = loadFedorConfig(tmp, { skillDefaultsDir: defaultsDir() });
  assert.equal(cfg.intake.dependabot.enabled, true);
  assert.equal(cfg.intake.sentry.enabled, false);
  assert.equal(cfg.intake.grafana.enabled, false);
  assert.equal(cfg.intake.aikido.enabled, false);
  assert.equal(cfg.intake.sentry.server, 'sentry');
  assert.equal(cfg.intake.grafana.server, 'grafana');
  assert.equal(cfg.intake.aikido.server, 'aikido');
});
