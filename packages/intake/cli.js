#!/usr/bin/env node
import fs from 'node:fs';
import {
  daemonState,
  installDaemon,
  readDaemonLog,
  runDaemon,
  uninstallDaemon,
} from './lib/daemon.js';
import { importSentryIssues } from './lib/import-sentry.js';
import { loadProjectEnv, mainCheckoutFromCwd, repoRoot } from './lib/paths.js';
import { loadState } from './lib/state.js';
import { tick } from './lib/tick.js';

function usage() {
  console.log(`Usage:
  node scripts/intake/cli.js tick
  node scripts/intake/cli.js status [--json]
  node scripts/intake/cli.js import-sentry [--file PATH|-] [--min-events N]
  node scripts/intake/cli.js daemon install|uninstall|run|status|logs
`);
}

/**
 * Read JSON array (or { issues: [] }) from a file or stdin.
 * @param {string | null} file
 */
function readJsonInput(file) {
  const raw = !file || file === '-' ? fs.readFileSync(0, 'utf8') : fs.readFileSync(file, 'utf8');
  const parsed = JSON.parse(raw);
  if (Array.isArray(parsed)) {
    return parsed;
  }
  if (Array.isArray(parsed?.issues)) {
    return parsed.issues;
  }
  throw new Error('Expected a JSON array of Sentry issues, or { "issues": [...] }');
}

async function main() {
  const cmd = process.argv[2];
  if (!cmd || cmd === '--help' || cmd === '-h') {
    usage();
    process.exit(cmd ? 0 : 1);
  }

  const root = repoRoot();
  loadProjectEnv(root);

  if (cmd === 'tick') {
    console.log(JSON.stringify(await tick(root), null, 2));
    return;
  }

  if (cmd === 'status') {
    const state = loadState(root);
    const daemon = daemonState(root);
    const report = {
      root: mainCheckoutFromCwd(root),
      daemon,
      state: {
        lastTickAt: state.lastTickAt,
        lastQualityScanAt: state.lastQualityScanAt,
        prodSha: state.prodSha,
        previousProdSha: state.previousProdSha,
        deployTrainStopped: state.deployTrainStopped,
        deployTrainReason: state.deployTrainReason,
        lastDeployAt: state.lastDeployAt,
        lastDeployError: state.lastDeployError,
        autoShippedCount: (state.autoShippedShas || []).length,
        openExternalMap: Object.keys(state.externalToIssue || {}).length,
      },
    };
    if (process.argv.includes('--json')) {
      console.log(JSON.stringify(report, null, 2));
    } else {
      console.log(`Intake root: ${report.root}`);
      console.log(
        `Daemon: ${daemon.installed ? 'installed' : 'not installed'}${daemon.running ? ', running' : ''}`,
      );
      console.log(`Last tick: ${state.lastTickAt || 'never'}`);
      console.log(`Prod SHA: ${state.prodSha || '(unset)'}`);
      if (state.deployTrainStopped) {
        console.log(`Deploy train: STOPPED — ${state.deployTrainReason}`);
      } else {
        console.log('Deploy train: ok');
      }
      console.log(`Auto-shipped SHAs remembered: ${(state.autoShippedShas || []).length}`);
    }
    return;
  }

  if (cmd === 'import-sentry') {
    const file = (() => {
      const idx = process.argv.indexOf('--file');
      if (idx === -1) {
        return '-';
      }
      return process.argv[idx + 1] ?? '-';
    })();
    const minIdx = process.argv.indexOf('--min-events');
    const minEvents = minIdx === -1 ? 1 : Number(process.argv[minIdx + 1] || 1);
    const issues = readJsonInput(file);
    console.log(JSON.stringify(importSentryIssues(root, issues, { minEvents }), null, 2));
    return;
  }

  if (cmd === 'daemon') {
    const sub = process.argv[3];
    if (sub === 'install') {
      console.log(installDaemon(root));
      return;
    }
    if (sub === 'uninstall') {
      console.log(uninstallDaemon());
      return;
    }
    if (sub === 'run') {
      await runDaemon(root);
      return;
    }
    if (sub === 'status') {
      console.log(JSON.stringify(daemonState(root), null, 2));
      return;
    }
    if (sub === 'logs') {
      console.log(readDaemonLog(root));
      return;
    }
    usage();
    process.exit(1);
  }

  usage();
  process.exit(1);
}

main().catch((err) => {
  console.error(err?.message || err);
  process.exit(1);
});
