/** First line of every issue comment posted by the SDK agent. */
export const DISPATCH_AGENT_MARKER = '<!-- dispatch-agent -->';

/** Agent is blocked on a question only the operator can answer. */
export const DISPATCH_NEEDS_INPUT_MARKER = '<!-- dispatch-agent:needs-input -->';

/** Comments the dispatcher itself posts (banner, blocked, needs-input). */
export const DISPATCH_BOT_MARKER = '<!-- dispatch-bot -->';

/**
 * Dispatcher, agent, intake, and bot comments are not operator input. Any HTML
 * comment whose marker starts with `dispatch` or `intake` is automation.
 * Legacy headings cover plans posted before the marker existed. Codacy-style
 * bot headers and empty review bodies are ignored.
 *
 * @param {string} [body]
 * @param {{ login?: string } | string | null} [user]
 */
export function isOperatorComment(body, user) {
  const text = (body || '').trim();
  if (!text) {
    return false;
  }
  if (isBotUser(user)) {
    return false;
  }
  if (text.startsWith('### Dispatch slot ready')) {
    return false;
  }
  if (/<!--\s*(?:dispatch|intake)(?:[-:]|\s|>)/i.test(text)) {
    return false;
  }
  if (/^##\s+(?:Implementation plan|Plan status)\b/.test(text)) {
    return false;
  }
  if (looksLikeCodacyBot(text)) {
    return false;
  }
  return true;
}

/**
 * @param {{ login?: string } | string | null | undefined} user
 */
export function isBotUser(user) {
  const login = typeof user === 'string' ? user : user?.login || '';
  if (!login) {
    return false;
  }
  return /\[bot\]$/i.test(login) || /codacy/i.test(login);
}

/**
 * @param {string} text
 */
function looksLikeCodacyBot(text) {
  if (!/codacy/i.test(text)) {
    return false;
  }
  return (
    /(?:^|\n)\s*(?:#+\s*)?(?:codacy|\[codacy\])/i.test(text) ||
    /codacy\.com|Codacy Blueprint/i.test(text)
  );
}

/**
 * Comment that should start a plan revision. Approval is a separate signal.
 *
 * @param {string} [body]
 */
export function isPlanChangeRequest(body) {
  if (!isOperatorComment(body)) {
    return false;
  }
  return (
    !/^\s*\/(approve|retry|land)\b/i.test(body || '') && !/^approved\s*$/i.test((body || '').trim())
  );
}

/**
 * @param {string} [body]
 */
export function agentNeedsInput(body) {
  return (body || '').includes(DISPATCH_NEEDS_INPUT_MARKER);
}

/**
 * `/approve` or a whole-comment `approved`.
 *
 * @param {string} [body]
 */
export function commentRequestsApproval(body) {
  const text = (body || '').trim();
  return /^\s*\/approve\b/i.test(text) || /^approved$/i.test(text);
}

/**
 * @param {string} [body]
 */
export function commentRequestsRetry(body) {
  return /^\s*\/retry\b/i.test(body || '');
}

/**
 * Force another operator follow-up batch after the current SDK run finishes.
 *
 * @param {string} [body]
 */
export function commentRequestsNewBatch(body) {
  return /^\s*\/new\s+batch\b/i.test(body || '');
}

/**
 * `/land` requests a merge-queue land.
 *
 * @param {string} [body]
 */
export function commentRequestsLand(body) {
  return /^\s*\/land\b/i.test(body || '');
}
