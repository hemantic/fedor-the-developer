import assert from 'node:assert/strict';
import path from 'node:path';
import test from 'node:test';
import { renderInstallPlist } from './daemon.js';

test('intake launchd plist writes FEDOR_CONFIG_DIR from the selected profile', () => {
  const saved = process.env.FEDOR_CONFIG_DIR;
  const dir = path.resolve('/opt/fedor/templates/examples/zetique');
  process.env.FEDOR_CONFIG_DIR = dir;
  try {
    const xml = renderInstallPlist('/repos/zetique-crm');
    assert.match(xml, /<key>FEDOR_CONFIG_DIR<\/key>/);
    assert.match(xml, /templates\/examples\/zetique/);
    assert.match(xml, /<key>FEDOR_REPO_ROOT<\/key>/);
    assert.match(xml, /\/repos\/zetique-crm/);
  } finally {
    if (saved === undefined) {
      delete process.env.FEDOR_CONFIG_DIR;
    } else {
      process.env.FEDOR_CONFIG_DIR = saved;
    }
  }
});
