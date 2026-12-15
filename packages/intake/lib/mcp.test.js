import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {
  callMcpTool,
  McpAuthError,
  redactSecrets,
  resolveMcpServer,
  takeMcpMessages,
  unwrapToolResult,
} from './mcp.js';

test('reads content-length frames and skips log lines', () => {
  const body = JSON.stringify({ jsonrpc: '2.0', id: 1, result: { ok: true } });
  const frame = Buffer.from(
    `noise\nContent-Length: ${Buffer.byteLength(body)}\r\n\r\n${body}`,
    'utf8',
  );
  const taken = takeMcpMessages(frame);
  assert.equal(taken.messages.length, 1);
  assert.equal(taken.messages[0].result.ok, true);
  assert.equal(taken.rest.length, 0);
});

test('redacts grafana and sentry tokens', () => {
  const text = redactSecrets('Bearer glsa_abc123 and sntrys_secret');
  assert.equal(text.includes('glsa_abc123'), false);
  assert.equal(text.includes('sntrys_secret'), false);
});

test('unwraps text JSON tool results', () => {
  const value = unwrapToolResult({ content: [{ type: 'text', text: '{"issues":[1]}' }] });
  assert.deepEqual(value, { issues: [1] });
});

test('resolves a user server before a plugin server', () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'intake-mcp-'));
  const cursor = path.join(home, '.cursor');
  fs.mkdirSync(path.join(cursor, 'plugins', 'cache', 'cursor-public', 'sentry', '1'), {
    recursive: true,
  });
  fs.writeFileSync(
    path.join(cursor, 'mcp.json'),
    JSON.stringify({ mcpServers: { grafana: { command: 'uvx', args: ['mcp-grafana'] } } }),
  );
  fs.writeFileSync(
    path.join(cursor, 'plugins', 'cache', 'cursor-public', 'sentry', '1', 'mcp.json'),
    JSON.stringify({ mcpServers: { sentry: { url: 'https://mcp.sentry.dev/mcp' } } }),
  );
  assert.equal(resolveMcpServer('grafana', { home }).command, 'uvx');
  assert.equal(resolveMcpServer('sentry', { home }).url, 'https://mcp.sentry.dev/mcp');
  assert.equal(resolveMcpServer('missing', { home }), null);
});

test('falls back to Claude and repo mcp configs', () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'intake-mcp-claude-'));
  const repoRoot = fs.mkdtempSync(path.join(os.tmpdir(), 'intake-mcp-repo-'));
  fs.writeFileSync(
    path.join(home, '.claude.json'),
    JSON.stringify({ mcpServers: { sentry: { command: 'npx', args: ['@sentry/mcp'] } } }),
  );
  fs.writeFileSync(
    path.join(repoRoot, '.mcp.json'),
    JSON.stringify({
      mcpServers: {
        grafana: {
          url: 'https://grafana.example/mcp',
          headers: { Authorization: 'Bearer glsa_test' },
        },
      },
    }),
  );
  assert.equal(resolveMcpServer('sentry', { home }).command, 'npx');
  assert.equal(resolveMcpServer('grafana', { home, repoRoot }).url, 'https://grafana.example/mcp');
  assert.equal(
    resolveMcpServer('grafana', { home, repoRoot }).headers.Authorization,
    'Bearer glsa_test',
  );
});

test('http 401 is an auth error and does not include the response body', async () => {
  await assert.rejects(
    () =>
      callMcpTool(
        'sentry',
        'search_issues',
        {},
        {
          server: { name: 'sentry', url: 'https://mcp.example/mcp' },
          fetchImpl: async () => ({
            status: 401,
            ok: false,
            headers: { get: () => '' },
            text: async () => 'secret-body',
          }),
        },
      ),
    (error) => error instanceof McpAuthError && !String(error.message).includes('secret-body'),
  );
});
