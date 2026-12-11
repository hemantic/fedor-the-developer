import { loadQueue, queuedItems } from './land.js';

/**
 * @typedef {'off_train'|'land_requested'|'queued'|'active'|'dropped'|'landed'} MergeQueueDisplayState
 *
 * @typedef {object} MergeQueueDrop
 * @property {'conflict'|'quality'} kind
 * @property {string} detail
 * @property {string} at
 *
 * @typedef {object} IssueMergeQueueView
 * @property {MergeQueueDisplayState} state
 * @property {number|null} [position]
 * @property {number|null} [queueDepth]
 * @property {string|null} [batchMode]
 * @property {string|null} [candidateSha]
 * @property {MergeQueueDrop|null} [drop]
 */

/**
 * @param {{
 *   issue: number,
 *   slot?: import('./registry.js').Slot | null,
 *   queue?: import('./land.js').MergeQueue | null,
 *   landRequested?: boolean,
 *   root?: string,
 * }} input
 * @returns {IssueMergeQueueView}
 */
export function issueMergeQueueView(input) {
  const queue = input.queue ?? (input.root ? loadQueue(input.root) : null);
  const slot = input.slot;
  const issue = input.issue;

  if (slot?.mergeQueueDrop) {
    return {
      state: 'dropped',
      drop: slot.mergeQueueDrop,
    };
  }

  if (slot?.phase === 'cleanup') {
    return { state: 'landed' };
  }

  const item = (queue?.items || []).find((row) => row.issue === issue);
  const active = queue?.active;
  const inActive = Boolean(active?.issues?.includes(issue));

  if (inActive) {
    return {
      state: 'active',
      batchMode: active?.mode || 'batch',
      candidateSha: active?.candidateSha ? active.candidateSha.slice(0, 7) : null,
    };
  }

  if (item) {
    if (item.status === 'building' || item.status === 'testing') {
      return {
        state: 'active',
        batchMode: active?.mode || 'batch',
        candidateSha: active?.candidateSha ? active.candidateSha.slice(0, 7) : null,
      };
    }
    if (item.status === 'queued') {
      const pending = queuedItems(queue?.items || []);
      const idx = pending.findIndex((row) => row.issue === issue);
      return {
        state: 'queued',
        position: idx >= 0 ? idx + 1 : null,
        queueDepth: pending.length,
      };
    }
  }

  if (slot?.phase === 'landing' || input.landRequested) {
    return { state: 'land_requested' };
  }

  return { state: 'off_train' };
}

/**
 * @param {IssueMergeQueueView|null|undefined} view
 * @returns {string}
 */
export function mergeQueueStatusFingerprint(view) {
  if (!view) {
    return '';
  }
  const drop = view.drop;
  return [
    view.state,
    view.position ?? '',
    view.queueDepth ?? '',
    view.batchMode ?? '',
    view.candidateSha ?? '',
    drop?.kind ?? '',
    drop?.detail ?? '',
    drop?.at ?? '',
  ].join('|');
}

/**
 * @param {IssueMergeQueueView|null|undefined} view
 * @returns {string[]}
 */
export function formatMergeQueueStatusLines(view) {
  if (!view || view.state === 'off_train') {
    return [];
  }
  switch (view.state) {
    case 'land_requested':
      return [
        '**Merge queue:** Land requested — boarding the next train when the quiet window opens.',
      ];
    case 'queued':
      return [
        view.position && view.queueDepth
          ? `**Merge queue:** Queued for the next train (**${view.position}** of **${view.queueDepth}**).`
          : '**Merge queue:** Queued for the next train.',
      ];
    case 'active':
      return [
        view.candidateSha
          ? `**Merge queue:** On the active train (${view.batchMode || 'batch'} candidate \`${view.candidateSha}\`).`
          : `**Merge queue:** On the active train (${view.batchMode || 'batch'}).`,
      ];
    case 'dropped': {
      const drop = view.drop;
      const kind =
        drop?.kind === 'conflict'
          ? 'Merge conflict on the merge-queue train'
          : 'Merge-queue Quality failure';
      const detail = drop?.detail ? ` ${drop.detail}` : '';
      return [
        `**Merge queue:** Dropped — ${kind}.${detail}`,
        'The `land` label was removed. Fix the branch, then add `land` or comment `/land` again.',
      ];
    }
    case 'landed':
      return ['**Merge queue:** Landed on `main` (`4. ready`).'];
    default:
      return [];
  }
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {{ status?: string } | null} run
 * @param {IssueMergeQueueView|null} [mqView]
 */
export function slotWaitingWithMergeQueue(slot, run, mqView) {
  if (mqView?.state === 'dropped') {
    return 'you, to fix the merge-queue drop and re-land';
  }
  if (
    mqView?.state === 'queued' ||
    mqView?.state === 'active' ||
    mqView?.state === 'land_requested'
  ) {
    return 'the merge queue';
  }
  if (mqView?.state === 'landed') {
    return 'cleanup';
  }
  return null;
}
