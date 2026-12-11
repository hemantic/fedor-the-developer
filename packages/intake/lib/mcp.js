import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { cursorMcpBearer } from './cursor-auth.js';

export class McpAuthError extends Error {
  /**
   * @param {string} serverName
   */
  constructor(serverName) {
    super(`MCP server "${serverName}" is not authorized for the intake daemon`);
    this.name = 'McpAuthError';
    this.code = 'MCP_AUTH';
  }
}

/**
 * @param {string} text
 */
export function redactSecrets(text) {
  return String(text)
    .replace(/glsa_[A-Za-z0-9_-]+/g, 'glsa_[redacted]')
    .replace(/Bearer\s+\S+/gi, 'Bearer [redacted]')
    .replace(/sntrys_[A-Za-z0-9_-]+/g, 'sntrys_[redacted]');
}

/**
 * Pull complete MCP frames out of a byte buffer.
 * Accepts Content-Length framing and newline-delimited JSON.
 *
 * @param {Buffer} buffer
 */
export function takeMcpMessages(buffer) {
  /** @type {object[]} */
  const messages = [];
  let rest = buffer;
  while (rest.length > 0) {
    const headerEnd = rest.indexOf('\r\n\r\n');
    const newline = rest.indexOf('\n');
    const headerLooksLikeLength =
      headerEnd !== -1 &&
      rest.subarray(0, headerEnd).toString('utf8').toLowerCase().includes('content-length');
    if (!headerLooksLikeLength && newline !== -1 && (headerEnd === -1 || newline < headerEnd)) {
      const line = rest.subarray(0, newline).toString('utf8').trim();
      rest = rest.subarray(newline + 1);
      if (!line.startsWith('{')) {
        continue;
      }
      messages.push(JSON.parse(line));
      continue;
    }
    if (headerEnd === -1) {
      break;
    }
    const header = rest.subarray(0, headerEnd).toString('utf8');
    const match = header.match(/content-length:\s*(\d+)/i);
    if (!match) {
      break;
    }
    const length = Number(match[1]);
    const start = headerEnd + 4;
    if (rest.length < start + length) {
      break;
    }
    messages.push(JSON.parse(rest.subarray(start, start + length).toString('utf8')));
    rest = rest.subarray(start + length);
  }
  return { messages, rest };
}

/**
 * @param {object} message
 */
function encodeMessage(message) {
  return Buffer.from(`${JSON.stringify(message)}\n`, 'utf8');
}

/**
 * @param {string} name
 * @param {{ home?: string, configPath?: string }} [opts]
 */
export function resolveMcpServer(name, opts = {}) {
  const home = opts.home || os.homedir();
  const configPath =
    opts.configPath || process.env.INTAKE_MCP_CONFIG || path.join(home, '.cursor', 'mcp.json');
  const fromFile = readServer(configPath, name);
  if (fromFile) {
    return fromFile;
  }
  const cache = path.join(home, '.cursor', 'plugins', 'cache', 'cursor-public');
  if (!fs.existsSync(cache)) {
    return null;
  }
  for (const vendor of fs.readdirSync(cache)) {
    const vendorDir = path.join(cache, vendor);
    let versions = [];
    try {
      versions = fs.readdirSync(vendorDir);
    } catch {
      continue;
    }
    for (const version of versions) {
      const found = readServer(path.join(vendorDir, version, 'mcp.json'), name);
      if (found) {
        return found;
      }
    }
  }
  return null;
}

/**
 * @param {string} file
 * @param {string} name
 */
function readServer(file, name) {
  if (!fs.existsSync(file)) {
    return null;
  }
  const parsed = JSON.parse(fs.readFileSync(file, 'utf8'));
  const server = parsed?.mcpServers?.[name];
  if (!server) {
    return null;
  }
  return { name, ...server };
}

/**
 * @param {object | null | undefined} result
 */
export function unwrapToolResult(result) {
  if (result == null) {
    return null;
  }
  if (result.structuredContent && typeof result.structuredContent === 'object') {
    return result.structuredContent;
  }
  const text = Array.isArray(result.content)
    ? result.content.find((item) => item?.type === 'text' && typeof item.text === 'string')?.text
    : null;
  if (typeof text === 'string') {
    try {
      return JSON.parse(text);
    } catch {
      return text;
    }
  }
  return result;
}

/**
 * @param {string} serverName
 * @param {string} toolName
 * @param {object} args
 * @param {{ home?: string, configPath?: string, server?: object, useCursorAuth?: boolean, fetchImpl?: typeof fetch, spawnImpl?: typeof spawn }} [opts]
 */
export async function callMcpTool(serverName, toolName, args, opts = {}) {
  const server = opts.server || resolveMcpServer(serverName, opts);
  if (!server) {
    const error = /** @type {NodeJS.ErrnoException} */ (
      new Error(`MCP server "${serverName}" is not configured`)
    );
    error.code = 'MCP_MISSING';
    throw error;
  }
  if (server.url) {
    return callHttp(server, toolName, args, opts.fetchImpl || fetch, {
      useCursorAuth: opts.useCursorAuth ?? !opts.fetchImpl,
    });
  }
  if (!server.command) {
    const error = /** @type {NodeJS.ErrnoException} */ (
      new Error(`MCP server "${serverName}" has no command or url`)
    );
    error.code = 'MCP_MISSING';
    throw error;
  }
  return callStdio(server, toolName, args, opts.spawnImpl || spawn);
}

/**
 * @param {object} server
 * @param {string} toolName
 * @param {object} args
 * @param {typeof fetch} fetchImpl
 * @param {{ useCursorAuth?: boolean }} [opts]
 */
async function callHttp(server, toolName, args, fetchImpl, opts = {}) {
  const headers = {
    'Content-Type': 'application/json',
    Accept: 'application/json, text/event-stream',
    ...(server.headers || {}),
  };
  if (!headers.Authorization && !headers.authorization && opts.useCursorAuth !== false) {
    const token = await cursorMcpBearer(server.url);
    if (token) {
      headers.Authorization = `Bearer ${token}`;
    }
  }
  const opened = await postRpc(fetchImpl, server, headers, {
    jsonrpc: '2.0',
    id: 1,
    method: 'initialize',
    params: {
      protocolVersion: '2024-11-05',
      capabilities: {},
      clientInfo: { name: 'zetique-intake', version: '1' },
    },
  });
  const session = opened.session;
  const callHeaders = session ? { ...headers, 'mcp-session-id': session } : headers;
  const called = await postRpc(fetchImpl, server, callHeaders, {
    jsonrpc: '2.0',
    id: 2,
    method: 'tools/call',
    params: { name: toolName, arguments: args },
  });
  return toolResult(server.name, called.message);
}

/**
 * @param {typeof fetch} fetchImpl
 * @param {{ name: string, url: string }} server
 * @param {Record<string, string>} headers
 * @param {object} body
 */
async function postRpc(fetchImpl, server, headers, body) {
  const response = await fetchImpl(server.url, {
    method: 'POST',
    headers,
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(20_000),
  });
  if (response.status === 401 || response.status === 403) {
    throw new McpAuthError(server.name);
  }
  const text = await response.text();
  if (!response.ok) {
    throw new Error(redactSecrets(`MCP HTTP ${response.status}: ${text.slice(0, 180)}`));
  }
  const message = parseHttpMessage(text);
  const session = response.headers?.get?.('mcp-session-id') || '';
  return { message, session };
}

/**
 * @param {string} text
 */
function parseHttpMessage(text) {
  const trimmed = text.trim();
  if (!trimmed) {
    return null;
  }
  if (trimmed.startsWith('{')) {
    return JSON.parse(trimmed);
  }
  const data = trimmed
    .split('\n')
    .filter((line) => line.startsWith('data:'))
    .map((line) => line.slice(5).trim())
    .filter(Boolean);
  const last = data.at(-1);
  return last ? JSON.parse(last) : null;
}

/**
 * @param {object} server
 * @param {string} toolName
 * @param {object} args
 * @param {typeof spawn} spawnImpl
 */
function callStdio(server, toolName, args, spawnImpl) {
  return new Promise((resolve, reject) => {
    const child = spawnImpl(server.command, server.args || [], {
      env: { ...process.env, ...(server.env || {}) },
      stdio: ['pipe', 'pipe', 'pipe'],
    });
    /** @type {Buffer<ArrayBufferLike>} */
    let buffer = Buffer.alloc(0);
    /** @type {object[]} */
    const pending = [];
    let stderr = '';
    let settled = false;
    /** @type {((message: object) => void) | null} */
    let waiter = null;

    const finish = (error, value) => {
      if (settled) {
        return;
      }
      settled = true;
      clearTimeout(timer);
      child.kill('SIGTERM');
      if (error) {
        reject(error);
      } else {
        resolve(value);
      }
    };

    const timer = setTimeout(() => {
      finish(new Error(`MCP server "${server.name}" timed out`));
    }, 45_000);

    const push = (message) => {
      if (waiter) {
        const resolveWait = waiter;
        waiter = null;
        resolveWait(message);
        return;
      }
      pending.push(message);
    };

    child.stdout.on('data', (chunk) => {
      buffer = Buffer.concat([buffer, chunk]);
      try {
        const taken = takeMcpMessages(buffer);
        buffer = taken.rest;
        for (const message of taken.messages) {
          push(message);
        }
      } catch (error) {
        finish(error);
      }
    });
    child.stderr.on('data', (chunk) => {
      stderr = redactSecrets(`${stderr}${chunk.toString('utf8')}`).slice(-500);
    });
    child.on('error', (error) => finish(error));
    child.on('exit', (code) => {
      if (!settled) {
        finish(new Error(redactSecrets(`MCP server "${server.name}" exited ${code}: ${stderr}`)));
      }
    });

    const next = () => {
      if (pending.length) {
        return Promise.resolve(pending.shift());
      }
      return new Promise((resolveWait) => {
        waiter = resolveWait;
      });
    };

    const request = async (id, method, params) => {
      child.stdin.write(encodeMessage({ jsonrpc: '2.0', id, method, params }));
      for (;;) {
        const message = await next();
        if (message.id !== id) {
          continue;
        }
        if (message.error) {
          throw new Error(redactSecrets(message.error.message || `MCP ${method} failed`));
        }
        return message.result;
      }
    };

    (async () => {
      await request(1, 'initialize', {
        protocolVersion: '2024-11-05',
        capabilities: {},
        clientInfo: { name: 'zetique-intake', version: '1' },
      });
      child.stdin.write(encodeMessage({ jsonrpc: '2.0', method: 'notifications/initialized' }));
      const result = await request(2, 'tools/call', { name: toolName, arguments: args });
      finish(null, toolResult(server.name, { result }));
    })().catch((error) => finish(error));
  });
}

/**
 * @param {string} serverName
 * @param {object | null} message
 */
function toolResult(serverName, message) {
  if (message?.error) {
    throw new Error(redactSecrets(message.error.message || `MCP server "${serverName}" failed`));
  }
  const result = message?.result;
  if (result?.isError) {
    const text = unwrapToolResult(result);
    throw new Error(
      redactSecrets(typeof text === 'string' ? text : `MCP server "${serverName}" tool failed`),
    );
  }
  return unwrapToolResult(result);
}
