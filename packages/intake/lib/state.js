import fs from 'node:fs';
import path from 'node:path';
import { ensureDir, statePath } from './paths.js';

/**
 * @typedef {object} IntakeState
 * @property {string | null} lastTickAt
 * @property {string | null} lastQualityScanAt
 * @property {string | null} sentryCursor
 * @property {string | null} grafanaCursor
 * @property {string | null} aikidoCursor
 * @property {string | null} prodSha
 * @property {string | null} previousProdSha
 * @property {string[]} autoShippedShas
 * @property {boolean} deployTrainStopped
 * @property {string | null} deployTrainReason
 * @property {string | null} lastDeployAt
 * @property {string | null} lastDeployError
 * @property {boolean} deployInFlight
 * @property {{ phpstan?: number, jscpdPhp?: number, jscpdJs?: number } | null} qualitySnapshot
 * @property {Record<string, number>} externalToIssue
 * @property {Record<string, number>} externalUpdateComment
 */

/** @returns {IntakeState} */
export function emptyState() {
  return {
    lastTickAt: null,
    lastQualityScanAt: null,
    sentryCursor: null,
    grafanaCursor: null,
    aikidoCursor: null,
    prodSha: process.env.INTAKE_PROD_SHA || null,
    previousProdSha: null,
    autoShippedShas: [],
    deployTrainStopped: false,
    deployTrainReason: null,
    lastDeployAt: null,
    lastDeployError: null,
    deployInFlight: false,
    qualitySnapshot: null,
    externalToIssue: {},
    externalUpdateComment: {},
  };
}

/**
 * @param {string} root
 * @returns {IntakeState}
 */
export function loadState(root) {
  const file = statePath(root);
  if (!fs.existsSync(file)) {
    return emptyState();
  }
  try {
    const parsed = JSON.parse(fs.readFileSync(file, 'utf8'));
    return {
      ...emptyState(),
      ...parsed,
      autoShippedShas: parsed.autoShippedShas || [],
      externalToIssue: parsed.externalToIssue || {},
      externalUpdateComment: parsed.externalUpdateComment || {},
    };
  } catch {
    return emptyState();
  }
}

/**
 * @param {IntakeState} state
 * @param {string} root
 */
export function saveState(state, root) {
  const file = statePath(root);
  ensureDir(path.dirname(file));
  fs.writeFileSync(file, `${JSON.stringify(state, null, 2)}\n`);
}

/**
 * @param {IntakeState} state
 * @param {string} sha
 */
export function rememberShippedSha(state, sha) {
  if (!sha) {
    return;
  }
  const short = sha.slice(0, 40);
  if (!state.autoShippedShas.includes(short)) {
    state.autoShippedShas.push(short);
  }
  if (state.autoShippedShas.length > 500) {
    state.autoShippedShas = state.autoShippedShas.slice(-500);
  }
}
