import { defineConfig } from '@playwright/test';

// The runner of CI already has this browser. On a machine of a developer
// `npx playwright install chromium` brings one.
const channel = process.env['CI'] ? { channel: 'chrome' } : {};

export default defineConfig({
  testDir: 'browser',
  forbidOnly: true,
  retries: 0,
  timeout: 20_000,
  use: { ...channel, colorScheme: 'dark' },
});
