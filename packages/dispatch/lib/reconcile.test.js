import assert from 'node:assert/strict';
import test from 'node:test';
import { planReconcile } from './reconcile.js';

test('an orphan numbered worktree for an open go issue is adopted', () => {
  const actions = planReconcile({
    slots: [{ issue: 258, phase: 'review', worktreeExists: true }],
    worktrees: [
      {
        issue: 278,
        branch: '278-bi-monthly',
        path: '/tmp/278-bi-monthly',
        issueOpen: true,
        labels: ['go', 'plan-required'],
        title: 'Bi-monthly',
      },
      {
        issue: 146,
        branch: '146-fitness',
        path: '/tmp/146-fitness',
        issueOpen: false,
        labels: [],
      },
    ],
  });
  assert.deepEqual(
    actions.map((action) => action.type + ':' + action.issue),
    ['adopt-orphan:278'],
  );
  assert.equal(actions[0].fast, false);
});

test('a worktree with slot.json is adopted as-is and a missing worktree is reprovisioned', () => {
  const actions = planReconcile({
    slots: [
      { issue: 10, phase: 'implement', worktreeExists: false, provision: { status: 'idle' } },
    ],
    worktrees: [
      {
        issue: 11,
        branch: '11-task',
        path: '/tmp/11-task',
        slotJson: { issue: 11, phase: 'review', owner: 'sdk' },
      },
    ],
    claimedIssues: [{ number: 12, title: 'Lost claim', labels: ['1. claimed'] }],
  });
  assert.deepEqual(
    actions.map((action) => action.type),
    ['adopt-slot', 'reprovision', 'adopt-claimed'],
  );
});

test('a running provision is not reset when the worktree is not there yet', () => {
  const actions = planReconcile({
    slots: [
      { issue: 3, phase: 'provisioning', worktreeExists: false, provision: { status: 'running' } },
    ],
    worktrees: [],
  });
  assert.deepEqual(actions, []);
});
