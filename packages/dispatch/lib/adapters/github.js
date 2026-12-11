/**
 * @typedef {object} GitHubPort
 * @property {(args: string[], opts?: object) => string} run
 */

import { gh as ghCli } from '../gh.js';

/**
 * Default GitHub adapter: shells out to `gh` (path from adapters.github.command).
 * @returns {GitHubPort}
 */
export function createGhCliAdapter() {
  return {
    run(args, opts = {}) {
      return ghCli(args, opts);
    },
  };
}

/** @type {GitHubPort | null} */
let active = null;

/** @param {GitHubPort} port */
export function setGitHubPort(port) {
  active = port;
}

/** @returns {GitHubPort} */
export function getGitHubPort() {
  if (!active) {
    active = createGhCliAdapter();
  }
  return active;
}
