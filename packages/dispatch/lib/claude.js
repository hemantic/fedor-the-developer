/**
 * Claude Code CLI (`claude -p`) for the dispatch agent. No SDK dependency.
 * Session id is the run's agentId. Transcripts live in ~/.claude/projects.
 */
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

/**
 * @param {string} bin
 * @returns {string | null}
 */
function whichOnPath(bin) {
  try {
    const out = execFileSync('which', [bin], { encoding: 'utf8' }).trim();
    return out || null;
  } catch {
    return null;
  }
}

/**
 * Resolve the claude binary. FEDOR_CLAUDE_COMMAND, then the configured
 * command, then `claude` on PATH, then ~/.local/bin/claude.
 *
 * @param {{
 *   command?: string,
 *   env?: NodeJS.ProcessEnv,
 *   home?: string,
 *   which?: (bin: string) => string | null,
 *   existsSync?: (p: string) => boolean,
 * }} [opts]
 * @returns {string | null}
 */
export function resolveClaudeBin(opts = {}) {
  const env = opts.env || process.env;
  const which = opts.which || whichOnPath;
  const exists = opts.existsSync || fs.existsSync;
  const home = opts.home || os.homedir();
  const configured = (opts.command || 'claude').trim() || 'claude';

  /**
   * @param {string} candidate
   * @returns {string | null}
   */
  function existing(candidate) {
    if (!candidate) {
      return null;
    }
    if (path.isAbsolute(candidate) || candidate.includes(path.sep)) {
      return exists(candidate) ? candidate : null;
    }
    return which(candidate);
  }

  const fromEnv = env.FEDOR_CLAUDE_COMMAND?.trim();
  if (fromEnv) {
    return existing(fromEnv);
  }
  return (
    existing(configured) ||
    existing('claude') ||
    existing(path.join(home, '.local', 'bin', 'claude'))
  );
}

/**
 * Argv for one non-interactive turn. Prompt is stdin, not an argument.
 * bypassPermissions does nothing unless --dangerously-skip-permissions is set.
 * --permission-prompts none refuses a tool that still wants a person, so the
 * slot cannot sit until the run timeout.
 *
 * @param {{
 *   sessionId?: string,
 *   resumeId?: string,
 *   model?: string,
 *   permissionMode?: string,
 * }} opts
 */
export function buildClaudePrintArgs(opts) {
  const mode = opts.permissionMode || 'bypassPermissions';
  /** @type {string[]} */
  const args = [
    '-p',
    '--output-format',
    'stream-json',
    '--permission-mode',
    mode,
    '--permission-prompts',
    'none',
  ];
  if (mode === 'bypassPermissions') {
    args.push('--dangerously-skip-permissions');
  }
  if (opts.resumeId) {
    args.push('--resume', opts.resumeId);
  } else if (opts.sessionId) {
    args.push('--session-id', opts.sessionId);
  }
  if (opts.model?.trim()) {
    args.push('--model', opts.model.trim());
  }
  return args;
}

/**
 * @param {unknown} value
 */
function nonNeg(value) {
  const n = Number(value);
  return Number.isFinite(n) && n >= 0 ? n : 0;
}

/**
 * Map a Claude result usage object onto dispatch's `{ input, output }`.
 * Cache tokens count as input; metrics only store those two fields.
 *
 * @param {any} event
 * @returns {{ input?: number, output?: number } | null}
 */
export function usageFromClaudeEvent(event) {
  const usage = event?.usage;
  if (!usage || typeof usage !== 'object') {
    return null;
  }
  /** @type {{ input?: number, output?: number }} */
  const parsed = {};
  if (
    usage.input_tokens != null ||
    usage.cache_read_input_tokens != null ||
    usage.cache_creation_input_tokens != null
  ) {
    parsed.input =
      nonNeg(usage.input_tokens) +
      nonNeg(usage.cache_read_input_tokens) +
      nonNeg(usage.cache_creation_input_tokens);
  }
  if (usage.output_tokens != null) {
    parsed.output = nonNeg(usage.output_tokens);
  }
  return parsed.input != null || parsed.output != null ? parsed : null;
}

/**
 * One stdout line from `--output-format stream-json`.
 *
 * @param {string} line
 * @returns {{ sessionId: string | null, done: boolean, ok?: boolean, error?: string, usage?: { input?: number, output?: number } | null } | null}
 */
export function parseClaudeStreamLine(line) {
  const trimmed = String(line || '').trim();
  if (!trimmed.startsWith('{')) {
    return null;
  }
  let event;
  try {
    event = JSON.parse(trimmed);
  } catch {
    return null;
  }
  if (!event || typeof event !== 'object') {
    return null;
  }
  const sessionId = event.session_id || event.sessionId || null;
  if (event.type !== 'result') {
    return sessionId ? { sessionId, done: false } : null;
  }
  const failed = event.is_error === true || (event.subtype && event.subtype !== 'success');
  let error = '';
  if (failed) {
    if (Array.isArray(event.errors) && event.errors.length) {
      error = event.errors.map(String).join('; ');
    } else if (typeof event.error === 'string' && event.error) {
      error = event.error;
    } else if (typeof event.result === 'string' && event.result) {
      error = event.result;
    } else {
      error = event.subtype || 'claude run failed';
    }
  }
  return {
    sessionId,
    done: true,
    ok: !failed,
    error,
    usage: usageFromClaudeEvent(event),
  };
}

/**
 * `~/.claude/projects` encodes the cwd by replacing every non-alphanumeric
 * character with `-`.
 *
 * @param {string} cwd
 */
export function claudeProjectDirName(cwd) {
  return path.resolve(cwd).replace(/[^a-zA-Z0-9]/g, '-');
}

/**
 * @param {string} sessionId
 */
function safeSessionFileName(sessionId) {
  if (!sessionId || /[\\/]/.test(sessionId) || sessionId.includes('..')) {
    return null;
  }
  return `${sessionId}.jsonl`;
}

/**
 * @param {string} sessionId
 * @param {{
 *   cwd?: string,
 *   home?: string,
 *   existsSync?: (p: string) => boolean,
 *   readdirSync?: (p: string) => string[],
 * }} [opts]
 * @returns {string | null}
 */
export function findClaudeSessionFile(sessionId, opts = {}) {
  const name = safeSessionFileName(sessionId);
  if (!name) {
    return null;
  }
  const exists = opts.existsSync || fs.existsSync;
  const home = opts.home || os.homedir();
  const projects = path.join(home, '.claude', 'projects');
  if (opts.cwd) {
    const direct = path.join(projects, claudeProjectDirName(opts.cwd), name);
    if (exists(direct)) {
      return direct;
    }
  }
  if (!exists(projects)) {
    return null;
  }
  let entries = [];
  try {
    entries = (opts.readdirSync || fs.readdirSync)(projects);
  } catch {
    return null;
  }
  for (const entry of entries) {
    const candidate = path.join(projects, entry, name);
    if (exists(candidate)) {
      return candidate;
    }
  }
  return null;
}

/**
 * @param {any} content
 */
export function textFromClaudeContent(content) {
  if (typeof content === 'string') {
    return content;
  }
  if (!Array.isArray(content)) {
    return '';
  }
  /** @type {string[]} */
  const parts = [];
  for (const part of content) {
    if (!part || typeof part !== 'object') {
      continue;
    }
    if (part.type === 'text' && part.text) {
      parts.push(String(part.text));
    } else if (part.type === 'tool_use' && part.name) {
      parts.push(`tool: ${part.name}`);
    } else if (part.type === 'tool_result') {
      const body = typeof part.content === 'string' ? part.content : '';
      parts.push(body ? `tool result: ${body.slice(0, 500)}` : 'tool result');
    }
  }
  return parts.join('\n');
}

/**
 * @param {any[]} events
 * @returns {Array<{ type: string, text: string }>}
 */
export function messagesFromClaudeEvents(events) {
  /** @type {Array<{ type: string, text: string }>} */
  const out = [];
  for (const event of events || []) {
    if (event?.type !== 'user' && event?.type !== 'assistant') {
      continue;
    }
    const text = textFromClaudeContent(event.message?.content ?? event.message);
    if (!text) {
      continue;
    }
    out.push({ type: event.type, text });
  }
  return out;
}

/**
 * @param {string} sessionId
 * @param {{ cwd?: string, home?: string, limit?: number }} [opts]
 * @returns {Array<{ type: string, text: string }>}
 */
export function readClaudeSessionMessages(sessionId, opts = {}) {
  const file = findClaudeSessionFile(sessionId, opts);
  if (!file) {
    throw new Error(`claude session not found: ${sessionId}`);
  }
  const events = fs
    .readFileSync(file, 'utf8')
    .split('\n')
    .filter((line) => line.trim())
    .map((line) => {
      try {
        return JSON.parse(line);
      } catch {
        return null;
      }
    })
    .filter(Boolean);
  const messages = messagesFromClaudeEvents(events);
  const limit = opts.limit ?? 200;
  return messages.slice(-limit);
}

/**
 * @param {{ sessionId: string, cwd?: string, home?: string, maxChars?: number }} opts
 */
export function claudeTranscriptTail(opts) {
  try {
    const messages = readClaudeSessionMessages(opts.sessionId, {
      cwd: opts.cwd,
      home: opts.home,
      limit: 50,
    });
    const text = messages.map((message) => `${message.type}: ${message.text}`).join('\n\n');
    return text.slice(-(opts.maxChars ?? 8000));
  } catch (err) {
    return `(transcript unavailable: ${err.message})`;
  }
}
