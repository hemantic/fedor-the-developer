/**
 * @typedef {object} AgentStartResult
 * @property {string} agentId
 * @property {string} runId
 * @property {number} pid
 */

/**
 * @typedef {object} AgentRunnerPort
 * @property {(opts: { worktree: string, prompt: string, agentId?: string, model?: string }) => Promise<AgentStartResult>} start
 * @property {(opts: { worktree: string, agentId?: string, runId?: string, pid?: number }) => Promise<void>} cancel
 */

import { spawnAgentRun, startAgentRun, stopLocalRun } from '../agent.js';
import { agentAdapterKind } from '../paths.js';

/**
 * Thin port over the existing spawn/start helpers (SDK or CLI via agentAdapterKind).
 * @returns {AgentRunnerPort}
 */
export function createDefaultAgentAdapter() {
  return {
    async start(opts) {
      const started = await startAgentRun({
        worktree: opts.worktree,
        prompt: opts.prompt,
        agentId: opts.agentId,
      });
      return { agentId: started.agentId, runId: started.runId, pid: 0 };
    },
    async cancel(opts) {
      stopLocalRun(opts.worktree);
    },
  };
}

export function createCursorSdkAdapter() {
  return createDefaultAgentAdapter();
}

export function createCursorCliAdapter() {
  return createDefaultAgentAdapter();
}

/** @type {AgentRunnerPort | null} */
let active = null;

/**
 * @param {string} [_root]
 * @returns {AgentRunnerPort}
 */
export function getAgentRunner(_root = process.cwd()) {
  if (active) {
    return active;
  }
  // kind is read so config is exercised; both kinds share the same spawn path today
  void agentAdapterKind(_root);
  active = createDefaultAgentAdapter();
  return active;
}

/** @param {AgentRunnerPort} port */
export function setAgentRunner(port) {
  active = port;
}

export function resetAgentRunner() {
  active = null;
}

// keep spawnAgentRun referenced for callers that want fire-and-forget
void spawnAgentRun;
