import fs from 'node:fs';
import path from 'node:path';
import { dispatchCliInvocation } from './cli-command.js';
import { ensureDir, slotDir } from './paths.js';

/**
 * @typedef {'primary'|'side'} ChatRole
 */

/**
 * @typedef {object} SlotChat
 * @property {string} id
 * @property {ChatRole} role
 * @property {string} [kind]
 * @property {string} [model]
 * @property {string} [createdAt]
 */

/**
 * Prompt kinds that always start a fresh SDK chat.
 * Post-publish review is a Codex CLI run and does not use this set; `review`
 * stays here so a stray SDK launch would still not resume the implement thread.
 */
export const FRESH_CHAT_KINDS = new Set([
  'fix-ci',
  'fix-prepush',
  'fix-conflict',
  'conflict',
  'review',
]);

/**
 * @param {string} worktree
 */
export function chatsJsonPath(worktree) {
  return path.join(slotDir(worktree), 'chats.json');
}

/**
 * Slot fields the catalog helpers read or write. Full Slot is fine; tests
 * may pass a partial object.
 *
 * @typedef {{
 *   agentId?: string,
 *   primaryAgentId?: string,
 *   chats?: SlotChat[],
 *   claimedAt?: string,
 *   worktree?: string,
 * }} ChatSlot
 */

/**
 * Migrate a legacy single-agentId slot into the chat catalog.
 *
 * @param {ChatSlot} slot
 * @returns {ChatSlot}
 */
export function ensureChatCatalog(slot) {
  if (!Array.isArray(slot.chats)) {
    slot.chats = [];
  }
  if (!slot.primaryAgentId && slot.agentId) {
    slot.primaryAgentId = slot.agentId;
  }
  if (slot.primaryAgentId && !slot.chats.some((chat) => chat.id === slot.primaryAgentId)) {
    slot.chats.push({
      id: slot.primaryAgentId,
      role: 'primary',
      kind: 'primary',
      createdAt: slot.claimedAt || new Date().toISOString(),
    });
  }
  return slot;
}

/**
 * Agent id to resume for this launch. Fresh kinds get no id (new chat).
 * Everything else resumes the primary thread, or the current agent for
 * `resume` so a broken side chat continues itself.
 *
 * @param {ChatSlot} slot
 * @param {string} [promptKind]
 * @returns {string|undefined}
 */
export function agentIdForLaunch(slot, promptKind) {
  ensureChatCatalog(slot);
  if (promptKind && FRESH_CHAT_KINDS.has(promptKind)) {
    return undefined;
  }
  if (promptKind === 'resume') {
    return slot.agentId || slot.primaryAgentId || undefined;
  }
  return slot.primaryAgentId || slot.agentId || undefined;
}

/**
 * Record a chat that appeared in run-meta. First id becomes primary.
 *
 * @param {ChatSlot} slot
 * @param {{ agentId: string, kind?: string|null, model?: string|null, createdAt?: string }} meta
 * @returns {boolean} true when a new catalog entry was added
 */
export function recordChatFromMeta(slot, meta) {
  if (!meta?.agentId) {
    return false;
  }
  ensureChatCatalog(slot);
  const existing = slot.chats.find((chat) => chat.id === meta.agentId);
  if (existing) {
    if (meta.kind && !existing.kind) {
      existing.kind = meta.kind;
    }
    if (meta.model && !existing.model) {
      existing.model = meta.model;
    }
    slot.agentId = meta.agentId;
    return false;
  }

  const isPrimary = !slot.primaryAgentId;
  const kind = meta.kind || (isPrimary ? 'primary' : 'side');
  const role = /** @type {ChatRole} */ (isPrimary || kind === 'primary' ? 'primary' : 'side');
  /** @type {SlotChat} */
  const entry = {
    id: meta.agentId,
    role,
    kind,
    createdAt: meta.createdAt || new Date().toISOString(),
  };
  if (meta.model) {
    entry.model = meta.model;
  }
  slot.chats.push(entry);
  slot.agentId = meta.agentId;
  if (isPrimary || role === 'primary') {
    slot.primaryAgentId = meta.agentId;
  }
  return true;
}

/**
 * Write the operator/agent-facing catalog beside the worktree.
 *
 * @param {string} worktree
 * @param {ChatSlot} slot
 */
export function writeChatsJson(worktree, slot) {
  if (!worktree) {
    return;
  }
  ensureChatCatalog(slot);
  ensureDir(slotDir(worktree));
  const payload = {
    primaryAgentId: slot.primaryAgentId || null,
    currentAgentId: slot.agentId || null,
    chats: slot.chats,
  };
  const file = chatsJsonPath(worktree);
  const tmp = `${file}.tmp-${process.pid}`;
  fs.writeFileSync(tmp, `${JSON.stringify(payload, null, 2)}\n`);
  fs.renameSync(tmp, file);
}

/**
 * One prompt line pointing at the on-disk catalog.
 */
export function chatsCatalogLine() {
  return `Other chats for this slot are listed in \`.dispatch/chats.json\`. Their text is not in this prompt. Read one with \`${dispatchCliInvocation()} chat <id>\` when you need it.`;
}
