export const LABEL_GO = 'go';
export const LABEL_PLAN_REQUIRED = 'plan-required';
export const LABEL_APPROVED = 'approved';
export const LABEL_CLAIMED = '1. claimed';
export const LABEL_PLAN = '2. plan';
export const LABEL_REVIEW = '3. review';
export const LABEL_READY = '4. ready';
export const LABEL_NEEDS_INPUT = 'needs-input';
export const LABEL_BLOCKED = 'blocked';
/** Operator signal: enqueue this issue on the merge queue when Quality is green. */
export const LABEL_LAND = 'land';
/** Merge queue dropped this issue (conflict or Quality); cleared when it boards again. */
export const LABEL_MQ_DROPPED = 'mq-dropped';
/** Daily self-improve proposal; never auto-claimed (no `go`). */
export const LABEL_DISPATCH_IMPROVE = 'dispatch-improve';

/** Labels the dispatcher adds and removes. Product labels are left alone. */
export const MANAGED_LABELS = [
  LABEL_GO,
  LABEL_APPROVED,
  LABEL_CLAIMED,
  LABEL_PLAN,
  LABEL_REVIEW,
  LABEL_NEEDS_INPUT,
  LABEL_BLOCKED,
];

/** Stages the dispatcher sets. `4. ready` is the release label, not a phase. */
export const DISPATCH_PHASE_LABELS = [LABEL_CLAIMED, LABEL_PLAN, LABEL_REVIEW];

/** Previous names. A tick renames these so an issue keeps a single label. */
export const LABEL_RENAMES = [
  ['dispatch-claimed', LABEL_CLAIMED],
  ['dispatch-plan', LABEL_PLAN],
  ['dispatch-review', LABEL_REVIEW],
  ['ready', LABEL_READY],
];

/** Phase labels plus their previous names, for removal during a transition. */
export function phaseLabelsToClear() {
  const legacy = LABEL_RENAMES.map(([from]) => from).filter((name) => name !== 'ready');
  return [...DISPATCH_PHASE_LABELS, ...legacy];
}

/**
 * Planning is opt-in. Every other task is implemented immediately.
 *
 * @param {string[] | null | undefined} labelNames
 * @param {boolean} [planRequested]
 */
export function skipsPlan(labelNames, planRequested = false) {
  if (planRequested) {
    return false;
  }
  return !(labelNames || []).includes(LABEL_PLAN_REQUIRED);
}

/**
 * The single phase label a slot should wear. `4. ready` is applied on cleanup.
 *
 * @param {string} phase
 * @returns {string[]}
 */
export function labelsForPhase(phase) {
  switch (phase) {
    case 'plan':
    case 'awaiting_approve':
      return [LABEL_PLAN];
    case 'review':
    case 'landing':
      return [LABEL_REVIEW];
    case 'needs_input':
    case 'awaiting_series':
      return [LABEL_NEEDS_INPUT];
    case 'blocked':
      return [LABEL_BLOCKED];
    case 'provisioning':
    case 'implement':
    case 'publishing':
    case 'awaiting_ci':
      return [LABEL_CLAIMED];
    default:
      return [];
  }
}

/**
 * Managed labels to remove so the issue matches `phase`. `approved` stays
 * while the slot is waiting for approval and is cleared on the way out.
 *
 * @param {string} phase
 * @returns {string[]}
 */
export function labelsToRemoveForPhase(phase) {
  const keep = new Set(labelsForPhase(phase));
  return MANAGED_LABELS.filter((label) => {
    if (keep.has(label)) {
      return false;
    }
    if (label === LABEL_APPROVED && phase === 'awaiting_approve') {
      return false;
    }
    return true;
  });
}
