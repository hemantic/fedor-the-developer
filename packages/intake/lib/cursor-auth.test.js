import assert from 'node:assert/strict';
import test from 'node:test';
import { decodeOauthKey, decryptSafeStorage, encryptSafeStorage } from './cursor-auth.js';

test('safe storage round-trips without keeping the password in the cipher text', () => {
  const password = 'test-password';
  const encoded = encryptSafeStorage(password, JSON.stringify({ access_token: 'secret-token' }));
  assert.equal(encoded.includes('secret-token'), false);
  assert.deepEqual(JSON.parse(decryptSafeStorage(password, encoded)), {
    access_token: 'secret-token',
  });
});

test('oauth key names decode to an id and a field', () => {
  const encoded = Buffer.from('[plugin-sentry-sentry] mcp_tokens', 'utf8')
    .toString('base64')
    .replace(/=+$/, '');
  const decoded = decodeOauthKey(`mcpOAuth.global.${encoded}`);
  assert.equal(decoded.id, 'plugin-sentry-sentry');
  assert.equal(decoded.field, 'mcp_tokens');
});
