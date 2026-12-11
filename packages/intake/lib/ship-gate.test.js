import assert from 'node:assert/strict';
import test from 'node:test';
import {
  classifyDependabotUpdate,
  evaluateAutoShip,
  evaluateDependabotShip,
  isForbiddenAutoShipPath,
  isUiPath,
} from './ship-gate.js';

test('UI paths are rejected', () => {
  assert.equal(isUiPath('resources/js/dashboard/Foo.vue'), true);
  assert.equal(isUiPath('app/Services/Foo.php'), false);
  assert.equal(isForbiddenAutoShipPath('resources/views/x.blade.php'), true);
  assert.equal(isForbiddenAutoShipPath('database/migrations/2024_01_01_foo.php'), true);
  assert.equal(isForbiddenAutoShipPath('routes/web.php'), true);
  assert.equal(isForbiddenAutoShipPath('app/Policies/TaskPolicy.php'), true);
  assert.equal(isForbiddenAutoShipPath('app/Models/Permission.php'), true);
  assert.equal(isForbiddenAutoShipPath('config/app.php'), true);
  assert.equal(isForbiddenAutoShipPath('.github/workflows/tests.yml'), true);
  assert.equal(isForbiddenAutoShipPath('scripts/intake/lib/tick.js'), true);
  assert.equal(isForbiddenAutoShipPath('scripts/deploy-prod-roll.sh'), true);
  assert.equal(isForbiddenAutoShipPath('.env.prod'), true);
  assert.equal(isForbiddenAutoShipPath('app/Services/Thing.php'), false);
});

test('auto-ship requires tests and forbids UI', () => {
  const ok = evaluateAutoShip(['app/Services/Thing.php', 'tests/Unit/ThingTest.php']);
  assert.equal(ok.ok, true);

  const noTests = evaluateAutoShip(['app/Services/Thing.php']);
  assert.equal(noTests.ok, false);
  assert.match(noTests.reasons[0], /tests\//);

  const ui = evaluateAutoShip(['resources/js/x.js', 'tests/Unit/XTest.php']);
  assert.equal(ui.ok, false);
  assert.ok(ui.reasons.some((reason) => reason.includes('resources/js')));
});

test('Dependabot classification from title', () => {
  assert.equal(classifyDependabotUpdate('Bump lodash from 4.17.20 to 4.17.21'), 'patch');
  assert.equal(classifyDependabotUpdate('Bump lodash from 4.17.20 to 4.18.0'), 'minor');
  assert.equal(classifyDependabotUpdate('Bump lodash from 4.17.20 to 5.0.0'), 'major');
  assert.equal(classifyDependabotUpdate('Bump lodash from 4.18.0 to 4.17.20'), 'downgrade');
  assert.equal(classifyDependabotUpdate('Bump foo (security)'), 'security');
  assert.equal(
    classifyDependabotUpdate('Bump eslint-plugin-security from 1.0.0 to 2.0.0'),
    'major',
  );
  assert.equal(
    classifyDependabotUpdate('Bump left-pad from 1.2.3 to 1.2.4', ['security']),
    'security',
  );
});

test('Dependabot group body is classified from version pairs outside release notes', () => {
  const tiptapBody = [
    'Bumps the tiptap group with 2 updates:',
    '',
    '| Package | From | To |',
    '| --- | --- | --- |',
    '| [@tiptap/core](https://example) | `3.32.0` | `3.32.2` |',
    '| [@tiptap/pm](https://example) | `3.32.0` | `3.32.2` |',
    '<details><summary>Release notes</summary>from 1.0.0 to 9.0.0</details>',
  ].join('\n');
  assert.equal(
    classifyDependabotUpdate('Bump the tiptap group with 15 updates', [], tiptapBody),
    'patch',
  );

  const mixedBody = [
    'Updates `vite` from 8.2.2 to 8.2.4',
    'Updates `zod` from 3.25.76 to 4.6.7',
  ].join('\n');
  assert.equal(
    classifyDependabotUpdate(
      'Bump the npm_and_yarn group across 2 directories with 2 updates',
      [],
      mixedBody,
    ),
    'major',
  );

  const minorBody = '| left-pad | `1.2.3` | `1.3.0` |\n| ms | `2.1.3` | `2.1.4` |';
  assert.equal(
    classifyDependabotUpdate('Bump the utilities group with 2 updates', [], minorBody),
    'minor',
  );
});

test('Dependabot ship allows the patch PRs that match current policy', () => {
  const rector = evaluateDependabotShip({
    files: ['composer.lock'],
    title: 'Bump driftingly/rector-laravel from 2.7.0 to 2.7.3',
  });
  assert.equal(rector.ok, true);
  assert.equal(rector.kind, 'patch');

  const tiptap = evaluateDependabotShip({
    files: ['package-lock.json', 'package.json'],
    title: 'Bump the tiptap group with 15 updates',
    body: [
      '| Package | From | To |',
      '| [@tiptap/core](https://example) | `3.32.0` | `3.32.2` |',
      '| [@tiptap/starter-kit](https://example) | `3.32.0` | `3.32.2` |',
    ].join('\n'),
  });
  assert.equal(tiptap.ok, true);
  assert.equal(tiptap.kind, 'patch');

  const groupedMajor = evaluateDependabotShip({
    files: ['package-lock.json', 'package.json'],
    title: 'Bump the npm_and_yarn group across 2 directories with 2 updates',
    body: 'Updates `vite` from 8.2.2 to 8.2.4\nUpdates `zod` from 3.25.76 to 4.6.7',
  });
  assert.equal(groupedMajor.ok, false);
  assert.equal(groupedMajor.kind, 'major');
});

test('Dependabot ship allows lockfile patch only', () => {
  const ok = evaluateDependabotShip({
    files: ['package-lock.json', 'package.json'],
    title: 'Bump left-pad from 1.2.3 to 1.2.4',
  });
  assert.equal(ok.ok, true);
  assert.equal(ok.kind, 'patch');

  const empty = evaluateDependabotShip({
    files: [],
    title: 'Bump left-pad from 1.2.3 to 1.2.4',
  });
  assert.equal(empty.ok, false);

  const major = evaluateDependabotShip({
    files: ['composer.lock', 'composer.json'],
    title: 'Bump symfony/http-foundation from 6.4.0 to 7.0.0',
  });
  assert.equal(major.ok, false);

  const extra = evaluateDependabotShip({
    files: ['package-lock.json', 'README.md'],
    title: 'Bump left-pad from 1.2.3 to 1.2.4',
  });
  assert.equal(extra.ok, false);
});
