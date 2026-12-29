import assert from 'node:assert/strict';
import test from 'node:test';
import type { Choice, Instance, Snapshot } from '../src/model.ts';
import { h, textOf, type VNode } from '../src/node.ts';
import { board, fleet, health, matches, summary } from '../src/view.ts';
import shown from './shown.json' with { type: 'json' };
import sample from './snapshot.json' with { type: 'json' };

// The compiler checks the sample against the model, and a test of the program
// checks it against what the program writes.
const snapshot: Snapshot = sample;
const now = Date.parse('2026-12-28T10:05:00Z');
const nothing: Choice = { instance: '', issue: null, filter: '', raw: false };

function first(): Instance {
  const item = snapshot.instances[0];
  assert.ok(item);
  return item;
}

function show(change: Partial<Choice> = {}, state = snapshot): Map<string, VNode> {
  return new Map(board(state, { ...nothing, ...change }, now).map((node) => [node.props['id'] ?? '', node]));
}

function text(blocks: Map<string, VNode>, id: string): string {
  const node = blocks.get(id);
  assert.ok(node, `there is no block ${id}`);
  return textOf(node).replaceAll(/ +/g, ' ');
}

function find(node: VNode | string, tag: string): VNode[] {
  if (typeof node === 'string') return [];
  return [...(node.tag === tag ? [node] : []), ...node.children.flatMap((child) => find(child, tag))];
}

test('properties and children that are absent are left out', () => {
  assert.deepEqual(h('p', { a: true, b: false, c: null, d: 0 }, null, false, '', 0, ['x']), {
    tag: 'p',
    props: { a: '', d: '0' },
    children: ['0', 'x'],
  });
});

test('every block of a busy instance is shown', () => {
  const blocks = show();
  assert.deepEqual(
    [...blocks.keys()],
    ['hero', 'banners', 'needs', 'filter', 'tasks', 'queue', 'tickets', 'numbers', 'upkeep', 'log', 'raw'],
  );
  assert.match(text(blocks, 'hero'), /1\/3.*working.*last heartbeat 5m ago.*claude-code example-model/);
  for (
    const part of [
      'sentry was not read',
      'missing on GitHub: go',
      'the limit of open',
      'the next try is in 25m: the login expired',
    ]
  ) {
    assert.ok(text(blocks, 'banners').includes(part), part);
  }
  assert.match(text(blocks, 'queue'), /testing #20 , #22 at fedcba9 , 5m ago , try 2 Waiting: #23.*#24 , #25/);
  assert.match(text(blocks, 'tickets'), /#18 blocked by #12/);
  assert.match(text(blocks, 'upkeep'), /Source broken-base.*Recovery of stopped tasks: runs now.*nothing to change/);
  assert.match(text(blocks, 'log'), /merge queue.*\n.*check-failed/);
});

test('the page says everything that the terminal says', () => {
  const nodes = [...fleet(snapshot, nothing), ...board(snapshot, nothing, now)].map(textOf);
  const all = [summary(snapshot), ...nodes].join(' ').replaceAll(/ +/g, ' ');
  assert.deepEqual(shown.filter((part) => !all.includes(part)), []);
});

test('a quiet instance shows no empty warnings', () => {
  const blocks = show({ instance: 'example-site-b41d09' });
  assert.deepEqual([...blocks.keys()], ['hero', 'filter', 'tasks', 'queue', 'tickets', 'log', 'raw']);
  assert.match(text(blocks, 'hero'), /stopped.*service does not run · last heartbeat never/);
  assert.match(text(blocks, 'tasks'), /No tasks/);
  assert.match(text(blocks, 'log'), /The log is empty/);
});

test('the choices of the person change the page', () => {
  assert.equal(find(show().get('tasks') ?? '', 'dl').length, 0);
  const opened = text(show({ issue: 12 }), 'tasks');
  assert.match(opened, /Problem check-failed.*Process id 4242.*Commit 0123456.*fix-ci.*ended without a result/);
  assert.match(text(show({ issue: 19 }), 'tasks'), /Next try in 15m/);
  assert.match(text(show({ issue: 16 }), 'tasks'), /CI since 5m ago/);
  assert.match(text(show({ issue: 20 }), 'tasks'), /Merge requested/);
  assert.doesNotMatch(text(show({ filter: ' CACHE ' }), 'tasks'), /#12/);
  assert.match(text(show({ filter: 'nothing like it' }), 'tasks'), /No task matches/);
  assert.match(text(show({ raw: true }), 'raw'), /"checkout": "\/home\/me\/example-app"/);
});

test('a filter finds the number and the reason', () => {
  const task = first().tasks[1];
  assert.ok(task);
  assert.ok(matches(task, '#14') && matches(task, 'comment /land') && !matches(task, '#12'));
});

test('text from GitHub stays text', () => {
  const tasks = show().get('tasks') ?? '';
  assert.equal(find(tasks, 'img').length, 0);
  assert.ok(textOf(tasks).includes('<img src=x onerror=alert(1)>'));
});

test('links lead to GitHub only, and not at all for a strange name', () => {
  const nodes = [...show({ issue: 14 }).values()];
  const links = nodes.flatMap((node) => find(node, 'a'));
  assert.ok(links.length > 5);
  assert.ok(links.every((one) => one.props['href']?.startsWith('https://github.com/owner/example-app/')));
  const odd = { ...snapshot, instances: [{ ...first(), repository: 'javascript:alert(1)' }] };
  assert.equal([...show({ issue: 14 }, odd).values()].flatMap((node) => find(node, 'a')).length, 0);
});

test('health says stopped, whatever the last files say', () => {
  const item = first();
  assert.equal(health({ ...item, running: false }).text, 'stopped');
  assert.equal(health({ ...item, verdict: 'degraded' }).text, 'has a problem');
  assert.equal(health({ ...item, verdict: 'new-word' }).text, 'new-word');
});

test('an unknown phase and missing values do not break the page', () => {
  const item: Instance = structuredClone(first());
  const [task] = item.tasks;
  assert.ok(task);
  delete task.session;
  delete task.problem;
  delete item.harnessPauseReason;
  Object.assign(task, { phase: 'new-phase', title: '' });
  Object.assign(item, { places: 0, setup: 'unfinished', tasks: [task] });
  const blocks = show({ issue: 12 }, { ...snapshot, instances: [item], problem: 'a folder cannot be read' });
  assert.match(text(blocks, 'tasks'), /— new-phase/);
  assert.match(text(blocks, 'banners'), /a folder cannot be read.*Setup unfinished/);
});

test('the list names the machine and marks the chosen instance', () => {
  const nodes = fleet(snapshot, { ...nothing, instance: 'example-site-b41d09' });
  assert.deepEqual(nodes.map((node) => node.props['aria-current']), [undefined, 'true', undefined]);
  const all = nodes.map(textOf).join(' ');
  for (
    const part of [
      '1 needs you',
      '1 of 5 sessions',
      'waits for a place',
      '4321 of 5000',
      '1.5.0 waits',
      '1.4.1 was not kept',
      'waits for a decision',
      'no answer',
    ]
  ) {
    assert.ok(all.includes(part), part);
  }
  assert.equal(summary(snapshot), '2 instances · 1 task needs you');
});

test('a machine without instances says what to do', () => {
  const machine = { ...snapshot.machine, updates: { version: '' } };
  const empty: Snapshot = { program: 'dev', machine, instances: [] };
  assert.match(text(show({}, empty), 'empty'), /Connect a repository.*fedor init/);
  assert.equal(text(show({}, { ...empty, problem: 'no access' }), 'empty'), 'no access');
  assert.match(fleet(empty, nothing).map(textOf).join(' '), /Version dev/);
});
