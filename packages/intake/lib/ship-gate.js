/**
 * Pure ship gate: the issue label is only a request. The PR file list decides.
 */

const UI_PREFIXES = ['resources/js/', 'resources/views/', 'resources/css/', 'public/'];
const UI_EXTENSIONS = ['.vue', '.blade.php', '.css', '.scss', '.sass'];

const FORBIDDEN_PREFIXES = [
  'database/migrations/',
  'routes/',
  'app/Policies/',
  'app/Models/Permission.php',
  'config/',
  '.github/',
  'docs/runbooks/',
  'devops/',
  'scripts/intake/',
  'scripts/dispatch/',
];

const FORBIDDEN_FILES = new Set([
  'Makefile',
  'docker-compose.yml',
  'docker-compose.prod.yml',
  'Dockerfile',
  'app/Models/Permission.php',
  'scripts/deploy-prod-roll.sh',
  '.env',
  '.env.prod',
  '.env.example',
]);

const FORBIDDEN_BASENAME_PREFIXES = ['.env'];

const DEPENDABOT_LOCKFILES = new Set([
  'composer.lock',
  'package-lock.json',
  'composer.json',
  'package.json',
]);

/**
 * @param {string} file
 */
export function isUiPath(file) {
  const normalized = file.replace(/\\/g, '/');
  if (UI_PREFIXES.some((prefix) => normalized.startsWith(prefix))) {
    return true;
  }
  return UI_EXTENSIONS.some((ext) => normalized.endsWith(ext));
}

/**
 * @param {string} file
 */
export function isForbiddenAutoShipPath(file) {
  const normalized = file.replace(/\\/g, '/');
  const base = pathBasename(normalized);
  if (FORBIDDEN_FILES.has(normalized) || FORBIDDEN_FILES.has(base)) {
    return true;
  }
  if (
    FORBIDDEN_BASENAME_PREFIXES.some((prefix) => base === prefix || base.startsWith(`${prefix}.`))
  ) {
    return true;
  }
  if (
    FORBIDDEN_PREFIXES.some(
      (prefix) => normalized === prefix.slice(0, -1) || normalized.startsWith(prefix),
    )
  ) {
    return true;
  }
  if (isUiPath(normalized)) {
    return true;
  }
  return false;
}

/**
 * @param {string[]} files
 * @returns {{ ok: boolean, reasons: string[], hasTests: boolean }}
 */
export function evaluateAutoShip(files) {
  const list = (files || []).map((file) => String(file).replace(/\\/g, '/'));
  /** @type {string[]} */
  const reasons = [];
  const hasTests = list.some((file) => file === 'tests' || file.startsWith('tests/'));
  if (!hasTests) {
    reasons.push('PR does not change files under tests/');
  }
  for (const file of list) {
    if (isForbiddenAutoShipPath(file)) {
      reasons.push(`forbidden path: ${file}`);
    }
  }
  return { ok: reasons.length === 0, reasons, hasTests };
}

/**
 * Dependabot PR: only lockfiles / manifests, and only patch/minor/security.
 *
 * @param {{ files: string[], title?: string, labels?: string[], body?: string }} input
 * @returns {{ ok: boolean, reasons: string[], kind: 'patch'|'minor'|'major'|'security'|'downgrade'|'unknown' }}
 */
export function evaluateDependabotShip(input) {
  const files = (input.files || []).map((file) => String(file).replace(/\\/g, '/'));
  /** @type {string[]} */
  const reasons = [];
  if (files.length === 0) {
    reasons.push('Dependabot PR file list is empty');
  }
  for (const file of files) {
    if (
      !DEPENDABOT_LOCKFILES.has(file) &&
      !file.endsWith('/composer.lock') &&
      !file.endsWith('/package-lock.json')
    ) {
      reasons.push(`unexpected file in Dependabot PR: ${file}`);
    }
  }
  const kind = classifyDependabotUpdate(input.title || '', input.labels || [], input.body || '');
  if (kind === 'major') {
    reasons.push('major version update requires human review');
  }
  if (kind === 'unknown') {
    reasons.push('could not classify Dependabot update kind from title, body, or labels');
  }
  if (kind === 'downgrade') {
    reasons.push('version downgrade requires human review');
  }
  return { ok: reasons.length === 0, reasons, kind };
}

/**
 * Single-package titles carry one `from x.y.z to a.b.c`. Grouped titles do
 * not, so the version list is read from the PR body. Release-note `<details>`
 * are ignored. The strongest bump in the group wins.
 *
 * @param {string} title
 * @param {string[]} labels
 * @param {string} [body]
 * @returns {'patch'|'minor'|'major'|'security'|'downgrade'|'unknown'}
 */
export function classifyDependabotUpdate(title, labels = [], body = '') {
  const lowerLabels = labels.map((label) => label.toLowerCase());
  // Dependabot's dedicated security label, not package names that contain "security".
  if (lowerLabels.some((label) => label === 'security' || label.startsWith('security:'))) {
    return 'security';
  }
  const text = String(title || '');
  if (
    /\bCVE-\d/i.test(text) ||
    /\bsecurity advisories?\b/i.test(text) ||
    /\(security\)\s*$/i.test(text)
  ) {
    return 'security';
  }
  const titleRanges = collectSemverRanges(text);
  if (titleRanges.length > 0) {
    return strongestBump(titleRanges);
  }
  const bodyRanges = collectSemverRanges(stripDependabotDetails(body));
  if (bodyRanges.length > 0) {
    return strongestBump(bodyRanges);
  }
  if (/\b(major)\b/i.test(text)) {
    return 'major';
  }
  if (/\b(minor)\b/i.test(text)) {
    return 'minor';
  }
  if (/\b(patch)\b/i.test(text)) {
    return 'patch';
  }
  return 'unknown';
}

const SEMVER_RANGE = /\bfrom\s+v?(\d+)\.(\d+)\.(\d+)\s+to\s+v?(\d+)\.(\d+)\.(\d+)/gi;
const TABLE_RANGE = /\|\s*`?v?(\d+)\.(\d+)\.(\d+)`?\s*\|\s*`?v?(\d+)\.(\d+)\.(\d+)`?\s*\|/gi;

/**
 * @param {string} text
 * @returns {Array<[number[], number[]]>}
 */
function collectSemverRanges(text) {
  const source = String(text || '');
  /** @type {Array<[number[], number[]]>} */
  const ranges = [];
  for (const pattern of [SEMVER_RANGE, TABLE_RANGE]) {
    pattern.lastIndex = 0;
    let match = pattern.exec(source);
    while (match) {
      ranges.push([
        [Number(match[1]), Number(match[2]), Number(match[3])],
        [Number(match[4]), Number(match[5]), Number(match[6])],
      ]);
      match = pattern.exec(source);
    }
  }
  return ranges;
}

/**
 * @param {string} body
 */
function stripDependabotDetails(body) {
  return String(body || '').replace(/<details\b[^>]*>[\s\S]*?<\/details>/gi, ' ');
}

/**
 * @param {Array<[number[], number[]]>} ranges
 * @returns {'patch'|'minor'|'major'|'downgrade'}
 */
function strongestBump(ranges) {
  /** @type {Record<'patch'|'minor'|'major'|'downgrade', number>} */
  const rank = { patch: 1, minor: 2, major: 3, downgrade: 4 };
  /** @type {'patch'|'minor'|'major'|'downgrade'} */
  let strongest = 'patch';
  for (const [from, to] of ranges) {
    const kind = kindFromBounds(from, to);
    if (rank[kind] > rank[strongest]) {
      strongest = kind;
    }
  }
  return strongest;
}

/**
 * @param {number[]} from
 * @param {number[]} to
 * @returns {'patch'|'minor'|'major'|'downgrade'}
 */
function kindFromBounds(from, to) {
  if (compareSemver(from, to) > 0) {
    return 'downgrade';
  }
  if (to[0] > from[0]) {
    return 'major';
  }
  if (to[1] > from[1]) {
    return 'minor';
  }
  return 'patch';
}

/**
 * @param {number[]} a
 * @param {number[]} b
 */
function compareSemver(a, b) {
  for (let i = 0; i < 3; i += 1) {
    if (a[i] !== b[i]) {
      return a[i] - b[i];
    }
  }
  return 0;
}

function pathBasename(file) {
  const parts = file.split('/');
  return parts[parts.length - 1] || file;
}
