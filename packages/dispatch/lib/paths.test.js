import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { clearConfigCache } from '@fedor/core';
import {
  codexReviewModelId,
  improveServiceName,
  modelFamily,
  reviewModelId,
  serviceName,
} from './paths.js';

function withEnv(env, fn) {
  const saved = {
    DISPATCH_MODEL: process.env.DISPATCH_MODEL,
    DISPATCH_REVIEW_MODEL: process.env.DISPATCH_REVIEW_MODEL,
    DISPATCH_CODEX_REVIEW_MODEL: process.env.DISPATCH_CODEX_REVIEW_MODEL,
  };
  for (const [key, value] of Object.entries(env)) {
    if (value === undefined) {
      delete process.env[key];
    } else {
      process.env[key] = value;
    }
  }
  try {
    fn();
  } finally {
    for (const [key, value] of Object.entries(saved)) {
      if (value === undefined) {
        delete process.env[key];
      } else {
        process.env[key] = value;
      }
    }
  }
}

test('model family ignores version, effort, and the cursor prefix', () => {
  assert.equal(modelFamily('claude-opus-5-5'), 'claude');
  assert.equal(modelFamily('gpt-5.3-codex'), 'gpt');
  assert.equal(modelFamily('grok-4.7'), 'grok');
  assert.equal(modelFamily('cursor-grok-4.6-high'), 'grok');
  assert.equal(modelFamily('composer-2.5'), 'composer');
});

test('reviewer defaults to another family than the author', () => {
  withEnv({ DISPATCH_MODEL: undefined, DISPATCH_REVIEW_MODEL: undefined }, () => {
    assert.equal(reviewModelId(), 'claude-opus-5-5');
  });
  withEnv({ DISPATCH_MODEL: 'claude-sonnet-5-5', DISPATCH_REVIEW_MODEL: undefined }, () => {
    assert.equal(reviewModelId(), 'gpt-5.6-sol');
  });
});

test('configured reviewer is used only from another family', () => {
  withEnv({ DISPATCH_MODEL: 'composer-2.5', DISPATCH_REVIEW_MODEL: 'gemini-4-argon' }, () => {
    assert.equal(reviewModelId(), 'gemini-4-argon');
  });
  withEnv({ DISPATCH_MODEL: 'gpt-5.5', DISPATCH_REVIEW_MODEL: 'gpt-5.6-sol' }, () => {
    assert.notEqual(modelFamily(reviewModelId()), 'gpt');
  });
});

test('service names are per checkout and ignore the shared fedor label', () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-svc-'));
  const root = path.join(home, 'zetique-crm');
  fs.mkdirSync(root);
  const savedConfig = process.env.FEDOR_CONFIG_DIR;
  const savedRepo = process.env.FEDOR_REPO_ROOT;
  delete process.env.FEDOR_CONFIG_DIR;
  delete process.env.FEDOR_REPO_ROOT;
  clearConfigCache();
  try {
    assert.equal(serviceName(root), 'com.zetique-crm.dispatch');
    assert.equal(improveServiceName(root), 'com.zetique-crm.dispatch-improve');
    fs.mkdirSync(path.join(root, '.fedor'));
    fs.writeFileSync(
      path.join(root, '.fedor', 'state-machine.json'),
      JSON.stringify({ serviceName: 'com.fedor.dispatch' }),
    );
    clearConfigCache();
    assert.equal(serviceName(root), 'com.zetique-crm.dispatch');
  } finally {
    if (savedConfig === undefined) delete process.env.FEDOR_CONFIG_DIR;
    else process.env.FEDOR_CONFIG_DIR = savedConfig;
    if (savedRepo === undefined) delete process.env.FEDOR_REPO_ROOT;
    else process.env.FEDOR_REPO_ROOT = savedRepo;
    clearConfigCache();
    fs.rmSync(home, { recursive: true, force: true });
  }
});

test('codex review pins the Astra line to a CLI slug', () => {
  withEnv({ DISPATCH_CODEX_REVIEW_MODEL: undefined }, () => {
    assert.equal(codexReviewModelId(), 'gpt-6.2-astra');
  });
  withEnv({ DISPATCH_CODEX_REVIEW_MODEL: 'gpt-6-astra' }, () => {
    assert.equal(codexReviewModelId(), 'gpt-6-astra');
  });
});
