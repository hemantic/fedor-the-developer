import { execFile } from 'node:child_process';
import { createCipheriv, createDecipheriv, pbkdf2Sync } from 'node:crypto';
import { DatabaseSync } from 'node:sqlite';
import os from 'node:os';
import path from 'node:path';
import { promisify } from 'node:util';

const execFileAsync = promisify(execFile);

/** @type {{ url: string, token: string, until: number } | null} */
let cache = null;

/**
 * @param {string} password
 * @param {string} encoded
 */
export function decryptSafeStorage(password, encoded) {
  const parsed = JSON.parse(encoded);
  const blob = Buffer.from(parsed.data);
  if (blob.subarray(0, 3).toString('utf8') !== 'v10') {
    throw new Error('Cursor secret has an unexpected format');
  }
  const key = safeStorageKey(password);
  const decipher = createDecipheriv('aes-128-cbc', key, Buffer.alloc(16, ' '));
  const plain = Buffer.concat([decipher.update(blob.subarray(3)), decipher.final()]);
  return plain.toString('utf8');
}

/**
 * @param {string} password
 * @param {string} text
 */
export function encryptSafeStorage(password, text) {
  const key = safeStorageKey(password);
  const cipher = createCipheriv('aes-128-cbc', key, Buffer.alloc(16, ' '));
  const encrypted = Buffer.concat([cipher.update(text, 'utf8'), cipher.final()]);
  const blob = Buffer.concat([Buffer.from('v10'), encrypted]);
  return JSON.stringify({ type: 'Buffer', data: [...blob] });
}

/**
 * @param {string} password
 */
function safeStorageKey(password) {
  return pbkdf2Sync(password, 'saltysalt', 1003, 16, 'sha1');
}

/**
 * @param {string} [dbPath]
 */
export function cursorStatePath(dbPath) {
  return (
    dbPath ||
    path.join(
      os.homedir(),
      'Library',
      'Application Support',
      'Cursor',
      'User',
      'globalStorage',
      'state.vscdb',
    )
  );
}

/**
 * @param {string} serverUrl
 * @param {string | undefined} dbPath
 * @param {string} password
 */
function readCursorMcpRecordChecked(serverUrl, dbPath, password) {
  const file = cursorStatePath(dbPath);
  const database = new DatabaseSync(file, { readOnly: true });
  try {
    const rows = database
      .prepare(`SELECT key, value FROM ItemTable WHERE key LIKE 'mcpOAuth%'`)
      .all();
    /** @type {Map<string, Record<string, string>>} */
    const groups = new Map();
    for (const row of rows) {
      const decoded = decodeOauthKey(String(row.key));
      if (!decoded) {
        continue;
      }
      const group = groups.get(decoded.id) || {};
      group[decoded.field] = sqliteText(row.value);
      groups.set(decoded.id, group);
    }
    const target = normalizeMcpUrl(serverUrl);
    for (const group of groups.values()) {
      if (
        !group.mcp_server_url ||
        !group.mcp_tokens ||
        !group.mcp_client_information ||
        !group.mcp_oauth_updated_at_ms
      ) {
        continue;
      }
      let url = '';
      try {
        url = JSON.parse(unwrapStored(password, group.mcp_server_url));
      } catch {
        continue;
      }
      if (normalizeMcpUrl(url) !== target) {
        continue;
      }
      return group;
    }
  } finally {
    database.close();
  }
  return null;
}

/**
 * @param {string} serverUrl
 */
function normalizeMcpUrl(serverUrl) {
  const url = new URL(serverUrl);
  return `${url.origin}${url.pathname.replace(/\/$/, '')}`;
}

/**
 * @param {string} key
 */
export function decodeOauthKey(key) {
  const encoded = key.split('.').slice(2).join('.');
  if (!encoded) {
    return null;
  }
  const pad = '='.repeat((4 - (encoded.length % 4)) % 4);
  let decoded = '';
  try {
    decoded = Buffer.from(encoded + pad, 'base64').toString('utf8');
  } catch {
    return null;
  }
  const match = decoded.match(/^\[(.+)\]\s+(\S+)$/);
  if (!match) {
    return null;
  }
  return { id: match[1], field: match[2] };
}

/**
 * @param {unknown} value
 */
/**
 * Encrypted fields are a Buffer JSON wrapper. Plain fields are stored as text.
 *
 * @param {string} password
 * @param {string} raw
 */
function unwrapStored(password, raw) {
  const text = sqliteText(raw);
  if (text.startsWith('{') && text.includes('"data"')) {
    return decryptSafeStorage(password, text);
  }
  return text;
}

function sqliteText(value) {
  if (typeof value === 'string') {
    return value;
  }
  if (Buffer.isBuffer(value)) {
    return value.toString('utf8');
  }
  return String(value ?? '');
}

/**
 * @param {typeof execFileAsync} execFileImpl
 */
async function cursorSafeStoragePassword(execFileImpl) {
  const { stdout } = await execFileImpl('security', [
    'find-generic-password',
    '-s',
    'Cursor Safe Storage',
    '-a',
    'Cursor Key',
    '-w',
  ]);
  const password = String(stdout || '').trim();
  if (!password) {
    throw new Error('Cursor Safe Storage password is empty');
  }
  return password;
}

/**
 * @param {object} tokens
 * @param {object} client
 * @param {typeof fetch} fetchImpl
 */
async function refreshCursorMcpTokens(tokens, client, fetchImpl) {
  const body = new URLSearchParams({
    grant_type: 'refresh_token',
    refresh_token: String(tokens.refresh_token || ''),
    client_id: String(client.client_id || ''),
  });
  const response = await fetchImpl('https://mcp.sentry.dev/oauth/token', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/x-www-form-urlencoded',
      Accept: 'application/json',
    },
    body,
    signal: AbortSignal.timeout(20_000),
  });
  if (!response.ok) {
    throw new Error(`Sentry MCP token refresh failed (${response.status})`);
  }
  return response.json();
}

export async function cursorMcpBearer(serverUrl, opts = {}) {
  const now = opts.now ?? Date.now();
  if (cache && cache.url === normalizeMcpUrl(serverUrl) && cache.until > now) {
    return cache.token;
  }
  const execFileImpl = opts.execFileImpl || execFileAsync;
  const password = await cursorSafeStoragePassword(execFileImpl);
  const group = readCursorMcpRecordChecked(serverUrl, opts.dbPath, password);
  if (!group) {
    return null;
  }
  const tokens = JSON.parse(unwrapStored(password, group.mcp_tokens));
  const client = JSON.parse(unwrapStored(password, group.mcp_client_information));
  const updatedAt = Number(JSON.parse(unwrapStored(password, group.mcp_oauth_updated_at_ms)));
  const expiresInMs = Number(tokens.expires_in) * 1000;
  const fresh =
    Number.isFinite(updatedAt) &&
    Number.isFinite(expiresInMs) &&
    now < updatedAt + expiresInMs - 60_000;
  const current = fresh
    ? tokens
    : await refreshCursorMcpTokens(tokens, client, opts.fetchImpl || fetch);
  if (!current?.access_token) {
    return null;
  }
  const until = fresh
    ? updatedAt + expiresInMs - 60_000
    : now + Number(current.expires_in || 0) * 1000 - 60_000;
  cache = {
    url: normalizeMcpUrl(serverUrl),
    token: current.access_token,
    until: until || now + 60_000,
  };
  return current.access_token;
}
