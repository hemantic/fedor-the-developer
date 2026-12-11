import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {
  appendEvent,
  homeEventsPath,
  noteSlotEvent,
  readEvents,
  worktreeEventsPath,
} from './events.js';

test('worktreeEventsPath nests under .dispatch', () => {
  assert.equal(worktreeEventsPath('/tmp/wt'), path.join('/tmp/wt', '.dispatch', 'events.jsonl'));
});

test('appendEvent writes worktree log and home mirror for numbered slot dirs', () => {
  const worktree = fs.mkdtempSync(path.join(os.tmpdir(), 'dispatch-wt-'));
  const numbered = path.join(path.dirname(worktree), `991001-${path.basename(worktree)}`);
  fs.renameSync(worktree, numbered);
  fs.mkdirSync(path.join(numbered, '.dispatch'), { recursive: true });
  fs.writeFileSync(
    path.join(numbered, '.dispatch', 'slot.json'),
    JSON.stringify({ issue: 991001, branch: '991001-x' }),
  );

  const event = appendEvent(numbered, 991001, { type: 'phase', from: 'implement', to: 'review' });
  assert.equal(event.type, 'phase');
  assert.equal(fs.existsSync(worktreeEventsPath(numbered)), true);
  assert.match(fs.readFileSync(worktreeEventsPath(numbered), 'utf8'), /"to":"review"/);

  const mirror = homeEventsPath(numbered, 991001);
  assert.equal(fs.existsSync(mirror), true);
  assert.match(fs.readFileSync(mirror, 'utf8'), /"type":"phase"/);

  const events = readEvents(numbered, 991001, { worktree: numbered, limit: 10 });
  assert.ok(events.some((row) => row.type === 'phase' && row.to === 'review'));

  // Cleanup mirror line pollution from this test issue id.
  try {
    fs.unlinkSync(mirror);
  } catch {
    // ignore
  }
  fs.rmSync(numbered, { recursive: true, force: true });
});

test('noteSlotEvent returns null for invalid issue numbers', () => {
  assert.equal(noteSlotEvent(process.cwd(), { issue: -3 }, 'phase', {}), null);
});
