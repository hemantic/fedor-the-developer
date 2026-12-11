/** Minutes to wait after a claim/provision failure, in order. */
export const PROVISION_BACKOFF_MINUTES = [2, 10, 30];

/**
 * Three failures use the 2, 10 and 30 minute pauses. The fourth marks the
 * issue blocked so a broken ticket stops consuming retries.
 *
 * @param {number} previousFailures
 * @returns {{ failures: number, blocked: boolean, delayMs: number | null }}
 */
export function provisionFailureOutcome(previousFailures) {
  const failures = previousFailures + 1;
  const minutes = PROVISION_BACKOFF_MINUTES[failures - 1];
  if (minutes == null) {
    return { failures, blocked: true, delayMs: null };
  }
  return { failures, blocked: false, delayMs: minutes * 60 * 1000 };
}

export const INFRA_PAUSE_MS = 10 * 60 * 1000;
export const INFRA_FAILURES_BEFORE_PAUSE = 3;

/**
 * @param {{ consecutiveStartFailures?: number, pausedUntil?: string | null }} infra
 * @param {number} [now]
 */
export function noteInfraFailure(infra = {}, now = Date.now()) {
  const consecutiveStartFailures = (infra.consecutiveStartFailures ?? 0) + 1;
  if (consecutiveStartFailures >= INFRA_FAILURES_BEFORE_PAUSE) {
    return {
      consecutiveStartFailures,
      pausedUntil: new Date(now + INFRA_PAUSE_MS).toISOString(),
    };
  }
  return { consecutiveStartFailures, pausedUntil: infra.pausedUntil ?? null };
}

/**
 * @param {{ pausedUntil?: string | null }} [infra]
 * @param {number} [now]
 */
export function infraPaused(infra, now = Date.now()) {
  if (!infra?.pausedUntil) {
    return false;
  }
  return Date.parse(infra.pausedUntil) > now;
}
