import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { agentCliCommand, slotDir } from './paths.js';

const CHAT_ID_RE =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * @param {string} file
 */
function isExecutable(file) {
  try {
    fs.accessSync(file, fs.constants.X_OK);
    return true;
  } catch {
    return false;
  }
}

/**
 * Directories searched for the Cursor CLI, including the user install even
 * when launchd PATH omitted it.
 *
 * @param {NodeJS.ProcessEnv} [env]
 */
export function cliSearchDirs(env = process.env) {
  const fromPath = String(env.PATH || '')
    .split(path.delimiter)
    .filter(Boolean);
  return [
    ...fromPath,
    path.join(os.homedir(), '.local', 'bin'),
    '/opt/homebrew/bin',
    '/usr/local/bin',
  ].filter((dir, index, all) => dir && all.indexOf(dir) === index);
}

/**
 * @param {string} name
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {string | null}
 */
export function findCliExecutable(name, env = process.env) {
  if (!name) {
    return null;
  }
  if (name.includes('/') || name.includes('\\')) {
    return isExecutable(name) ? name : null;
  }
  for (const dir of cliSearchDirs(env)) {
    const full = path.join(dir, name);
    if (isExecutable(full)) {
      return full;
    }
  }
  return null;
}

/**
 * Resolve the Cursor CLI binary. The schema default `cursor` falls through
 * to `agent` / `cursor-agent` when that wrapper is not installed.
 *
 * @param {string} [configured]
 * @param {NodeJS.ProcessEnv} [env]
 */
export function resolveAgentCliCommand(configured = agentCliCommand(), env = process.env) {
  /** @type {string[]} */
  const names = [];
  if (env.FEDOR_AGENT_COMMAND) {
    names.push(env.FEDOR_AGENT_COMMAND);
  }
  if (configured) {
    names.push(configured);
  }
  names.push('agent', 'cursor-agent', 'cursor');
  const seen = new Set();
  for (const name of names) {
    if (!name || seen.has(name)) {
      continue;
    }
    seen.add(name);
    const found = findCliExecutable(name, env);
    if (found) {
      return found;
    }
  }
  throw new Error(`CLI agent binary not found (${[...seen].join(', ')})`);
}

/**
 * `cursor` is a wrapper (`cursor agent …`). `agent` and `cursor-agent` are
 * the CLI itself.
 *
 * @param {string} command
 */
export function cliUsesAgentSubcommand(command) {
  return path.basename(command) === 'cursor';
}

/**
 * Chat ids from `agent create-chat` are UUIDs. Synthetic `cli-<pid>` ids
 * must not be passed to `--resume`.
 *
 * @param {string | null | undefined} agentId
 */
export function isCliChatId(agentId) {
  return Boolean(agentId && CHAT_ID_RE.test(String(agentId).trim()));
}

/**
 * @param {string} stdout
 */
export function parseCreatedChatId(stdout) {
  const lines = String(stdout || '')
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);
  for (let i = lines.length - 1; i >= 0; i -= 1) {
    if (isCliChatId(lines[i])) {
      return lines[i];
    }
  }
  return null;
}

/**
 * @param {{
 *   command: string,
 *   prompt: string,
 *   model?: string | null,
 *   chatId?: string | null,
 *   worktree?: string | null,
 * }} opts
 */
export function buildAgentCliArgs(opts) {
  /** @type {string[]} */
  const args = [];
  if (cliUsesAgentSubcommand(opts.command)) {
    args.push('agent');
  }
  args.push(
    '--print',
    '--force',
    '--trust',
    '--approve-mcps',
    '--sandbox',
    'disabled',
    '--output-format',
    'stream-json',
  );
  if (opts.worktree) {
    args.push('--workspace', opts.worktree);
  }
  if (opts.model) {
    args.push('--model', opts.model);
  }
  if (isCliChatId(opts.chatId)) {
    args.push('--resume', String(opts.chatId));
  }
  args.push(opts.prompt);
  return args;
}

/**
 * @param {string} command
 */
export function createChatArgs(command) {
  return cliUsesAgentSubcommand(command) ? ['agent', 'create-chat'] : ['create-chat'];
}

/**
 * @param {string} command
 * @param {string} worktree
 * @param {NodeJS.ProcessEnv} [env]
 */
export function createCliChat(command, worktree, env = process.env) {
  const result = spawnSync(command, createChatArgs(command), {
    cwd: worktree,
    encoding: 'utf8',
    env,
    timeout: 30_000,
  });
  if (result.error) {
    throw new Error(`CLI agent binary not found (${command}): ${result.error.message}`);
  }
  const chatId = parseCreatedChatId(result.stdout || '');
  if (result.status !== 0 || !chatId) {
    const detail = (result.stderr || result.stdout || `exit ${result.status}`).trim();
    throw new Error(`CLI create-chat failed: ${detail}`);
  }
  return chatId;
}

/**
 * @param {unknown} value
 * @returns {string | null}
 */
export function chatIdFromCliEvent(value) {
  if (!value || typeof value !== 'object') {
    return null;
  }
  const row = /** @type {Record<string, unknown>} */ (value);
  for (const key of ['session_id', 'sessionId', 'chatId', 'chat_id', 'conversation_id']) {
    const candidate = row[key];
    if (typeof candidate === 'string' && isCliChatId(candidate)) {
      return candidate;
    }
  }
  return null;
}

/**
 * @param {string} line
 * @returns {Record<string, unknown> | null}
 */
export function parseCliJsonLine(line) {
  const trimmed = String(line || '').trim();
  if (!trimmed.startsWith('{')) {
    return null;
  }
  try {
    const parsed = JSON.parse(trimmed);
    return parsed && typeof parsed === 'object' ? parsed : null;
  } catch {
    return null;
  }
}

/**
 * @param {unknown} event
 */
export function textFromCliEvent(event) {
  if (!event || typeof event !== 'object') {
    return '';
  }
  const row = /** @type {Record<string, any>} */ (event);
  if (typeof row.result === 'string') {
    return row.result;
  }
  if (typeof row.text === 'string') {
    return row.text;
  }
  const message = row.message;
  if (typeof message === 'string') {
    return message;
  }
  if (message && typeof message === 'object') {
    if (typeof message.content === 'string') {
      return message.content;
    }
    if (Array.isArray(message.content)) {
      return message.content
        .map((part) => (typeof part === 'string' ? part : part?.text || ''))
        .filter(Boolean)
        .join('\n');
    }
  }
  if (Array.isArray(row.content)) {
    return row.content
      .map((part) => (typeof part === 'string' ? part : part?.text || ''))
      .filter(Boolean)
      .join('\n');
  }
  return '';
}

/**
 * @param {string} worktree
 */
export function cliTranscriptPath(worktree) {
  return path.join(slotDir(worktree), 'cli-transcript.log');
}

/**
 * @param {string} worktree
 * @param {number} [maxChars]
 */
export function readCliTranscriptTail(worktree, maxChars = 8000) {
  const file = cliTranscriptPath(worktree);
  if (!worktree || !fs.existsSync(file)) {
    return '';
  }
  const text = fs.readFileSync(file, 'utf8');
  return text.slice(-maxChars);
}

/**
 * @param {string} worktree
 * @param {number} [limit]
 * @returns {Array<{ type: string, text: string }>}
 */
export function readCliTranscriptMessages(worktree, limit = 200) {
  const file = cliTranscriptPath(worktree);
  if (!worktree || !fs.existsSync(file)) {
    return [];
  }
  const lines = fs.readFileSync(file, 'utf8').split('\n');
  /** @type {Array<{ type: string, text: string }>} */
  const messages = [];
  for (const line of lines) {
    const event = parseCliJsonLine(line);
    if (!event) {
      continue;
    }
    const text = textFromCliEvent(event);
    if (!text) {
      continue;
    }
    messages.push({
      type: String(event.type || event.subtype || 'assistant'),
      text,
    });
  }
  if (messages.length === 0) {
    const tail = readCliTranscriptTail(worktree);
    return tail ? [{ type: 'assistant', text: tail }] : [];
  }
  return messages.slice(-Math.max(1, limit));
}
