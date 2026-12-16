import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { clearConfigCache, getFedorConfig, skillRoot } from '@fedor/core';
import { intakeModules, runEnabledModules } from './modules.js';

/**
 * @param {object} intake
 */
function tempRootWithIntake(intake) {
  clearConfigCache();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'intake-modules-'));
  const fedor = path.join(root, '.fedor');
  fs.mkdirSync(fedor);
  fs.writeFileSync(path.join(fedor, 'intake.json'), JSON.stringify(intake));
  return root;
}

test('disabled modules report skipped without running', async () => {
  const root = tempRootWithIntake({
    sentry: { enabled: false },
    grafana: { enabled: false },
    dependabot: { enabled: false },
  });
  let ran = 0;
  try {
    const result = await runEnabledModules(root, {}, [
      {
        id: 'sentry',
        enabled: (cfg) => Boolean(cfg.intake.sentry.enabled),
        run: async () => {
          ran += 1;
          return { created: [] };
        },
      },
      {
        id: 'grafana',
        enabled: (cfg) => Boolean(cfg.intake.grafana.enabled),
        run: async () => {
          ran += 1;
          return { created: [] };
        },
      },
      {
        id: 'dependabot',
        enabled: (cfg) => Boolean(cfg.intake.dependabot.enabled),
        run: async () => {
          ran += 1;
          return { merged: [] };
        },
      },
    ]);
    assert.equal(ran, 0);
    assert.deepEqual(result.summary.sentry, { skipped: 'disabled' });
    assert.deepEqual(result.summary.grafana, { skipped: 'disabled' });
    assert.deepEqual(result.summary.dependabot, { skipped: 'disabled' });
    assert.deepEqual(result.errors, []);
  } finally {
    clearConfigCache();
  }
});

test('enabled module runs once', async () => {
  const root = tempRootWithIntake({
    sentry: { enabled: true },
    grafana: { enabled: false },
    dependabot: { enabled: false },
  });
  try {
    const result = await runEnabledModules(root, {}, [
      {
        id: 'sentry',
        enabled: (cfg) => Boolean(cfg.intake.sentry.enabled),
        run: async () => ({ created: [1] }),
      },
    ]);
    assert.deepEqual(result.summary.sentry, { created: [1] });
  } finally {
    clearConfigCache();
  }
});

test('zetique profile enables sentry grafana aikido and dependabot by default', () => {
  clearConfigCache();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'intake-zetique-mod-'));
  try {
    const cfg = getFedorConfig(root, {
      configDir: path.join(skillRoot(), 'templates/examples/zetique'),
    });
    assert.equal(cfg.intake.sentry.enabled, true);
    assert.equal(cfg.intake.grafana.enabled, true);
    assert.equal(cfg.intake.aikido.enabled, true);
    assert.equal(cfg.intake.aikido.repoName, 'zetique-crm');
    assert.equal(cfg.intake.dependabot.enabled, true);
    assert.equal(cfg.intake.sentry.regionUrl, 'https://us.sentry.io');
    assert.equal(cfg.intake.grafana.app, 'zetique-crm');
    assert.equal(cfg.intake.grafana.composeProject, 'zetique-crm-prod');
    assert.equal(intakeModules.length, 4);
    assert.ok(intakeModules.some((mod) => mod.id === 'aikido'));
  } finally {
    clearConfigCache();
  }
});
