import path from 'node:path';
import { packageRoot } from './paths.js';

/**
 * @param {string} value
 */
function shQuote(value) {
  return `'${String(value).replaceAll("'", `'\\''`)}'`;
}

/**
 * Shell command that runs this package's CLI, not a copy inside the target repo.
 * Includes FEDOR_REPO_ROOT and FEDOR_CONFIG_DIR when the current process has them,
 * so a worktree can call back into the same dispatcher.
 */
export function dispatchCliInvocation() {
  /** @type {string[]} */
  const parts = [];
  if (process.env.FEDOR_REPO_ROOT) {
    parts.push(`FEDOR_REPO_ROOT=${shQuote(process.env.FEDOR_REPO_ROOT)}`);
  }
  if (process.env.FEDOR_CONFIG_DIR) {
    parts.push(`FEDOR_CONFIG_DIR=${shQuote(process.env.FEDOR_CONFIG_DIR)}`);
  }
  parts.push(shQuote(process.execPath));
  parts.push(shQuote(path.join(packageRoot(), 'cli.js')));
  return parts.join(' ');
}
