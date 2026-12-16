#!/usr/bin/env node
import { readAgentChatMessages } from './lib/agent.js';
import { cleanupOrphans } from './lib/cleanup-orphans.js';
import { createLiveSnapshot } from './lib/dashboard.js';
import { startDashboardServer } from './lib/dashboard-server.js';
import {
  daemonState,
  installDaemon,
  readDaemonLog,
  runDaemon,
  uninstallDaemon,
} from './lib/daemon.js';
import { startSlotDev, stopSlotDev } from './lib/dev.js';
import { ensureTriple } from './lib/ensure-triple.js';
import { readEvents } from './lib/events.js';
import { buildFleetReport, fleetMemberStatus, formatFleet } from './lib/fleet.js';
import { handoff, releaseToAgent } from './lib/handoff.js';
import { runHealthCommand } from './lib/heal.js';
import { improveStatus, loadImproveGoals, runImprove, writeImproveGoals } from './lib/improve.js';
import { analyzeDispatchImprove, normalizePriorities } from './lib/improve-analyze.js';
import { maybeBackfillParkClass } from './lib/series-dependency.js';
import { enqueueLand, listQueue } from './lib/land.js';
import { loadProjectEnv, mainCheckoutFromCwd, repoRoot } from './lib/paths.js';
import { findSlot, loadRegistry } from './lib/registry.js';
import { buildStatus, formatStatus, slotWaiting } from './lib/status.js';
import { buildSummary, formatSummary } from './lib/summary.js';
import { tick } from './lib/tick.js';
import { readSlotJson } from './lib/worktree.js';

function usage() {
  console.log(`Usage:
  node packages/dispatch/cli.js tick
  node packages/dispatch/cli.js status [--json]
  node packages/dispatch/cli.js fleet [label-or-path] [--json] [--queue]
  node packages/dispatch/cli.js dashboard [--port N] [--host ADDR] [--interval MS] [--queue-interval MS]
  node packages/dispatch/cli.js health [--json]
  node packages/dispatch/cli.js why <issue> [--limit N]
  node packages/dispatch/cli.js chat <agent-id> [--worktree PATH] [--limit N] [--json]
  node packages/dispatch/cli.js summary [--json]
  node packages/dispatch/cli.js gc [--force] [--dry-run]
  node packages/dispatch/cli.js ensure-triple --title T --slug S [--body B] [--carry PATH]... [--plan] [--issue N] [--no-agent]
  node packages/dispatch/cli.js handoff [--worktree PATH]
  node packages/dispatch/cli.js release [--issue N] [--worktree PATH]
  node packages/dispatch/cli.js dev <issue>
  node packages/dispatch/cli.js stop-dev <issue>
  node packages/dispatch/cli.js land [issue] [--branch NAME] [--pr N]
  node packages/dispatch/cli.js merge [issue]   (alias for land)
  node packages/dispatch/cli.js queue
  node packages/dispatch/cli.js improve run [--force] [--dry-run]
  node packages/dispatch/cli.js improve status [--json]
  node packages/dispatch/cli.js improve goals [--priorities a,b,c] [--window-days N] [--notes TEXT]
  node packages/dispatch/cli.js daemon install|uninstall|run|status|logs
  node packages/dispatch/cli.js maintain backfill-park-class [--dry-run]
`);
}

function flag(name) {
  return process.argv.includes(name);
}

function opt(name) {
  const idx = process.argv.indexOf(name);
  if (idx === -1) {
    return null;
  }
  return process.argv[idx + 1] ?? null;
}

function numberOpt(name, fallback, min, max) {
  const raw = opt(name);
  if (raw == null) {
    return fallback;
  }
  const value = Number(raw);
  if (!Number.isInteger(value) || value < min || value > max) {
    throw new Error(`${name} must be an integer from ${min} to ${max}`);
  }
  return value;
}

/**
 * Collect every `--carry <path>` (repeatable).
 * @returns {string[]}
 */
function optAll(name) {
  const values = [];
  for (let i = 0; i < process.argv.length; i += 1) {
    if (process.argv[i] === name && process.argv[i + 1] && !process.argv[i + 1].startsWith('--')) {
      values.push(process.argv[i + 1]);
      i += 1;
    }
  }
  return values;
}

function issueArg(position) {
  const value = opt('--issue') || process.argv[position];
  if (!value || value.startsWith('--')) {
    return null;
  }
  const issue = Number(value);
  if (!Number.isInteger(issue)) {
    throw new Error(`Expected an issue number, got ${value}`);
  }
  return issue;
}

async function main() {
  const cmd = process.argv[2];
  if (!cmd || cmd === '--help' || cmd === '-h') {
    usage();
    process.exit(cmd ? 0 : 1);
  }

  // Machine-wide view: ignore cwd / FEDOR_REPO_ROOT and do not load a project .env.
  if (cmd === 'fleet') {
    const selector = process.argv[3] && !process.argv[3].startsWith('--') ? process.argv[3] : null;
    if (selector) {
      const detail = fleetMemberStatus(selector, { queue: flag('--queue') });
      if (flag('--json')) {
        console.log(JSON.stringify({ member: detail.member, status: detail.status }, null, 2));
      } else {
        console.log(detail.text);
      }
      return;
    }
    const report = buildFleetReport({ queue: flag('--queue') });
    if (flag('--json')) {
      console.log(JSON.stringify(report, null, 2));
    } else {
      console.log(formatFleet(report));
    }
    return;
  }

  if (cmd === 'dashboard') {
    const host = opt('--host') || '127.0.0.1';
    if (/[\s/]/.test(host)) {
      throw new Error('--host must be a hostname or IP');
    }
    const dashboard = startDashboardServer({
      host,
      port: numberOpt('--port', 4317, 1, 65535),
      intervalMs: numberOpt('--interval', 1000, 250, 60_000),
      snapshot: createLiveSnapshot({
        queueIntervalMs: numberOpt('--queue-interval', 30_000, 5_000, 10 * 60_000),
      }),
    });
    const url = await dashboard.ready;
    console.log(url);
    if (host !== '127.0.0.1' && host !== 'localhost' && host !== '::1') {
      console.error(
        'Dashboard has no authentication. Bind it to localhost unless you mean to expose it.',
      );
    }
    return;
  }

  const root = repoRoot();
  loadProjectEnv(root);

  if (cmd === 'tick') {
    console.log(JSON.stringify(await tick(root), null, 2));
    return;
  }

  if (cmd === 'status') {
    const report = buildStatus(root, { rateLimit: flag('--rate-limit') });
    if (flag('--json')) {
      console.log(JSON.stringify(report, null, 2));
    } else {
      console.log(formatStatus(report));
    }
    return;
  }

  if (cmd === 'health') {
    const result = runHealthCommand(root, { json: flag('--json') });
    if (flag('--json')) {
      console.log(JSON.stringify(result, null, 2));
    } else {
      console.log(result);
    }
    return;
  }

  if (cmd === 'why') {
    const issue = issueArg(3);
    if (!issue) {
      throw new Error('why needs an issue number');
    }
    const limit = opt('--limit') ? Number(opt('--limit')) : 100;
    const registry = loadRegistry(root);
    const slot = findSlot(registry, issue);
    const queue = listQueue(root);
    const events = readEvents(root, issue, {
      limit: Number.isFinite(limit) && limit > 0 ? limit : 100,
      worktree: slot?.worktree || null,
    });
    const lines = [];
    lines.push(`#${issue}`);
    if (slot) {
      lines.push(
        `slot: phase=${slot.phase} owner=${slot.owner} waiting=${slotWaiting(slot, null)}`,
      );
      lines.push(`branch=${slot.branch || '?'} resumes=${slot.resumesUsed || 0}`);
      if (slot.lastFailureClass) {
        lines.push(`lastFailureClass=${slot.lastFailureClass}`);
      }
    } else {
      lines.push('slot: (not in registry)');
    }
    const qItem = queue.items.find((item) => item.issue === issue);
    if (qItem) {
      lines.push(`queue: status=${qItem.status} enqueuedAt=${qItem.enqueuedAt}`);
    } else if (queue.active?.issues?.includes(issue)) {
      lines.push(`queue: active batch mode=${queue.active.mode || 'batch'}`);
    } else {
      lines.push('queue: (not queued)');
    }
    lines.push('events:');
    if (!events.length) {
      lines.push('  (none)');
    } else {
      for (const event of events) {
        const { at, type, ...rest } = event;
        delete rest.issue;
        const detail = Object.keys(rest).length ? ` ${JSON.stringify(rest)}` : '';
        lines.push(`  ${at}  ${type}${detail}`);
      }
    }
    console.log(lines.join('\n'));
    return;
  }

  if (cmd === 'chat') {
    const agentId = process.argv[3];
    if (!agentId || agentId.startsWith('--')) {
      throw new Error('chat needs an agent id from .dispatch/chats.json');
    }
    const worktree = opt('--worktree') || process.cwd();
    const limitRaw = opt('--limit');
    const limit = limitRaw ? Number(limitRaw) : 200;
    const messages = await readAgentChatMessages({
      agentId,
      worktree,
      limit: Number.isFinite(limit) && limit > 0 ? limit : 200,
    });
    if (flag('--json')) {
      console.log(JSON.stringify({ agentId, messages }, null, 2));
      return;
    }
    if (!messages.length) {
      console.log(`(no messages for ${agentId})`);
      return;
    }
    for (const message of messages) {
      console.log(`## ${message.type}`);
      console.log(message.text || '(empty)');
      console.log('');
    }
    return;
  }

  if (cmd === 'summary') {
    const report = buildSummary(root);
    if (flag('--json')) {
      console.log(JSON.stringify(report, null, 2));
    } else {
      console.log(formatSummary(report));
    }
    return;
  }

  if (cmd === 'gc') {
    const result = cleanupOrphans(root, {
      force: flag('--force'),
      dryRun: flag('--dry-run'),
    });
    console.log(JSON.stringify(result, null, 2));
    return;
  }

  if (cmd === 'ensure-triple') {
    const carry = optAll('--carry');
    const result = await ensureTriple({
      root,
      title: opt('--title') ?? undefined,
      body: opt('--body') ?? undefined,
      slug: opt('--slug') ?? undefined,
      issue: opt('--issue') ? Number(opt('--issue')) : undefined,
      plan: flag('--plan'),
      startAgent: !flag('--no-agent'),
      detached: flag('--detached'),
      carry: carry.length ? carry : undefined,
    });
    console.log(JSON.stringify(result, null, 2));
    return;
  }

  if (cmd === 'handoff') {
    const worktree = opt('--worktree') || process.cwd();
    const result = await handoff({
      worktree,
      root: mainCheckoutFromCwd(worktree),
    });
    console.log(JSON.stringify(result, null, 2));
    return;
  }

  if (cmd === 'release') {
    const worktree = opt('--worktree') || (readSlotJson(process.cwd()) ? process.cwd() : null);
    const result = await releaseToAgent({
      root: worktree ? mainCheckoutFromCwd(worktree) : root,
      worktree: worktree || undefined,
      issue: opt('--issue') ? Number(opt('--issue')) : undefined,
    });
    console.log(JSON.stringify(result, null, 2));
    return;
  }

  if (cmd === 'dev') {
    const result = await startSlotDev(root, issueArg(3));
    console.log(JSON.stringify(result, null, 2));
    return;
  }

  if (cmd === 'stop-dev') {
    const result = await stopSlotDev(root, issueArg(3));
    console.log(JSON.stringify(result, null, 2));
    return;
  }

  if (cmd === 'land' || cmd === 'merge') {
    const branch = opt('--branch');
    const prNumber = opt('--pr') ? Number(opt('--pr')) : null;
    let issue = issueArg(3);
    if (!issue && !branch && !prNumber) {
      const local = readSlotJson(process.cwd());
      issue = local?.issue ?? null;
    }
    if (!issue && !branch && !prNumber) {
      throw new Error(
        `${cmd} needs an issue number, --branch, --pr, or a worktree with .dispatch/slot.json`,
      );
    }
    const result = await enqueueLand({
      root: mainCheckoutFromCwd(process.cwd()),
      issue: issue || undefined,
      branch: branch || undefined,
      prNumber: Number.isInteger(prNumber) ? prNumber : undefined,
    });
    console.log(JSON.stringify(result, null, 2));
    return;
  }

  if (cmd === 'queue') {
    console.log(JSON.stringify(listQueue(mainCheckoutFromCwd(process.cwd())), null, 2));
    return;
  }

  if (cmd === 'improve') {
    const sub = process.argv[3] || 'status';
    if (sub === 'run') {
      const result = runImprove(root, {
        force: flag('--force'),
        dryRun: flag('--dry-run'),
      });
      console.log(JSON.stringify(result, null, 2));
      return;
    }
    if (sub === 'status') {
      const report = improveStatus(root);
      if (flag('--json')) {
        console.log(JSON.stringify(report, null, 2));
      } else {
        console.log(`priorities: ${(report.goals.priorities || []).join(' > ')}`);
        console.log(`windowDays: ${report.goals.windowDays}`);
        console.log(`notes: ${report.goals.notes || '(none)'}`);
        console.log(`last: ${report.last ? JSON.stringify(report.last) : '(none)'}`);
      }
      return;
    }
    if (sub === 'goals') {
      const current = loadImproveGoals(root);
      const prioritiesRaw = opt('--priorities');
      const windowRaw = opt('--window-days');
      const notesRaw = opt('--notes');
      if (prioritiesRaw || windowRaw || notesRaw != null) {
        const next = writeImproveGoals(root, {
          priorities: prioritiesRaw
            ? normalizePriorities(prioritiesRaw.split(',').map((s) => s.trim()))
            : current.priorities,
          windowDays: windowRaw ? Number(windowRaw) : current.windowDays,
          notes: notesRaw != null ? notesRaw : current.notes,
        });
        console.log(JSON.stringify(next, null, 2));
        return;
      }
      console.log(JSON.stringify(current, null, 2));
      return;
    }
    if (sub === 'analyze') {
      const goals = loadImproveGoals(root);
      const analysis = analyzeDispatchImprove(root, {
        windowDays: goals.windowDays,
        priorities: goals.priorities,
      });
      console.log(JSON.stringify(analysis, null, 2));
      return;
    }
    usage();
    process.exit(1);
  }

  if (cmd === 'daemon') {
    const sub = process.argv[3] || 'status';
    if (sub === 'run') {
      await runDaemon(root);
      return;
    }
    if (sub === 'install') {
      const dest = installDaemon(root);
      console.log(`Installed ${dest.daemon}`);
      if (dest.daemonError) {
        console.log(`Daemon reload note: ${dest.daemonError}`);
      }
      console.log(
        `Installed improve ${dest.improve} (daily ${daemonState(root).improve.hourLocal}:00)`,
      );
      return;
    }
    if (sub === 'uninstall') {
      const removed = uninstallDaemon(root);
      console.log(`Removed ${removed.daemon}`);
      console.log(`Removed ${removed.improve}`);
      return;
    }
    if (sub === 'logs') {
      console.log(readDaemonLog(root));
      return;
    }
    if (sub === 'status') {
      console.log(JSON.stringify(daemonState(root), null, 2));
      return;
    }
    usage();
    process.exit(1);
  }

  if (cmd === 'maintain') {
    const sub = process.argv[3];
    if (sub === 'backfill-park-class') {
      const result = maybeBackfillParkClass(root, {
        force: true,
        dryRun: flag('--dry-run'),
        log: false,
      });
      console.log(JSON.stringify(result, null, 2));
      return;
    }
    throw new Error('maintain subcommand required (backfill-park-class)');
  }

  usage();
  process.exit(1);
}

main().catch((err) => {
  console.error(err.message || err);
  process.exit(1);
});
