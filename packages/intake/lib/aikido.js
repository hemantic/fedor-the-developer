import { getFedorConfig } from '@fedor/core';
import { intakeSources } from '../sources.js';
import { upsertIntakeIssue } from './issues.js';
import { callMcpTool, McpAuthError } from './mcp.js';

const OPEN_SEVERITIES = ['critical', 'high'];
const SEVERITY_ENUM = ['low', 'medium', 'high', 'critical'];
/** The `aikido-issues` skill reports 25 findings per page. */
const PAGE_SIZE = 25;
const MAX_PAGES = 10;
const ISSUES_TOOL = 'aikido_issues_list';

/**
 * Non-secret Aikido scope. The daemon calls the `aikido` MCP server the
 * `aikido-issues` skill names. Sign-in is that server's `aikido_login` tool.
 *
 * @param {string} root
 */
export function aikidoScope(root) {
  /** @type {{ enabled?: boolean, repoName?: string, severities?: string[] }} */
  let profile = {};
  try {
    profile = getFedorConfig(root).intake.aikido || {};
  } catch {
    profile = {};
  }
  const requested = (profile.severities || []).map((item) => String(item).toLowerCase());
  const severities = (requested.length ? requested : OPEN_SEVERITIES).filter((item) =>
    SEVERITY_ENUM.includes(item),
  );
  return {
    enabled: profile.enabled === true,
    server: intakeSources.aikido.server,
    repoName: process.env.AIKIDO_REPO_NAME || profile.repoName || intakeSources.aikido.repoName,
    severities: severities.length ? severities : [...OPEN_SEVERITIES],
  };
}

/**
 * Arguments for `aikido_issues_list`, matching the `aikido-issues` skill.
 *
 * @param {ReturnType<typeof aikidoScope>} scope
 * @param {number} page
 */
export function aikidoListArgs(scope, page) {
  /** @type {{ repo_name: string, page?: number, severity: string[] }} */
  const args = {
    repo_name: scope.repoName,
    severity: scope.severities,
  };
  if (page > 0) {
    args.page = page;
  }
  return args;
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
 * @param {object} issue
 */
export function aikidoSeverity(issue) {
  const label = String(issue?.issue_severity_label || issue?.severity || '').toLowerCase();
  return SEVERITY_ENUM.includes(label) ? label : '';
}

/**
 * @param {object} issue
 * @param {string} repoName
 */
export function issueInRepo(issue, repoName) {
  if (!repoName) {
    return false;
  }
  /** @type {object[]} */
  const locations = [];
  if (issue?.location && typeof issue.location === 'object') {
    locations.push(issue.location);
  }
  if (Array.isArray(issue?.locations)) {
    locations.push(...issue.locations);
  }
  if (locations.length === 0) {
    return true;
  }
  return locations.some((location) => location?.name === repoName);
}

/**
 * @param {object} issue
 * @param {{ repoName: string }} scope
 */
export function buildAikidoTicketBody(issue, scope) {
  const type = String(issue.issue_type || issue.type || 'unknown');
  const secret = type === 'leaked_secret';
  const id = issue.issue_id || issue.id;
  const location = issue.location || (Array.isArray(issue.locations) ? issue.locations[0] : null);
  const where = location
    ? `${location.type || 'unknown'} ${location.name || 'unknown'}${location.branch_name ? ` (${location.branch_name})` : ''}`
    : '';
  return [
    '## Aikido signal',
    '',
    `- **ID:** ${id}`,
    `- **Issue type:** ${type}`,
    `- **Severity:** ${aikidoSeverity(issue) || 'n/a'}`,
    `- **Repository:** ${scope.repoName}`,
    where ? `- **Location:** ${sanitize(where)}` : '',
    !secret && issue.issue_file
      ? `- **File:** ${sanitize(issue.issue_file)}${issue.issue_start_line ? ` (line ${issue.issue_start_line})` : ''}`
      : '',
    !secret && issue.issue_link ? `- **Issue link:** ${sanitize(issue.issue_link)}` : '',
    secret
      ? '- **Detail:** redacted. This is a leaked secret. Do not paste the secret into the issue, the pull request, or logs. Rotate it.'
      : `- **Remediation:** ${sanitize(issue.issue_remediation || issue.how_to_fix) || '(see Aikido)'}`,
    '',
    '## Agent instructions',
    '',
    'Fix this open Aikido finding in the repository named above.',
    'Use the `aikido-issues` skill. Detail for this id comes from `aikido_issues_list` with `issue_id`.',
    'Do not print credentials, tokens, or secret values.',
  ]
    .filter((line) => line !== '')
    .join('\n');
}

/**
 * Poll Aikido through the `aikido-issues` skill's MCP tool.
 *
 * @param {string} root
 * @param {import('./state.js').IntakeState} state
 * @param {{ mcpCall?: typeof callMcpTool, upsert?: typeof upsertIntakeIssue }} [opts]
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

  let issues;
  try {
    issues = await loadAikidoIssues(scope, opts);
  } catch (error) {
    if (
      error instanceof McpAuthError ||
      error?.code === 'MCP_MISSING' ||
      error?.code === 'MCP_AUTH'
    ) {
      return { skipped: error.message, ...empty };
    }
    throw error;
  }

  const upsert = opts.upsert || upsertIntakeIssue;
  /** @type {number[]} */
  const created = [];
  /** @type {number[]} */
  const commented = [];
  /** @type {string[]} */
  const skippedTickets = [];

  for (const issue of issues) {
    const id = String(issue?.issue_id || issue?.id || '');
    if (!id) {
      continue;
    }
    const severity = aikidoSeverity(issue);
    if (severity && !scope.severities.includes(severity)) {
      skippedTickets.push(`${severity}:${id}`);
      continue;
    }
    if (!issueInRepo(issue, scope.repoName)) {
      skippedTickets.push(`scope:${id}`);
      continue;
    }
    const result = upsert(root, state, {
      source: 'aikido',
      externalId: id,
      title:
        `Aikido: ${severity || 'open'} ${sanitize(issue.issue_title || issue.title || typeLabel(issue))}`.slice(
          0,
          100,
        ),
      body: buildAikidoTicketBody(issue, scope),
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
 * @param {object} issue
 */
function typeLabel(issue) {
  return String(issue.issue_type || issue.type || 'finding');
}

/**
 * @param {ReturnType<typeof aikidoScope>} scope
 * @param {{ mcpCall?: typeof callMcpTool }} opts
 */
async function loadAikidoIssues(scope, opts) {
  const mcpCall = opts.mcpCall || callMcpTool;
  /** @type {object[]} */
  const issues = [];
  for (let page = 0; page < MAX_PAGES; page += 1) {
    const batch = issuesFromAikido(
      await mcpCall(scope.server, ISSUES_TOOL, aikidoListArgs(scope, page)),
    );
    issues.push(...batch);
    if (batch.length < PAGE_SIZE) {
      break;
    }
  }
  return issues;
}

/**
 * @param {object | object[] | null | undefined} payload
 */
function issuesFromAikido(payload) {
  if (Array.isArray(payload)) {
    return payload;
  }
  if (Array.isArray(payload?.issues)) {
    return payload.issues;
  }
  if (Array.isArray(payload?.data)) {
    return payload.data;
  }
  return [];
}
