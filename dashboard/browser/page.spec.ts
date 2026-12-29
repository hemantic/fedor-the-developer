import AxeBuilder from '@axe-core/playwright';
import { expect } from '@playwright/test';
import { slots, test } from './program.ts';

const state = 'example-app-7f3a2c/state/slots.json';

test('the page follows the files of the machine', async ({ page, program }) => {
  await page.goto(program.url);
  await expect(page.getByRole('status')).toHaveText('live');
  await expect(page.locator('#meta')).toHaveText('2 instances · 1 task needs you');
  await expect(page).toHaveTitle('example-app-7f3a2c · Fedor');
  await expect(page.locator('#needs')).toContainText('<img src=x');
  const next = structuredClone(slots) as { slots: Record<string, object> };
  next.slots['16'] = { issue: 16, phase: 'needs_input', wait: 'person', stored: { Title: 'Which currency?' } };
  await program.write(state, next);
  await expect(page.locator('#needs')).toContainText('Which currency?');
  await expect(page.locator('#meta')).toContainText('2 tasks need you');
});

test('the keyboard is enough, and an update does not take the focus', async ({ page, program }) => {
  await page.goto(program.url);
  const task = page.getByRole('button', { name: '#12' });
  await task.focus();
  await page.keyboard.press('Enter');
  await expect(task).toHaveAttribute('aria-expanded', 'true');
  await expect(task).toBeFocused();
  await expect(page.locator('.detail')).toContainText('fedor/12');
  const filter = page.getByLabel('Filter tasks');
  await filter.fill('csv');
  await program.write(state, { slots: { 12: slots.slots[12] } });
  await expect(page.locator('#needs')).toHaveCount(0);
  await expect(filter).toBeFocused();
  await expect(filter).toHaveValue('csv');
});

test('an instance is chosen by click and by address', async ({ page, program }) => {
  await page.goto(program.url);
  await page.getByRole('button', { name: 'example-site-b41d09' }).click();
  await expect(page.locator('#hero h2')).toHaveText('example-site-b41d09');
  await page.reload();
  await expect(page.locator('#hero h2')).toHaveText('example-site-b41d09');
  await page.getByText('Full snapshot').click();
  await expect(page.locator('#raw pre')).toContainText('"repository": "owner/example-site"');
});

for (const [name, width] of [['wide', 1280], ['narrow', 360]] as const) {
  test(`the ${name} page is accessible and fits`, async ({ page, program }) => {
    await page.setViewportSize({ width, height: 800 });
    await page.goto(program.url);
    await page.getByRole('button', { name: '#14' }).click();
    await page.getByText('Full snapshot').click();
    const report = await new AxeBuilder({ page }).analyze();
    expect(report.violations.map((one) => `${one.id}: ${one.nodes.map((node) => node.html).join(' ')}`)).toEqual([]);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  });
}

test.describe('a lost connection', () => {
  test('is said, and ends by itself', async ({ page, program, problems }) => {
    await page.goto(program.url);
    await expect(page.getByRole('status')).toHaveText('live');
    const port = new URL(program.url).port;
    await program.stop();
    await expect(page.getByRole('status')).toContainText('what you see is old');
    await program.start(port);
    await expect(page.getByRole('status')).toHaveText('live');
    // The browser itself logs the refused connections.
    problems.splice(0, problems.length, ...problems.filter((text) => !/ERR_|net::/.test(text)));
  });
});
