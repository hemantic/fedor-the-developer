import path from 'node:path';
import { getFedorConfig } from '@fedor/core';
import { repoRoot } from './paths.js';

/**
 * @param {string} command
 * @returns {string[]}
 */
export function splitCommand(command) {
  return String(command || '')
    .trim()
    .split(/\s+/)
    .filter(Boolean);
}

/**
 * Argv for a profile command. A relative script path is resolved under `cwd`
 * so a script that changes directory from `$0` stays in the worktree.
 *
 * @param {string|null|undefined} command
 * @param {string} cwd
 * @returns {{ cmd: string, args: string[] } | null}
 */
export function commandArgv(command, cwd) {
  const parts = splitCommand(command || '');
  if (parts.length === 0) {
    return null;
  }
  const args = parts.slice(1).map((arg) => {
    if (arg.startsWith('-') || arg.includes('=')) {
      return arg;
    }
    if (arg.includes('/') || arg.endsWith('.sh')) {
      return path.resolve(cwd, arg);
    }
    return arg;
  });
  return { cmd: parts[0], args };
}

/**
 * Project hooks from the merged fedor config. Null means the step does not
 * run. The Zetique profile sets the CRM commands; other targets leave them empty.
 *
 * @param {string} [root]
 */
export function projectHooks(root = repoRoot()) {
  const stateMachine = getFedorConfig(root).stateMachine;
  return {
    provisionCommand: stateMachine.provisionCommand,
    devCommand: stateMachine.devCommand,
    stopDevCommand: stateMachine.stopDevCommand,
    formatCommand: stateMachine.formatCommand,
    prepushCommand: stateMachine.prepushCommand,
    composerVendorGate: stateMachine.composerVendorGate,
  };
}
