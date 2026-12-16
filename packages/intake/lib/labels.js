export const LABEL_GO = 'go';
export const LABEL_PLAN_REQUIRED = 'plan-required';
export const LABEL_REVIEW = '3. review';

export const LABEL_SOURCE_SENTRY = 'source:sentry';
export const LABEL_SOURCE_GRAFANA = 'source:grafana';
export const LABEL_SOURCE_QUALITY = 'source:quality';
export const LABEL_SOURCE_AIKIDO = 'source:aikido';

export const LABEL_SHIP_AUTO = 'ship:auto';
export const LABEL_SHIP_REVIEW = 'ship:review';

/** Labels intake creates once and never expects dispatch to strip. */
export const INTAKE_LABELS = [
  {
    name: LABEL_SOURCE_SENTRY,
    color: 'E1567C',
    description: 'Opened from a Sentry unresolved issue',
  },
  {
    name: LABEL_SOURCE_GRAFANA,
    color: 'F46800',
    description: 'Opened from a Grafana alert or log cluster',
  },
  {
    name: LABEL_SOURCE_QUALITY,
    color: '5319E7',
    description: 'Opened from a codebase quality signal',
  },
  {
    name: LABEL_SOURCE_AIKIDO,
    color: 'B60205',
    description: 'Opened from an Aikido security feed finding',
  },
  {
    name: LABEL_SHIP_AUTO,
    color: '0E8A16',
    description: 'Candidate for autonomous merge when the PR diff qualifies',
  },
  {
    name: LABEL_SHIP_REVIEW,
    color: 'FBCA04',
    description: 'Requires human review before merge',
  },
];

/**
 * HTML comment marker embedded in issue bodies for dedup.
 *
 * @param {'sentry' | 'grafana' | 'quality' | 'aikido'} source
 * @param {string} externalId
 */
export function intakeMarker(source, externalId) {
  return `<!-- intake:${source}:${externalId} -->`;
}

/**
 * @param {string} body
 * @returns {{ source: string, id: string } | null}
 */
export function parseIntakeMarker(body) {
  const match = String(body || '').match(/<!--\s*intake:([a-z]+):([^>\s]+)\s*-->/i);
  if (!match) {
    return null;
  }
  return { source: match[1], id: match[2] };
}
