#!/usr/bin/env node
/**
 * Detached worktree setup. The dispatcher tick does not wait for this.
 *
 * Usage: node provision-job.js --job FILE
 */
import fs from 'node:fs';
import { runProvision } from './lib/provision.js';
import { loadProjectEnv } from './lib/paths.js';

function arg(name) {
  const idx = process.argv.indexOf(name);
  if (idx === -1) {
    return null;
  }
  return process.argv[idx + 1] ?? null;
}

const jobFile = arg('--job');
if (!jobFile) {
  console.error('Missing --job');
  process.exit(1);
}

const job = JSON.parse(fs.readFileSync(jobFile, 'utf8'));
loadProjectEnv(job.root);

runProvision(job)
  .then((result) => {
    process.exit(result.ok ? 0 : 1);
  })
  .catch((err) => {
    console.error(err);
    process.exit(1);
  });
