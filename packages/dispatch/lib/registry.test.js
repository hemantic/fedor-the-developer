import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {
  activeSlotCount,
  normalizeRegistry,
  noteRateLimit,
  parseRateLimitReset,
  rateLimitPaused,
  slotOccupiesCapacity,
  writeJsonAtomic,
} from './registry.js';

/**
 * @param {Partial<import('./registry.js').Slot>} [overrides]
 * @returns {import('./registry.js').Slot}
 */
function slot(overrides = {}) {
  return {
    issue: 1,
    branch: '1-task',
    worktree: '/tmp/1-task',
    owner: 'sdk',
    phase: 'implement',
    ...overrides,
  };
}

test('parked phases and a chat handoff do not occupy capacity', () => {
  /** @type {import('./registry.js').Slot['phase'][]} */
  const parked = [
    'awaiting_approve',
    'review',
    'landing',
    'needs_input',
    'awaiting_series',
    'blocked',
    'cleanup',
  ];
  for (const phase of parked) {
    assert.equal(slotOccupiesCapacity(slot({ owner: 'sdk', phase })), false, phase);
  }
  assert.equal(slotOccupiesCapacity(slot({ owner: 'chat', phase: 'implement' })), false);
  assert.equal(
    slotOccupiesCapacity(
      slot({ owner: 'sdk', phase: 'provisioning', provision: { status: 'queued' } }),
    ),
    false,
  );
});

test('plan, implement, publishing, awaiting_ci, and a running provision occupy capacity', () => {
  assert.equal(slotOccupiesCapacity(slot({ owner: 'sdk', phase: 'plan' })), true);
  assert.equal(slotOccupiesCapacity(slot({ owner: 'sdk', phase: 'implement' })), true);
  assert.equal(slotOccupiesCapacity(slot({ owner: 'sdk', phase: 'publishing' })), true);
  assert.equal(slotOccupiesCapacity(slot({ owner: 'sdk', phase: 'awaiting_ci' })), true);
  assert.equal(
    slotOccupiesCapacity(
      slot({ owner: 'sdk', phase: 'provisioning', provision: { status: 'running' } }),
    ),
    true,
  );
});

test('rate-limit errors pause ticks until the reset', () => {
  const reset = Math.floor(Date.now() / 1000) + 120;
  const parsed = parseRateLimitReset(`API rate limit exceeded for user ID 1. Reset at ${reset}`);
  assert.ok(parsed && parsed.getTime() > Date.now());
  const infra = noteRateLimit(
    {
      consecutiveStartFailures: 0,
      pausedUntil: null,
      rateLimitedUntil: null,
      rateLimitReason: null,
    },
    `API rate limit exceeded. Reset at ${new Date(Date.now() + 120_000).toISOString()}`,
  );
  assert.equal(rateLimitPaused(infra), true);
});

test('active count ignores parked slots', () => {
  /** @type {import('./registry.js').Registry} */
  const registry = {
    claims: {},
    infra: { consecutiveStartFailures: 0, pausedUntil: null },
    slots: [
      slot({ owner: 'sdk', phase: 'review' }),
      slot({ owner: 'sdk', phase: 'needs_input' }),
      slot({ owner: 'sdk', phase: 'implement' }),
      slot({ owner: 'chat', phase: 'implement' }),
    ],
  };
  assert.equal(activeSlotCount(registry), 1);
});

test('normalize fills claims and infra on older registries', () => {
  const registry = normalizeRegistry({ slots: [{ issue: 1 }] });
  assert.deepEqual(registry.claims, {});
  assert.equal(registry.infra.consecutiveStartFailures, 0);
  assert.equal(registry.slots.length, 1);
});

test('writeJsonAtomic leaves a complete file and no temp', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-registry-'));
  const file = path.join(dir, 'nested', 'registry.json');
  writeJsonAtomic(file, { slots: [{ issue: 7 }] });
  assert.deepEqual(JSON.parse(fs.readFileSync(file, 'utf8')), { slots: [{ issue: 7 }] });
  assert.equal(
    fs.readdirSync(path.dirname(file)).some((name) => name.includes('.tmp-')),
    false,
  );
  fs.rmSync(dir, { recursive: true, force: true });
});
