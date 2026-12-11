import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {
  agentIdForLaunch,
  ensureChatCatalog,
  recordChatFromMeta,
  writeChatsJson,
} from './chats.js';

/**
 * @returns {import('./chats.js').ChatSlot}
 */
function slotWith(fields) {
  return fields;
}

test('legacy slot without catalog treats agentId as primary', () => {
  const slot = slotWith({ agentId: 'agent-old' });
  ensureChatCatalog(slot);
  assert.equal(slot.primaryAgentId, 'agent-old');
  assert.equal(slot.chats?.length, 1);
  assert.equal(slot.chats?.[0].role, 'primary');
  assert.equal(agentIdForLaunch(slot, 'follow-up'), 'agent-old');
  assert.equal(agentIdForLaunch(slot, 'implement'), 'agent-old');
});

test('fix and review launches start a fresh chat', () => {
  const slot = slotWith({
    agentId: 'agent-primary',
    primaryAgentId: 'agent-primary',
    chats: [{ id: 'agent-primary', role: 'primary', kind: 'implement' }],
  });
  assert.equal(agentIdForLaunch(slot, 'fix-ci'), undefined);
  assert.equal(agentIdForLaunch(slot, 'fix-prepush'), undefined);
  assert.equal(agentIdForLaunch(slot, 'fix-conflict'), undefined);
  assert.equal(agentIdForLaunch(slot, 'conflict'), undefined);
  assert.equal(agentIdForLaunch(slot, 'review'), undefined);
});

test('follow-up and plan resume the primary chat, not the last side chat', () => {
  const slot = slotWith({
    agentId: 'agent-fix',
    primaryAgentId: 'agent-primary',
    chats: [
      { id: 'agent-primary', role: 'primary', kind: 'implement' },
      { id: 'agent-fix', role: 'side', kind: 'fix-ci' },
    ],
  });
  assert.equal(agentIdForLaunch(slot, 'follow-up'), 'agent-primary');
  assert.equal(agentIdForLaunch(slot, 'plan'), 'agent-primary');
  assert.equal(agentIdForLaunch(slot, 'implement'), 'agent-primary');
  assert.equal(agentIdForLaunch(slot, 'release'), 'agent-primary');
});

test('resume continues the chat that just broke', () => {
  const slot = slotWith({
    agentId: 'agent-fix',
    primaryAgentId: 'agent-primary',
    chats: [
      { id: 'agent-primary', role: 'primary', kind: 'implement' },
      { id: 'agent-fix', role: 'side', kind: 'fix-ci' },
    ],
  });
  assert.equal(agentIdForLaunch(slot, 'resume'), 'agent-fix');
});

test('recordChatFromMeta adds side chats and writes chats.json', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-chats-'));
  const slot = slotWith({ worktree: dir, agentId: 'agent-primary' });
  ensureChatCatalog(slot);
  const added = recordChatFromMeta(slot, {
    agentId: 'agent-review',
    kind: 'review',
    model: 'composer-2.5',
  });
  assert.equal(added, true);
  assert.equal(slot.primaryAgentId, 'agent-primary');
  assert.equal(slot.agentId, 'agent-review');
  assert.equal(slot.chats?.length, 2);
  assert.equal(slot.chats?.[1].role, 'side');
  writeChatsJson(dir, slot);
  const written = JSON.parse(fs.readFileSync(path.join(dir, '.dispatch', 'chats.json'), 'utf8'));
  assert.equal(written.primaryAgentId, 'agent-primary');
  assert.equal(written.currentAgentId, 'agent-review');
  assert.equal(written.chats.length, 2);
});
