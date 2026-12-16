import { getFedorConfig } from '@fedor/core';
import { upsertIntakeIssue } from './issues.js';

const DEFAULT_BASE = 'https://app.aikido.dev/api/public/v1';
const OPEN_SEVERITIES = ['critical', 'high'];
const MAX_PAGES = 10;

/**
 * Non-secret Aikido scope from the intake profile. Credentials stay in env.
 *
 * @param {string} root
 */
export function aikidoScope(root) {
  /** @type {{ enabled?: boolean, baseUrl?: string, repoName?: string, severities?: string[] }} */
  let profile = {};
  try {
    profile = getFedorConfig(root).intake.aikido || {};
  } catch {
    profile = {};
  }
  const severities = (profile.severities || []).map((item) => String(item).toLowerCase());
  return {
    enabled: profile.enabled === true,
    baseUrl: (profile.baseUrl || DEFAULT_BASE).replace(/\/$/, ''),
    repoName: process.env.AIKIDO_REPO_NAME || profile.repoName || '',
    severities: severities.length ? severities : [...OPEN_SEVERITIES],
  };
}

/**
 * Client credentials for https://app.aikido.dev/api/oauth/token.
 * Operator sets `AIKIDO_CLIENT_ID` and `AIKIDO_CLIENT_SECRET`.
 *
 * @returns {{ clientId: string, clientSecret: string } | null}
 */
export function aikidoCredentials() {
  const clientId = process.env.AIKIDO_CLIENT_ID || process.env.INTAKE_AIKIDO_CLIENT_ID || '';
  const clientSecret =
    process.env.AIKIDO_CLIENT_SECRET || process.env.INTAKE_AIKIDO_CLIENT_SECRET || '';
  if (!clientId || !clientSecret) {
    return null;
  }
  return { clientId, clientSecret };
}

/**
 * @param {string} value
 */
function sanitize(value) {
  return String(value || '')
    .replace(/https?:\/\/[^\s)]+/gi, '[url]')
    .replace(/[`*_<>{}]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
    .slice(0, 240);
}

/**
 * @param {object} group
 * @param {string} repoName
 */
export function groupInRepo(group, repoName) {
  if (!repoName) {
    return false;
  }
  const locations = Array.isArray(group?.locations) ? group.locations : [];
  const repos = locations.filter((location) => {
    const type = String(location?.type || '');
    return type === 'code_repo' || type === 'code_repository';
  });
  if (repos.length === 0) {
    return true;
  }
  return repos.some((location) => location?.name === repoName);
}

/**
 * @param {object} group
 * @param {{ repoName: string, baseUrl: string }} scope
 */
export function buildAikidoTicketBody(group, scope) {
  const type = String(group.type || 'unknown');
  const secret = type === 'leaked_secret';
  const origin = new URL(scope.baseUrl).origin;
  const locations = (Array.isArray(group.locations) ? group.locations : [])
    .map((location) => `${location?.type || 'unknown'}:${location?.name || 'unknown'}`)
    .join(', ');
  const cves = Array.isArray(group.related_cve_ids) ? group.related_cve_ids.join(', ') : '';
  return [
    '## Aikido signal',
    '',
    `- **Issue group:** ${group.id}`,
    `- **Type:** ${type}`,
    `- **Severity:** ${group.severity || 'n/a'}`,
    `- **Status:** ${group.group_status || 'open'}`,
    `- **Repository:** ${scope.repoName}`,
    locations ? `- **Locations:** ${locations}` : '',
    cves && !secret ? `- **CVEs:** ${cves}` : '',
    `- **Workspace:** ${origin}`,
    '',
    secret
      ? '- **Detail:** redacted. This is a leaked secret. Do not paste the secret into the issue, the pull request, or logs. Rotate it.'
      : `- **Detail:** ${sanitize(group.description) || '(none)'}`,
    secret ? '' : `- **How to fix:** ${sanitize(group.how_to_fix) || '(see Aikido)'}`,
    '',
    '## Agent instructions',
    '',
    'Fix this open Aikido finding in the repository named above.',
    'Do not print credentials, tokens, or secret values.',
  ]
    .filter((line) => line !== '')
    .join('\n');
}

/**
 * @param {string} baseUrl
 */
export function aikidoTokenUrl(baseUrl) {
  return `${new URL(baseUrl).origin}/api/oauth/token`;
}

/**
 * @param {string} baseUrl
 * @param {string} repoName
 * @param {number} page
 */
export function openIssueGroupsUrl(baseUrl, repoName, page) {
  const url = new URL(`${baseUrl}/open-issue-groups`);
  url.searchParams.set('page', String(page));
  url.searchParams.set('per_page', '100');
  url.searchParams.set('filter_status', 'open');
  if (repoName) {
    url.searchParams.set('filter_code_repo_name', repoName);
  }
  return url.toString();
}

/**
 * @param {string} root
 * @param {import('./state.js').IntakeState} state
 * @param {{
 *   fetchImpl?: (url: string, init: Record<string, unknown>) => Promise<{ json?: unknown, headers?: Record<string, string> | { get: (name: string) => string | null } }>,
 *   credentials?: { clientId: string, clientSecret: string } | null,
 *   upsert?: typeof upsertIntakeIssue,
 * }} [opts]
 */
export async function pollAikido(root, state, opts = {}) {
  const scope = aikidoScope(root);
  const empty = { created: [], commented: [], skippedTickets: [] };
  if (!scope.enabled) {
    return { skipped: 'aikido disabled', ...empty };
  }
  if (!scope.repoName) {
    return { skipped: 'aikido repoName is empty', ...empty };
  }
  const credentials = opts.credentials === undefined ? aikidoCredentials() : opts.credentials;
  if (!credentials) {
    return {
      skipped: 'AIKIDO_CLIENT_ID and AIKIDO_CLIENT_SECRET are not set',
      ...empty,
    };
  }

  const fetchImpl = opts.fetchImpl || defaultFetch;
  const token = await accessToken(scope.baseUrl, credentials, fetchImpl);
  const groups = await listOpenGroups(scope, token, fetchImpl);
  const upsert = opts.upsert || upsertIntakeIssue;
  /** @type {number[]} */
  const created = [];
  /** @type {number[]} */
  const commented = [];
  /** @type {string[]} */
  const skippedTickets = [];

  for (const group of groups) {
    const id = String(group?.id ?? '');
    if (!id) {
      continue;
    }
    const severity = String(group.severity || '').toLowerCase();
    if (!scope.severities.includes(severity)) {
      skippedTickets.push(`${severity || 'unknown'}:${id}`);
      continue;
    }
    if (!groupInRepo(group, scope.repoName)) {
      skippedTickets.push(`scope:${id}`);
      continue;
    }
    const result = upsert(root, state, {
      source: 'aikido',
      externalId: id,
      title: `Aikido: ${severity} ${sanitize(group.title || typeLabel(group))}`.slice(0, 100),
      body: buildAikidoTicketBody(group, scope),
      ship: 'review',
      withGo: true,
    });
    if (result.action === 'created' && result.issue) {
      created.push(result.issue);
    } else if (result.action === 'commented' && result.issue) {
      commented.push(result.issue);
    } else if (result.action === 'skipped') {
      skippedTickets.push(result.reason || 'skipped');
    }
  }

  return { created, commented, skippedTickets };
}

/**
 * @param {object} group
 */
function typeLabel(group) {
  return String(group.type || 'finding');
}

/**
 * @param {string} baseUrl
 * @param {{ clientId: string, clientSecret: string }} credentials
 * @param {(url: string, init: Record<string, unknown>) => Promise<{ json?: unknown, headers?: Record<string, string> | { get: (name: string) => string | null } }>} fetchImpl
 */
async function accessToken(baseUrl, credentials, fetchImpl) {
  const basic = Buffer.from(`${credentials.clientId}:${credentials.clientSecret}`).toString(
    'base64',
  );
  const response = await fetchImpl(aikidoTokenUrl(baseUrl), {
    method: 'POST',
    headers: {
      Authorization: `Basic ${basic}`,
      'Content-Type': 'application/json',
      Accept: 'application/json',
    },
    body: JSON.stringify({ grant_type: 'client_credentials' }),
  });
  const body = response?.json;
  const token = body && typeof body === 'object' && 'access_token' in body ? body.access_token : '';
  if (!token || typeof token !== 'string') {
    throw new Error('Aikido token request did not return an access_token');
  }
  return token;
}

/**
 * @param {ReturnType<typeof aikidoScope>} scope
 * @param {string} token
 * @param {(url: string, init: Record<string, unknown>) => Promise<{ json?: unknown, headers?: Record<string, string> | { get: (name: string) => string | null } }>} fetchImpl
 */
async function listOpenGroups(scope, token, fetchImpl) {
  /** @type {object[]} */
  const groups = [];
  for (let page = 0; page < MAX_PAGES; page += 1) {
    const response = await fetchImpl(openIssueGroupsUrl(scope.baseUrl, scope.repoName, page), {
      method: 'GET',
      headers: {
        Authorization: `Bearer ${token}`,
        Accept: 'application/json',
      },
    });
    const batch = Array.isArray(response?.json) ? response.json : [];
    groups.push(...batch);
    if (headerValue(response?.headers, 'x-has-next-page') !== 'true') {
      break;
    }
  }
  return groups;
}

/**
 * @param {Record<string, string> | { get: (name: string) => string | null } | undefined} headers
 * @param {string} name
 */
function headerValue(headers, name) {
  if (!headers) {
    return '';
  }
  if (typeof headers.get === 'function') {
    return String(headers.get(name) || headers.get(name.toUpperCase()) || '').toLowerCase();
  }
  const record = /** @type {Record<string, string>} */ (headers);
  return String(record[name] || record[name.toLowerCase()] || '').toLowerCase();
}

/**
 * @param {string} url
 * @param {Record<string, unknown>} init
 */
async function defaultFetch(url, init) {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 30_000);
  try {
    const response = await fetch(url, { ...init, signal: controller.signal });
    const text = await response.text();
    /** @type {unknown} */
    let json = null;
    if (text) {
      try {
        json = JSON.parse(text);
      } catch {
        json = null;
      }
    }
    if (!response.ok) {
      throw new Error(`Aikido HTTP ${response.status} for ${new URL(url).pathname}`);
    }
    return { json, headers: response.headers };
  } finally {
    clearTimeout(timer);
  }
}
