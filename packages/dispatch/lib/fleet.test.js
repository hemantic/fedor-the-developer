import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import {
  buildFleetReport,
  formatFleet,
  isDispatchDaemonLabel,
  listFleetMembers,
  loadFleetCatalog,
  parseLaunchdUnit,
  parseSystemdUnit,
  registerFleetEntry,
  resolveFleetSelector,
  unregisterFleetEntry,
} from './fleet.js';
import {
  renderLaunchdDaemon,
  renderSystemdDaemon,
  serviceEnvironment,
} from './service-unit.js';

function withConfigDir(dir, fn) {
  const saved = process.env.FEDOR_CONFIG_DIR;
  if (dir === undefined) {
    delete process.env.FEDOR_CONFIG_DIR;
  } else {
    process.env.FEDOR_CONFIG_DIR = dir;
  }
  try {
    return fn();
  } finally {
    if (saved === undefined) {
      delete process.env.FEDOR_CONFIG_DIR;
    } else {
      process.env.FEDOR_CONFIG_DIR = saved;
    }
  }
}

test('isDispatchDaemonLabel accepts dispatch and rejects improve', () => {
  assert.equal(isDispatchDaemonLabel('com.zetique-crm.dispatch'), true);
  assert.equal(isDispatchDaemonLabel('com.app.dispatch'), true);
  assert.equal(isDispatchDaemonLabel('com.app.dispatch-improve'), false);
  assert.equal(isDispatchDaemonLabel('com.app.intake'), false);
  assert.equal(isDispatchDaemonLabel(''), false);
});

test('parseLaunchdUnit reads FEDOR_REPO_ROOT and label', () => {
  withConfigDir('/opt/fedor/templates/examples/zetique', () => {
    const xml = renderLaunchdDaemon({
      label: 'com.zetique-crm.dispatch',
      root: '/repos/zetique-crm',
      log: '/tmp/daemon.log',
      nodePath: '/usr/bin/node',
      cliPath: '/opt/fedor/packages/dispatch/cli.js',
      env: serviceEnvironment('/repos/zetique-crm'),
    });
    const unit = parseLaunchdUnit(xml, '/tmp/com.zetique-crm.dispatch.plist');
    assert.equal(unit?.label, 'com.zetique-crm.dispatch');
    assert.equal(unit?.root, path.resolve('/repos/zetique-crm'));
    assert.equal(unit?.configDir, path.resolve('/opt/fedor/templates/examples/zetique'));
    assert.equal(unit?.kind, 'launchd');
  });
});

test('parseLaunchdUnit ignores improve agents', () => {
  const xml = `<?xml version="1.0"?>
<plist><dict>
  <key>Label</key><string>com.app.dispatch-improve</string>
  <key>WorkingDirectory</key><string>/repos/app</string>
  <key>EnvironmentVariables</key><dict>
    <key>FEDOR_REPO_ROOT</key><string>/repos/app</string>
  </dict>
</dict></plist>`;
  assert.equal(parseLaunchdUnit(xml), null);
});

test('parseSystemdUnit reads Environment and WorkingDirectory', () => {
  withConfigDir('/opt/fedor/templates/examples/zetique', () => {
    const unitText = renderSystemdDaemon({
      label: 'com.zetique-crm.dispatch',
      root: '/repos/zetique-crm',
      log: '/tmp/daemon.log',
      nodePath: '/usr/bin/node',
      cliPath: '/opt/fedor/packages/dispatch/cli.js',
      env: serviceEnvironment('/repos/zetique-crm'),
    });
    const unit = parseSystemdUnit(
      unitText,
      '/home/u/.config/systemd/user/com.zetique-crm.dispatch.service',
    );
    assert.equal(unit?.label, 'com.zetique-crm.dispatch');
    assert.equal(unit?.root, path.resolve('/repos/zetique-crm'));
    assert.equal(unit?.configDir, path.resolve('/opt/fedor/templates/examples/zetique'));
    assert.equal(unit?.kind, 'systemd');
  });
});

test('catalog register and unregister round-trip', () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-fleet-cat-'));
  const catalogPath = path.join(home, '.fedor', 'dispatchers.json');
  try {
    registerFleetEntry(
      {
        root: '/repos/a',
        label: 'com.a.dispatch',
        configDir: '/cfg/a',
        mode: 'installed',
      },
      catalogPath,
    );
    registerFleetEntry(
      {
        root: '/repos/b',
        label: 'com.b.dispatch',
        mode: 'foreground',
      },
      catalogPath,
    );
    let entries = loadFleetCatalog(catalogPath);
    assert.equal(entries.length, 2);
    assert.equal(entries[0].root, path.resolve('/repos/a'));
    assert.equal(entries[1].mode, 'foreground');

    registerFleetEntry(
      {
        root: '/repos/a',
        label: 'com.a.dispatch',
        configDir: '/cfg/a2',
        mode: 'installed',
      },
      catalogPath,
    );
    entries = loadFleetCatalog(catalogPath);
    assert.equal(entries.length, 2);
    assert.equal(
      entries.find((e) => e.root === path.resolve('/repos/a'))?.configDir,
      path.resolve('/cfg/a2'),
    );

    unregisterFleetEntry('/repos/b', catalogPath);
    entries = loadFleetCatalog(catalogPath);
    assert.equal(entries.length, 1);
    assert.equal(entries[0].root, path.resolve('/repos/a'));
  } finally {
    fs.rmSync(home, { recursive: true, force: true });
  }
});

test('listFleetMembers merges units and catalog by root', () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'fedor-fleet-merge-'));
  const catalogPath = path.join(home, 'dispatchers.json');
  try {
    const units = [
      {
        root: '/repos/unit-only',
        label: 'com.unit-only.dispatch',
        configDir: null,
        unitPath: '/tmp/com.unit-only.dispatch.plist',
        kind: /** @type {'launchd'} */ ('launchd'),
      },
      {
        root: '/repos/both',
        label: 'com.both.dispatch',
        configDir: '/cfg/both',
        unitPath: '/tmp/com.both.dispatch.plist',
        kind: /** @type {'launchd'} */ ('launchd'),
      },
    ];
    registerFleetEntry(
      {
        root: '/repos/both',
        label: 'com.both.dispatch',
        configDir: '/cfg/both',
        mode: 'installed',
      },
      catalogPath,
    );
    registerFleetEntry(
      {
        root: '/repos/fg',
        label: 'com.fg.dispatch',
        mode: 'foreground',
      },
      catalogPath,
    );

    const members = listFleetMembers({ units, catalogPath });
    assert.equal(members.length, 3);

    const unitOnly = members.find((m) => m.root === path.resolve('/repos/unit-only'));
    assert.equal(unitOnly?.unitInstalled, true);
    assert.equal(unitOnly?.cataloged, false);

    const both = members.find((m) => m.root === path.resolve('/repos/both'));
    assert.equal(both?.unitInstalled, true);
    assert.equal(both?.cataloged, true);

    const fg = members.find((m) => m.root === path.resolve('/repos/fg'));
    assert.equal(fg?.unitInstalled, false);
    assert.equal(fg?.catalogMode, 'foreground');
  } finally {
    fs.rmSync(home, { recursive: true, force: true });
  }
});

test('listFleetMembers flags shared labels as conflicts', () => {
  const members = listFleetMembers({
    units: [
      {
        root: '/repos/one',
        label: 'com.shared.dispatch',
        configDir: null,
        unitPath: '/tmp/one.plist',
        kind: 'launchd',
      },
      {
        root: '/repos/two',
        label: 'com.shared.dispatch',
        configDir: null,
        unitPath: '/tmp/two.plist',
        kind: 'launchd',
      },
    ],
    catalog: [],
  });
  assert.equal(members.length, 2);
  assert.ok(members[0].conflicts.some((c) => c.includes('shared label')));
  assert.ok(members[1].conflicts.some((c) => c.includes('shared label')));
});

test('resolveFleetSelector matches label and unique path suffix', () => {
  const members = [
    {
      root: path.resolve('/repos/zetique-crm'),
      label: 'com.zetique-crm.dispatch',
      configDir: null,
      unitInstalled: true,
      cataloged: true,
      catalogMode: 'installed',
      unitPath: null,
      unitKind: null,
      conflicts: [],
    },
    {
      root: path.resolve('/repos/other'),
      label: 'com.other.dispatch',
      configDir: null,
      unitInstalled: true,
      cataloged: false,
      catalogMode: null,
      unitPath: null,
      unitKind: null,
      conflicts: [],
    },
  ];
  assert.equal(
    resolveFleetSelector('com.zetique-crm.dispatch', members).root,
    path.resolve('/repos/zetique-crm'),
  );
  assert.equal(resolveFleetSelector('zetique-crm', members).root, path.resolve('/repos/zetique-crm'));
  assert.throws(() => resolveFleetSelector('missing', members), /no dispatcher matching/);
});

test('resolveFleetSelector rejects ambiguous path suffixes', () => {
  const members = [
    {
      root: path.resolve('/a/app'),
      label: 'com.a.dispatch',
      configDir: null,
      unitInstalled: true,
      cataloged: false,
      catalogMode: null,
      unitPath: null,
      unitKind: null,
      conflicts: [],
    },
    {
      root: path.resolve('/b/app'),
      label: 'com.b.dispatch',
      configDir: null,
      unitInstalled: true,
      cataloged: false,
      catalogMode: null,
      unitPath: null,
      unitKind: null,
      conflicts: [],
    },
  ];
  assert.throws(() => resolveFleetSelector('app', members), /ambiguous path/);
});

test('buildFleetReport and formatFleet summarize without calling gh', () => {
  const report = buildFleetReport({
    units: [
      {
        root: '/repos/demo',
        label: 'com.demo.dispatch',
        configDir: null,
        unitPath: '/tmp/com.demo.dispatch.plist',
        kind: 'launchd',
      },
    ],
    catalog: [],
    statusFor: () => ({
      heartbeat: { pid: 42, lastTickAt: new Date().toISOString() },
      daemonAlive: true,
      active: 2,
      maxSlots: 5,
      needsYou: [{ issue: 1 }],
      mergeQueue: { items: [{ status: 'queued' }, { status: 'done' }], active: null },
      slots: [],
    }),
  });
  assert.equal(report.dispatchers.length, 1);
  assert.equal(report.dispatchers[0].active, 2);
  assert.equal(report.dispatchers[0].maxSlots, 5);
  assert.equal(report.dispatchers[0].needsYou, 1);
  assert.equal(report.dispatchers[0].mergeQueueDepth, 1);
  const text = formatFleet(report);
  assert.match(text, /com\.demo\.dispatch/);
  assert.match(text, /Active 2\/5/);
  assert.match(text, /Needs you: 1/);
  assert.match(text, /Merge queue depth: 1/);
});

test('formatFleet empty machine', () => {
  assert.equal(formatFleet({ dispatchers: [] }), 'No dispatchers found on this machine.');
});
