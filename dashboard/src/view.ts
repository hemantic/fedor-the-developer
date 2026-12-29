import { count, github, numbers, relative, short } from './format.ts';
import type { Choice, Instance, Machine, Snapshot, Task } from './model.ts';
import { type Child, h, type VNode } from './node.ts';

/** The colors of a phase: who has to move the task on. */
const PHASES: Record<string, 'agent' | 'wait'> = {
  plan: 'agent',
  implement: 'agent',
  provisioning: 'wait',
  awaiting_ci: 'wait',
  publishing: 'wait',
  landing: 'wait',
};

function tone(task: Task): string {
  return task.needsPerson ? 'human' : (PHASES[task.phase] ?? 'quiet');
}

const VERDICTS: Record<string, { text: string; tone: string }> = {
  degraded: { text: 'has a problem', tone: 'human' },
  paused: { text: 'paused', tone: 'agent' },
  progressing: { text: 'working', tone: 'good' },
  idle_done: { text: 'idle', tone: 'quiet' },
};

/** A service that does not run is stopped, whatever its last files say. */
export function health(item: Instance): { text: string; tone: string } {
  if (!item.running) return { text: 'stopped', tone: 'human' };
  return VERDICTS[item.verdict] ?? { text: item.verdict, tone: 'quiet' };
}

/** The chosen instance, or the first one. */
export function chosen(snapshot: Snapshot, choice: Choice): Instance | undefined {
  return snapshot.instances.find((item) => item.name === choice.instance) ?? snapshot.instances[0];
}

function waiting(item: Instance): Task[] {
  return item.tasks.filter((task) => task.needsPerson);
}

export function summary(snapshot: Snapshot): string {
  const people = snapshot.instances.reduce((sum, item) => sum + waiting(item).length, 0);
  return `${count(snapshot.instances.length, 'instance')} · ${count(people, 'task needs you', 'tasks need you')}`;
}

function link(href: string, ...label: Child[]): Child[] {
  return href ? [h('a', { href, target: '_blank', rel: 'noreferrer' }, ...label)] : label;
}

function issue(item: Instance, number: number): Child[] {
  return link(github(item.repository, 'issues', number), `#${number}`);
}

function issues(item: Instance, list: number[]): Child[] {
  return list.flatMap((number, index) => [index > 0 && ', ', ...issue(item, number)]);
}

function section(id: string, title: string, ...children: (Child | Child[])[]): VNode {
  return h('section', { id, 'aria-labelledby': `${id}-title` }, h('h3', { id: `${id}-title` }, title), ...children);
}

export function fleet(snapshot: Snapshot, choice: Choice): VNode[] {
  const active = chosen(snapshot, choice);
  const items = snapshot.instances.map((item) => {
    const state = health(item);
    const people = waiting(item).length;
    return h(
      'button',
      {
        id: `instance-${item.name}`,
        type: 'button',
        class: 'fleet-item',
        'data-key': `instance-${item.name}`,
        'data-instance': item.name,
        'aria-current': item === active && 'true',
      },
      h('span', { class: 'fleet-name' }, item.name, h('span', { class: `pill ${state.tone}` }, state.text)),
      h('span', { class: 'fleet-path' }, item.repository),
      h(
        'span',
        { class: 'sub' },
        `${item.usedPlaces} of ${count(item.places, 'place')}`,
        people > 0 && ` · ${count(people, 'needs you', 'need you')}`,
      ),
    );
  });
  return [...items, machine(snapshot.machine, snapshot.program)];
}

function machine(state: Machine, program: string): VNode {
  const budgets = state.github.flatMap((account) =>
    Object.entries(account.apis).map(([api, budget]) =>
      h(
        'p',
        { class: 'sub' },
        `GitHub ${api}, ${account.name}: ${budget.remaining} of ${budget.limit}`,
      )
    )
  );
  const updates = state.updates;
  const { failure, question } = updates;
  const notes = [
    state.problem,
    failure && `Version ${failure.version} was not kept: ${failure.reason}`,
    question && `Version ${question.version} waits for a decision: ${question.text}`,
    updates.problem && `The last look for a release failed: ${updates.problem}`,
  ].filter((note) => note);
  return h(
    'section',
    { id: 'machine', class: 'machine', 'aria-labelledby': 'machine-title' },
    h('h2', { id: 'machine-title' }, 'This machine'),
    h('p', {}, `${state.sessions.length} of ${count(state.maxSessions, 'session')}`),
    state.waiting.map((waiter) => h('p', { class: 'sub' }, `${waiter.instance} waits for a place`)),
    budgets,
    h(
      'p',
      { class: 'sub' },
      `Version ${updates.version || program}`,
      updates.waiting && `, ${updates.waiting.version} waits`,
    ),
    h('p', { class: 'sub' }, `Self-improvement ${state.selfImprovement}`),
    notes.map((note) => h('p', { class: 'banner bad' }, note)),
  );
}

export function board(snapshot: Snapshot, choice: Choice, now: number): VNode[] {
  const item = chosen(snapshot, choice);
  if (!item) return [empty(snapshot.problem)];
  return [
    hero(item, now),
    banners(item, now, snapshot.problem),
    needsYou(item),
    h(
      'div',
      { id: 'filter', class: 'filters' },
      h('label', { for: 'task-filter' }, 'Filter tasks'),
      h('input', { id: 'task-filter', type: 'search', autocomplete: 'off', 'data-key': 'task-filter' }),
    ),
    tasks(item, choice, now),
    queue(item, now),
    tickets(item),
    figures(item),
    upkeep(item),
    log(item),
    raw(item, choice),
  ].filter((node) => node !== null);
}

function empty(problem: string | undefined): VNode {
  return h(
    'p',
    { id: 'empty', class: 'empty' },
    problem ?? 'No instance exists on this machine. Connect a repository from its checkout with ',
    problem === undefined && h('code', {}, 'fedor init'),
  );
}

function hero(item: Instance, now: number): VNode {
  const state = health(item);
  const fill = item.places > 0 ? Math.min(item.usedPlaces, item.places) : 0;
  return h(
    'section',
    { id: 'hero', 'aria-labelledby': 'hero-title' },
    h(
      'div',
      { class: 'hero' },
      h(
        'div',
        {},
        h('h2', { id: 'hero-title' }, item.name),
        h('p', { class: 'path' }, `${item.repository} · ${item.checkout}`),
      ),
      h(
        'dl',
        { class: 'stats' },
        h('div', {}, h('dt', {}, 'places'), h('dd', {}, `${item.usedPlaces}/${item.places}`)),
        h('div', {}, h('dt', {}, 'health'), h('dd', { class: state.tone }, state.text)),
      ),
    ),
    h(
      'p',
      { class: 'sub' },
      [
        item.running ? 'service runs' : 'service does not run',
        `last heartbeat ${relative(item.heartbeat, now)}`,
        item.claiming ? 'takes new tickets' : 'takes no new tickets',
        item.startsAtLogin ? 'starts at login' : 'does not start at login',
        [item.harness, item.model].filter((part) => part).join(' '),
        `version ${item.version}`,
      ].join(' · '),
    ),
    h('meter', { min: 0, max: Math.max(item.places, 1), value: fill, 'aria-label': 'Used places' }),
  );
}

function banners(item: Instance, now: number, problem: string | undefined): VNode | null {
  const pause = item.harnessPauseReason ? `: ${item.harnessPauseReason}` : '';
  const bad = [
    problem,
    item.problem,
    item.missingLabels.length > 0 && `Labels are missing on GitHub: ${item.missingLabels.join(', ')}`,
  ];
  const calm = [
    item.setup !== 'done' && `Setup ${item.setup}`,
    item.takesNoTickets && `Takes no new tickets: ${item.takesNoTickets}`,
    item.harnessPausedUntil
    && `New sessions are paused, the next try is ${relative(item.harnessPausedUntil, now)}${pause}`,
  ];
  const all = [
    ...bad.filter((text) => text).map((text) => h('p', { class: 'banner bad' }, text)),
    ...calm.filter((text) => text).map((text) => h('p', { class: 'banner' }, text)),
  ];
  return all.length > 0 ? h('div', { id: 'banners' }, all) : null;
}

function needsYou(item: Instance): VNode | null {
  const list = waiting(item);
  if (list.length === 0) return null;
  return section(
    'needs',
    'Needs you',
    h(
      'ul',
      { class: 'chips' },
      list.map((task) =>
        h(
          'li',
          { class: 'chip human' },
          issue(item, task.issue),
          ` ${task.title || task.phase}`,
          h('span', { class: 'sub' }, task.state),
        )
      ),
    ),
  );
}

export function matches(task: Task, query: string): boolean {
  const text = [`#${task.issue}`, task.title, task.phase, task.state, task.owner, task.branch, task.reason];
  return text.join(' ').toLowerCase().includes(query.trim().toLowerCase());
}

function tasks(item: Instance, choice: Choice, now: number): VNode {
  if (item.tasks.length === 0) return section('tasks', 'Tasks', h('p', { class: 'sub' }, 'No tasks.'));
  const list = item.tasks.filter((task) => matches(task, choice.filter));
  if (list.length === 0) return section('tasks', 'Tasks', h('p', { class: 'sub' }, 'No task matches the filter.'));
  return section(
    'tasks',
    'Tasks',
    table(
      ['Issue', 'Title', 'Phase', 'Now', 'Pull request', 'Tries'],
      list.flatMap((task) => {
        const open = task.issue === choice.issue;
        const row = h(
          'tr',
          { class: task.needsPerson && 'human' },
          h(
            'td',
            {},
            h('button', {
              type: 'button',
              class: 'row',
              'data-key': `task-${task.issue}`,
              'data-issue': task.issue,
              'aria-expanded': String(open),
            }, `#${task.issue}`),
          ),
          h('td', {}, task.title || '—'),
          h('td', { class: `mono ${tone(task)}` }, task.phase),
          h('td', {}, task.state),
          h('td', { class: 'mono' }, pull(item, task)),
          h('td', { class: 'mono' }, tries(task) || '—'),
        );
        return open ? [row, h('tr', { class: 'opened' }, h('td', { colspan: 6 }, details(item, task, now)))] : [row];
      }),
    ),
  );
}

function table(heads: string[], rows: VNode[]): VNode {
  return h(
    'div',
    { class: 'scroll', tabindex: 0, role: 'group', 'aria-label': heads.join(', ') },
    h(
      'table',
      {},
      h('thead', {}, h('tr', {}, heads.map((head) => h('th', { scope: 'col' }, head)))),
      h('tbody', {}, rows),
    ),
  );
}

function pull(item: Instance, task: Task): Child[] {
  const number = task.pullRequest;
  return number ? link(github(item.repository, 'pull', number), `#${number}`) : ['—'];
}

function tries(task: Task): string {
  return Object.entries(task.tries).map(([kind, times]) => `${kind} ${times}`).join(', ');
}

function details(item: Instance, task: Task, now: number): VNode {
  const sessions = task.sessions.map((session) =>
    [
      session.role,
      session.for,
      session.harness,
      session.model,
      relative(session.started, now),
      session.cut && 'ended without a result',
    ]
      .filter((part) => part)
      .join(' ')
  );
  const fields: [string, Child[]][] = [
    ['Ticket', issue(item, task.issue)],
    ['Reason', [task.reason]],
    ['Problem', [task.problem]],
    ['Next try', [task.nextTry && relative(task.nextTry, now)]],
    ['CI since', [task.ciSince && relative(task.ciSince, now)]],
    ['Merge', [task.landRequested && 'requested']],
    ['Owner', [task.owner]],
    ['Attempt', [task.attempt]],
    ['Process id', [task.session]],
    ['Branch', [task.branch]],
    ['Commit', [short(task.head)]],
    ['Worktree', [task.worktree]],
    ['Sessions', [sessions.join(' · ')]],
  ];
  return h(
    'dl',
    { class: 'detail' },
    fields
      .filter(([, value]) => value.some((part) => part))
      .map(([label, value]) => h('div', {}, h('dt', {}, label), h('dd', {}, value))),
  );
}

function queue(item: Instance, now: number): VNode {
  const state = item.mergeQueue;
  const batch = state.issues.length > 0
    ? h(
      'p',
      {},
      `${state.state} `,
      issues(item, state.issues),
      state.candidate && ` at ${short(state.candidate)}`,
      state.since && `, ${relative(state.since, now)}`,
      state.tries > 1 && `, try ${state.tries}`,
    )
    : h('p', { class: 'sub' }, 'Nothing is being merged.');
  return section(
    'queue',
    'Merge queue',
    batch,
    state.waiting.length > 0 && h('p', {}, 'Waiting: ', issues(item, state.waiting)),
    state.suspects.length > 0
      && h('p', {}, 'A batch failed. Still to test apart: ', issues(item, state.suspects.flat())),
  );
}

function tickets(item: Instance): VNode {
  return section(
    'tickets',
    'Ready tickets that wait',
    item.skipped.length > 0
      ? table(
        ['Issue', 'Why'],
        item.skipped.map((skip) =>
          h('tr', {}, h('td', { class: 'mono' }, issue(item, skip.issue)), h('td', {}, skip.reason))
        ),
      )
      : h('p', { class: 'sub' }, 'None at the last heartbeat.'),
  );
}

function figures(item: Instance): VNode | null {
  const list = numbers(item.numbers);
  if (list.length === 0) return null;
  return section(
    'numbers',
    'Numbers',
    h('ul', { class: 'chips' }, list.map((one) => h('li', { class: 'chip' }, `${one.label} `, h('b', {}, one.value)))),
  );
}

function upkeep(item: Instance): VNode | null {
  const lines = [
    ...item.sources.map((source) => `Source ${source}`),
    item.recovery && `Recovery of stopped tasks: ${item.recovery}`,
    item.selfHeal && `Last self-heal: ${item.selfHeal}`,
  ].filter((line) => line);
  if (lines.length === 0) return null;
  return section('upkeep', 'Sources and upkeep', h('ul', {}, lines.map((line) => h('li', {}, line))));
}

function log(item: Instance): VNode {
  return section(
    'log',
    'Dispatcher log, newest first',
    item.log.length > 0
      ? h('pre', { class: 'log', tabindex: 0, 'aria-labelledby': 'log-title' }, item.log.toReversed().join('\n'))
      : h('p', { class: 'sub' }, 'The log is empty.'),
  );
}

function raw(item: Instance, choice: Choice): VNode {
  return h(
    'details',
    { id: 'raw', open: choice.raw },
    h('summary', { 'data-key': 'raw' }, 'Full snapshot'),
    choice.raw && h('pre', { class: 'log', tabindex: 0, 'aria-label': 'Full snapshot' }, JSON.stringify(item, null, 2)),
  );
}
