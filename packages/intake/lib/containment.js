import { intakeHome, repoRoot } from './paths.js';

/**
 * @param {string} [root]
 * @returns {string[]}
 */
export function intakeApprovedBases(root = repoRoot()) {
  return [intakeHome(root)];
}
