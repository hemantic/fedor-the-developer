import assert from 'node:assert/strict';
import test from 'node:test';
import { codexReviewModelId, modelFamily, reviewModelId } from './paths.js';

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

test('codex review pins the Astra line to a CLI slug', () => {
  withEnv({ DISPATCH_CODEX_REVIEW_MODEL: undefined }, () => {
    assert.equal(codexReviewModelId(), 'gpt-6.2-astra');
  });
  withEnv({ DISPATCH_CODEX_REVIEW_MODEL: 'gpt-6-astra' }, () => {
    assert.equal(codexReviewModelId(), 'gpt-6-astra');
  });
});
