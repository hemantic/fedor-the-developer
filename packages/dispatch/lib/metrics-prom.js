import { ensureDir, metricsCurrentPath, metricsDir } from './paths.js';
import { safeWriteFileAtomic } from './safe-fs.js';

/**
 * @param {string|number|boolean|null|undefined} value
 */
export function promEscapeLabel(value) {
  return String(value ?? '')
    .replace(/\\/g, '\\\\')
    .replace(/\n/g, '\\n')
    .replace(/"/g, '\\"');
}

/**
 * @param {string} name
 * @param {Record<string, string|number>} labels
 * @param {number} value
 */
export function promLine(name, labels, value) {
  const keys = Object.keys(labels);
  if (!keys.length) {
    return `${name} ${formatPromNumber(value)}`;
  }
  const body = keys.map((key) => `${key}="${promEscapeLabel(labels[key])}"`).join(',');
  return `${name}{${body}} ${formatPromNumber(value)}`;
}

/**
 * @param {number} value
 */
function formatPromNumber(value) {
  if (!Number.isFinite(value)) {
    return '0';
  }
  return String(value);
}

/**
 * @param {any} snap
 * @param {{ healthy?: number }} [extra]
 */
export function renderPrometheus(snap, extra = {}) {
  const lines = [];
  const help = (name, type, text) => {
    lines.push(`# HELP ${name} ${text}`);
    lines.push(`# TYPE ${name} ${type}`);
  };

  help('dispatch_up', 'gauge', '1 if the dispatch daemon pid is alive');
  lines.push(promLine('dispatch_up', {}, snap.daemonAlive ? 1 : 0));

  help(
    'dispatch_metrics_generated_unixtime',
    'gauge',
    'Unix time when this textfile was rewritten; stalled when the daemon stops',
  );
  lines.push(
    promLine(
      'dispatch_metrics_generated_unixtime',
      {},
      Math.floor((snap.now || Date.now()) / 1000),
    ),
  );

  const lastTickUnix = snap.heartbeat?.lastTickAt
    ? Math.floor(Date.parse(snap.heartbeat.lastTickAt) / 1000)
    : 0;
  help('dispatch_last_tick_unixtime', 'gauge', 'Unix time of the last completed tick heartbeat');
  lines.push(
    promLine('dispatch_last_tick_unixtime', {}, Number.isFinite(lastTickUnix) ? lastTickUnix : 0),
  );

  help('dispatch_tick_age_seconds', 'gauge', 'Seconds since the last completed tick');
  lines.push(promLine('dispatch_tick_age_seconds', {}, snap.tickAgeSeconds));

  help('dispatch_tick_duration_seconds', 'gauge', 'Duration of the last tick');
  lines.push(promLine('dispatch_tick_duration_seconds', {}, snap.tickDurationSeconds));

  help('dispatch_ticks_total', 'counter', 'Daemon ticks by result');
  for (const [result, value] of Object.entries(snap.counters.ticks)) {
    lines.push(promLine('dispatch_ticks_total', { result }, value));
  }

  help('dispatch_tick_errors_total', 'counter', 'Tick step errors');
  for (const [step, value] of Object.entries(snap.counters.tick_errors)) {
    lines.push(promLine('dispatch_tick_errors_total', { step }, value));
  }

  if (snap.graphqlNodes != null) {
    help('dispatch_graphql_nodes', 'gauge', 'Estimated GraphQL nodes for the last tick fetch');
    lines.push(promLine('dispatch_graphql_nodes', {}, snap.graphqlNodes));
  }

  help('dispatch_rate_limited', 'gauge', '1 while GitHub rate limit pauses ticks');
  lines.push(promLine('dispatch_rate_limited', {}, snap.rateLimited));

  help('dispatch_sdk_paused', 'gauge', '1 while SDK starts are paused after infra failures');
  lines.push(promLine('dispatch_sdk_paused', {}, snap.sdkPaused));

  help('dispatch_main_guard', 'gauge', '1 while main-guard pauses claiming');
  lines.push(promLine('dispatch_main_guard', {}, snap.mainGuard));

  help('dispatch_slots', 'gauge', 'Slots by phase and owner');
  for (const [key, value] of Object.entries(snap.phaseCounts)) {
    const [phase, owner] = key.split('|');
    lines.push(promLine('dispatch_slots', { phase, owner }, value));
  }

  help('dispatch_tasks', 'gauge', 'Dispatch work items by status bucket');
  lines.push(promLine('dispatch_tasks', { status: 'claimable' }, snap.claimable));
  lines.push(promLine('dispatch_tasks', { status: 'in_flight' }, snap.inFlight));
  lines.push(promLine('dispatch_tasks', { status: 'awaiting_ci' }, snap.awaitingCi));
  lines.push(promLine('dispatch_tasks', { status: 'needs_operator' }, snap.needsOperator));
  lines.push(promLine('dispatch_tasks', { status: 'landing' }, snap.landing));

  help('dispatch_in_flight', 'gauge', 'Slots occupying capacity');
  lines.push(promLine('dispatch_in_flight', {}, snap.inFlight));
  help('dispatch_in_flight_max', 'gauge', 'Max in-flight capacity');
  lines.push(promLine('dispatch_in_flight_max', {}, snap.inFlightMax));
  help('dispatch_claimable', 'gauge', 'Open go issues not yet claimed');
  lines.push(promLine('dispatch_claimable', {}, snap.claimable));
  help('dispatch_stall_slots', 'gauge', 'In-flight slots without recent progress');
  lines.push(promLine('dispatch_stall_slots', {}, snap.stallSlots));

  help('dispatch_gate_slots', 'gauge', 'Slots by last observed Quality gate');
  for (const [gate, value] of Object.entries(snap.gateCounts)) {
    lines.push(promLine('dispatch_gate_slots', { gate }, value));
  }

  help('dispatch_awaiting_ci_seconds', 'gauge', 'Age of slots waiting on CI');
  for (const row of snap.awaitingAges) {
    lines.push(
      promLine(
        'dispatch_awaiting_ci_seconds',
        { issue: String(row.issue), gate: row.gate, class: row.class },
        row.ageSec,
      ),
    );
  }

  help('dispatch_ci_class_total', 'counter', 'CI failure classifications');
  for (const [klass, value] of Object.entries(snap.counters.ci_class)) {
    lines.push(promLine('dispatch_ci_class_total', { class: klass }, value));
  }

  help('dispatch_ci_watchdog_total', 'counter', 'CI watchdog re-push attempts');
  lines.push(promLine('dispatch_ci_watchdog_total', {}, snap.counters.ci_watchdog));

  help('dispatch_mq_items', 'gauge', 'Merge-queue items by status');
  for (const [status, value] of Object.entries(snap.mqStatus)) {
    lines.push(promLine('dispatch_mq_items', { status }, value));
  }
  help('dispatch_mq_oldest_age_seconds', 'gauge', 'Age of the oldest unfinished merge-queue item');
  lines.push(promLine('dispatch_mq_oldest_age_seconds', {}, snap.mqOldestAge));
  help('dispatch_mq_depth', 'gauge', 'Queued merge-queue depth');
  lines.push(promLine('dispatch_mq_depth', {}, snap.mqDepth));

  help('dispatch_false_needs_input', 'gauge', 'needs_input slots with a green Quality gate');
  lines.push(promLine('dispatch_false_needs_input', {}, snap.falseNeedsInput));

  help('dispatch_git_bare', 'gauge', '1 if main or merge-queue worktree reports core.bare');
  lines.push(promLine('dispatch_git_bare', {}, snap.gitBare));

  help('dispatch_publish_total', 'counter', 'Publish attempts by result');
  for (const [result, value] of Object.entries(snap.counters.publish)) {
    lines.push(promLine('dispatch_publish_total', { result }, value));
  }

  help('dispatch_run_stale', 'gauge', 'SDK runs with a stale heartbeat');
  lines.push(promLine('dispatch_run_stale', {}, snap.runStale));

  help('dispatch_outcome_invalid', 'gauge', 'outcome.json files that exist but are unreadable');
  lines.push(promLine('dispatch_outcome_invalid', {}, snap.outcomeInvalid));

  help('dispatch_rework_total', 'counter', 'Launches that return a task to work');
  for (const [key, value] of Object.entries(snap.counters.rework)) {
    const [issue, prompt] = key.split(':');
    lines.push(promLine('dispatch_rework_total', { issue, prompt }, value));
  }

  help('dispatch_launches_total', 'counter', 'SDK launches by prompt kind');
  for (const [prompt, value] of Object.entries(snap.counters.launches)) {
    lines.push(promLine('dispatch_launches_total', { prompt }, value));
  }

  help('dispatch_tokens_total', 'counter', 'Model tokens by issue, stage, model, and kind');
  for (const [key, value] of Object.entries(snap.counters.tokens)) {
    const [issue, stage, model, kind] = key.split(':');
    lines.push(promLine('dispatch_tokens_total', { issue, stage, model, kind }, value));
  }

  help('dispatch_tokens_available', 'gauge', '1 when any token counters have been recorded');
  lines.push(promLine('dispatch_tokens_available', {}, snap.tokensAvailable));

  help('dispatch_run_active_seconds_total', 'counter', 'Active SDK run seconds by stage and model');
  for (const [key, value] of Object.entries(snap.counters.run_active_seconds)) {
    const [stage, model] = key.split(':');
    lines.push(promLine('dispatch_run_active_seconds_total', { stage, model }, value));
  }

  help('dispatch_heal_launches_total', 'counter', 'Self-heal launches');
  for (const [key, value] of Object.entries(snap.counters.heal_launches)) {
    const [kind, result] = key.split(':');
    lines.push(promLine('dispatch_heal_launches_total', { kind, result }, value));
  }

  help('dispatch_health_checks_total', 'counter', 'Health check verdicts');
  for (const [verdict, value] of Object.entries(snap.counters.health_checks)) {
    lines.push(promLine('dispatch_health_checks_total', { verdict }, value));
  }

  const healthy = extra.healthy != null ? extra.healthy : snap.healthy;
  if (healthy != null) {
    help('dispatch_healthy', 'gauge', '1 when the last health verdict is not degraded');
    lines.push(promLine('dispatch_healthy', {}, healthy));
  }

  lines.push('');
  return lines.join('\n');
}

/**
 * @param {string} root
 * @param {string} text
 */
export function writePrometheusFile(root, text) {
  ensureDir(metricsDir(root));
  const file = metricsCurrentPath(root);
  safeWriteFileAtomic(root, file, text.endsWith('\n') ? text : `${text}\n`);
}
