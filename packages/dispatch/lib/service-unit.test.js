import assert from 'node:assert/strict';
import test from 'node:test';
import {
  renderLaunchdDaemon,
  renderSystemdDaemon,
  renderSystemdImproveTimer,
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
    fn();
  } finally {
    if (saved === undefined) {
      delete process.env.FEDOR_CONFIG_DIR;
    } else {
      process.env.FEDOR_CONFIG_DIR = saved;
    }
  }
}

test('launchd unit starts the fedor CLI against the target checkout', () => {
  withConfigDir('/opt/fedor/templates/examples/example', () => {
    const env = serviceEnvironment('/repos/example-app');
    const xml = renderLaunchdDaemon({
      label: 'com.fedor.dispatch',
      root: '/repos/example-app',
      log: '/tmp/daemon.log',
      nodePath: '/usr/local/bin/node',
      cliPath: '/opt/fedor/packages/dispatch/cli.js',
      env,
    });
    assert.match(xml, /com\.fedor\.dispatch/);
    assert.match(xml, /\/opt\/fedor\/packages\/dispatch\/cli\.js/);
    assert.match(xml, /daemon/);
    assert.match(xml, /run/);
    assert.match(xml, /FEDOR_REPO_ROOT/);
    assert.match(xml, /\/repos\/example-app/);
    assert.match(xml, /FEDOR_CONFIG_DIR/);
    assert.match(xml, /templates\/examples\/example/);
    assert.doesNotMatch(xml, /scripts\/dispatch/);
    assert.match(xml, /\.local\/bin/);
  });
});

test('launchd unit omits FEDOR_CONFIG_DIR when no profile is selected', () => {
  withConfigDir(undefined, () => {
    const xml = renderLaunchdDaemon({
      label: 'com.fedor.dispatch',
      root: '/repos/app',
      log: '/tmp/daemon.log',
      nodePath: '/usr/bin/node',
      cliPath: '/opt/fedor/packages/dispatch/cli.js',
      env: serviceEnvironment('/repos/app'),
    });
    assert.doesNotMatch(xml, /FEDOR_CONFIG_DIR/);
    assert.match(xml, /FEDOR_REPO_ROOT/);
  });
});

test('systemd unit and timer target the fedor CLI', () => {
  withConfigDir('/opt/fedor/templates/examples/example', () => {
    const env = serviceEnvironment('/repos/example-app');
    const unit = renderSystemdDaemon({
      label: 'com.fedor.dispatch',
      root: '/repos/example-app',
      log: '/tmp/daemon.log',
      nodePath: '/usr/bin/node',
      cliPath: '/opt/fedor/packages/dispatch/cli.js',
      env,
    });
    assert.match(
      unit,
      /ExecStart="\/usr\/bin\/node" "\/opt\/fedor\/packages\/dispatch\/cli\.js" daemon run/,
    );
    assert.match(unit, /FEDOR_REPO_ROOT="\/repos\/example-app"/);
    assert.match(unit, /FEDOR_CONFIG_DIR="\/opt\/fedor\/templates\/examples\/example"/);
    const timer = renderSystemdImproveTimer({ label: 'com.fedor.dispatch-improve', hour: 9 });
    assert.match(timer, /OnCalendar=\*-\*-\* 09:00:00/);
  });
});
