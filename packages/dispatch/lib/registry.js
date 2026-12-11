import fs from 'node:fs';
import path from 'node:path';
import { ensureDir, registryPath, worktreesBase } from './paths.js';

/**
 * @typedef {object} Slot
 * @property {number} issue
 * @property {string} branch
 * @property {string} worktree
 * @property {number} [port]
 * @property {number} [vitePort]
 * @property {string} [appUrl]
 * @property {string} [agentId]
 * @property {string} [primaryAgentId]
 * @property {import('./chats.js').SlotChat[]} [chats]
 * @property {string} [runId]
 * @property {'sdk'|'chat'} owner
 * @property {'provisioning'|'plan'|'awaiting_approve'|'implement'|'awaiting_ci'|'review'|'publishing'|'landing'|'needs_input'|'awaiting_series'|'blocked'|'cleanup'} phase
 * @property {number} [lastCommentId]
 * @property {number} [lastReviewCommentId]
 * @property {number} [lastPrDiscussionCommentId]
 * @property {number} [lastPrReviewId]
 * @property {string} [claimedAt]
 * @property {boolean} [fast]
 * @property {number} [resumesUsed]
 * @property {number} [prepushResumesUsed]
 * @property {number} [conflictResumesUsed]
 * @property {boolean} [ciLastChanceUsed]
 * @property {string} [ciPendingSince]
 * @property {string} [awaitingCiSince]
 * @property {string} [lastFailureSignature]
 * @property {string} [lastFailureClass]
 * @property {'absent'|'pending'|'failed'|'green'} [lastGate]
 * @property {boolean} [infraRerunUsed]
 * @property {boolean} [inheritedNotified]
 * @property {string|number} [qualityRunId]
 * @property {string} [qualityRunStatus]
 * @property {number} [statusCommentId]
 * @property {string} [statusCommentAt]
 * @property {{ status?: 'queued'|'running'|'ok'|'error', pid?: number|null, startedAt?: string, attempts?: number, nextAttemptAt?: string|null, error?: string|null, infra?: boolean, blocked?: boolean, steps?: Record<string, boolean> }} [provision]
 * @property {{ pid?: number, startedAt?: string }} [launch]
 * @property {string} [needsInputReason]
 * @property {import('./park-reason.js').ParkClass} [parkClass]
 * @property {string} [parkDetail]
 * @property {boolean} [nudgeBatchPending]
 * @property {number} [seriesDependsOn]
 * @property {import('./park-reason.js').ParkClass} [parkClassAtPark]
 * @property {boolean} [autoAgent]
 * @property {string} [infraSignature]
 * @property {string} [reviewGreenSha]
 * @property {boolean} [prConflicting]
 * @property {{ kind: 'conflict'|'quality', detail: string, at: string }} [mergeQueueDrop]
 * @property {string} [mergeQueueStatusKey]
 */

/**
 * @typedef {object} Infra
 * @property {number} consecutiveStartFailures
 * @property {string|null} pausedUntil
 * @property {string|null} [rateLimitedUntil]
 * @property {string|null} [rateLimitReason]
 */

/**
 * @typedef {object} Claim
 * @property {number} [failures]
 * @property {string|null} [nextAttemptAt]
 * @property {boolean} [blocked]
 * @property {string} [error]
 */

/**
 * @typedef {object} Registry
 * @property {Slot[]} slots
 * @property {Record<string, Claim>} claims
 * @property {Infra} infra
 */

/**
 * @returns {Registry}
 */
export function emptyRegistry() {
  return {
    slots: [],
    claims: {},
    infra: {
      consecutiveStartFailures: 0,
      pausedUntil: null,
      rateLimitedUntil: null,
      rateLimitReason: null,
    },
  };
}

/**
 * @param {Record<string, any> | null | undefined} raw
 */
export function normalizeRegistry(raw) {
  const base = emptyRegistry();
  if (!raw || typeof raw !== 'object') {
    return base;
  }
  base.slots = Array.isArray(raw.slots) ? raw.slots : [];
  base.claims = raw.claims && typeof raw.claims === 'object' ? raw.claims : {};
  base.infra = {
    consecutiveStartFailures: Number(raw.infra?.consecutiveStartFailures) || 0,
    pausedUntil: raw.infra?.pausedUntil ?? null,
    rateLimitedUntil: raw.infra?.rateLimitedUntil ?? null,
    rateLimitReason: raw.infra?.rateLimitReason ?? null,
  };
  return base;
}

/**
 * Parse a GitHub rate-limit error for the reset instant.
 *
 * @param {string} [message]
 * @returns {Date | null}
 */
export function parseRateLimitReset(message) {
  const text = String(message || '');
  if (!/rate limit|HTTP 429/i.test(text)) {
    return null;
  }
  const iso = text.match(/resets?\s*(?:at|=|:)?\s*(\d{4}-\d{2}-\d{2}T[\d:.]+Z)/i);
  if (iso) {
    const date = new Date(iso[1]);
    return Number.isNaN(date.getTime()) ? null : date;
  }
  const epoch = text.match(/resets?\s*(?:at|=|:)?\s*(\d{9,12})/i);
  if (epoch) {
    const seconds = Number(epoch[1]);
    if (Number.isFinite(seconds)) {
      return new Date(seconds > 1e12 ? seconds : seconds * 1000);
    }
  }
  // Default: sit out five minutes when GitHub did not name a reset.
  return new Date(Date.now() + 5 * 60 * 1000);
}

/**
 * @param {import('./registry.js').Infra | undefined} infra
 * @param {string} [message]
 * @param {number} [now]
 */
export function noteRateLimit(infra, message, now = Date.now()) {
  const next = {
    consecutiveStartFailures: infra?.consecutiveStartFailures || 0,
    pausedUntil: infra?.pausedUntil ?? null,
    rateLimitedUntil: infra?.rateLimitedUntil ?? null,
    rateLimitReason: infra?.rateLimitReason ?? null,
  };
  const reset = parseRateLimitReset(message);
  if (!reset) {
    return next;
  }
  const until = reset.getTime();
  const existing = next.rateLimitedUntil ? Date.parse(next.rateLimitedUntil) : 0;
  if (until > existing) {
    next.rateLimitedUntil = new Date(Math.max(until, now + 60_000)).toISOString();
    next.rateLimitReason = String(message || 'rate limit').slice(0, 300);
  }
  return next;
}

/**
 * @param {import('./registry.js').Infra | undefined} infra
 * @param {number} [now]
 */
export function clearRateLimitIfElapsed(infra, now = Date.now()) {
  const next = {
    consecutiveStartFailures: infra?.consecutiveStartFailures || 0,
    pausedUntil: infra?.pausedUntil ?? null,
    rateLimitedUntil: infra?.rateLimitedUntil ?? null,
    rateLimitReason: infra?.rateLimitReason ?? null,
  };
  if (!next.rateLimitedUntil) {
    return next;
  }
  if (Date.parse(next.rateLimitedUntil) <= now) {
    next.rateLimitedUntil = null;
    next.rateLimitReason = null;
  }
  return next;
}

/**
 * @param {import('./registry.js').Infra | undefined} infra
 * @param {number} [now]
 */
export function rateLimitPaused(infra, now = Date.now()) {
  if (!infra?.rateLimitedUntil) {
    return false;
  }
  return Date.parse(infra.rateLimitedUntil) > now;
}

/**
 * Rebuild slots from worktree `.dispatch/slot.json` files when the registry
 * file itself cannot be parsed.
 *
 * @param {string} root
 * @returns {Slot[]}
 */
export function recoverSlotsFromDisk(root) {
  const base = worktreesBase(root);
  if (!fs.existsSync(base)) {
    return [];
  }
  /** @type {Slot[]} */
  const slots = [];
  for (const name of fs.readdirSync(base)) {
    const slotFile = path.join(base, name, '.dispatch', 'slot.json');
    if (!fs.existsSync(slotFile)) {
      continue;
    }
    try {
      const slot = JSON.parse(fs.readFileSync(slotFile, 'utf8'));
      if (slot?.issue) {
        slots.push({ ...slot, worktree: slot.worktree || path.join(base, name) });
      }
    } catch {
      // skip a damaged slot file; reconcile can still see the directory
    }
  }
  return slots;
}

/**
 * @param {string} root
 */
export function loadRegistry(root) {
  const file = registryPath(root);
  if (!fs.existsSync(file)) {
    return emptyRegistry();
  }
  try {
    return normalizeRegistry(JSON.parse(fs.readFileSync(file, 'utf8')));
  } catch {
    const damaged = `${file}.corrupt`;
    try {
      fs.copyFileSync(file, damaged);
    } catch {
      // keep going with the recovered slots
    }
    const recovered = emptyRegistry();
    recovered.slots = recoverSlotsFromDisk(root);
    return recovered;
  }
}

/**
 * @param {Registry} registry
 * @param {string} root
 */
/**
 * @param {string} file
 * @param {unknown} data
 */
export function writeJsonAtomic(file, data) {
  ensureDir(path.dirname(file));
  const tmp = `${file}.tmp-${process.pid}`;
  fs.writeFileSync(tmp, `${JSON.stringify(data, null, 2)}\n`);
  fs.renameSync(tmp, file);
}

/**
 * @param {Registry} registry
 * @param {string} root
 */
export function saveRegistry(registry, root) {
  writeJsonAtomic(registryPath(root), normalizeRegistry(registry));
}

/**
 * @param {Registry} registry
 * @param {number} issue
 */
export function findSlot(registry, issue) {
  return registry.slots.find((s) => s.issue === Number(issue));
}

/**
 * @param {Registry} registry
 * @param {Slot} slot
 */
export function upsertSlot(registry, slot) {
  const idx = registry.slots.findIndex((s) => s.issue === slot.issue);
  if (idx >= 0) {
    registry.slots[idx] = { ...registry.slots[idx], ...slot };
  } else {
    registry.slots.push(slot);
  }
}

/**
 * @param {Registry} registry
 * @param {number} issue
 */
export function removeSlot(registry, issue) {
  registry.slots = registry.slots.filter((s) => s.issue !== Number(issue));
}

/**
 * Active work occupies one of the five slots: provisioning while the job is
 * running, planning, implementing, or waiting on CI. Parking CI wait used to
 * free the slot and let the dispatcher claim more tickets than the runners
 * can finish; `awaiting_ci` counts again so claim rate matches capacity.
 * Chat handoff, approval, review, landing, needs-input, blocked, and cleanup do not.
 *
 * @param {Slot} slot
 */
export function slotOccupiesCapacity(slot) {
  if (slot.owner === 'chat') {
    return false;
  }
  if (
    slot.phase === 'plan' ||
    slot.phase === 'implement' ||
    slot.phase === 'publishing' ||
    slot.phase === 'awaiting_ci'
  ) {
    return true;
  }
  return slot.phase === 'provisioning' && slot.provision?.status === 'running';
}

/**
 * @param {Registry} registry
 */
export function activeSlotCount(registry) {
  return registry.slots.filter(slotOccupiesCapacity).length;
}
