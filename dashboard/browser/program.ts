import { test as base } from '@playwright/test';
import { type ChildProcess, spawn } from 'node:child_process';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';

const BINARY = path.join(import.meta.dirname, '..', '..', 'dist', 'fedor');

/** The built program over a home directory of its own. */
export class Program {
  readonly home: string;
  url = '';
  private child: ChildProcess | null = null;

  constructor(home: string) {
    this.home = home;
  }

  async write(name: string, value: unknown): Promise<void> {
    const file = path.join(this.home, '.fedor', name);
    await mkdir(path.dirname(file), { recursive: true });
    await writeFile(file, typeof value === 'string' ? value : JSON.stringify(value));
  }

  async start(port = '0'): Promise<void> {
    const child = spawn(BINARY, ['dashboard', '--port', port], {
      env: { PATH: process.env['PATH'], HOME: this.home },
      stdio: ['ignore', 'ignore', 'pipe'],
    });
    this.child = child;
    this.url = await new Promise<string>((resolve, reject) => {
      let said = '';
      child.stderr.on('data', (part: Buffer) => {
        said += part.toString();
        const found = /http:\/\/\S+/.exec(said);
        if (found) resolve(found[0]);
      });
      child.once('exit', () => {
        reject(new Error(`the program ended: ${said}`));
      });
    });
  }

  async stop(): Promise<void> {
    const child = this.child;
    this.child = null;
    if (!child || child.exitCode !== null) return;
    const ended = new Promise((resolve) => child.once('exit', resolve));
    child.kill('SIGTERM');
    await ended;
  }
}

function slot(issue: number, change: object): object {
  return { issue, attempt: 1, owner: 'sdk', wait: 'running', phase: 'implement', branch: `fedor/${issue}`, ...change };
}

export const slots = {
  slots: {
    12: slot(12, { stored: { Title: 'Export the report as CSV' } }),
    14: slot(14, {
      phase: 'review',
      wait: 'person',
      pr: 15,
      reason: 'Comment /land to merge it.',
      stored: { Title: '<img src=x onerror="document.title=1">' },
    }),
  },
};

export const test = base.extend<{ program: Program; problems: string[] }>({
  program: async ({}, use) => {
    const program = new Program(await mkdtemp(path.join(tmpdir(), 'fedor-dashboard-')));
    for (const name of ['example-app-7f3a2c', 'example-site-b41d09']) {
      const repository = `owner/${name.slice(0, -7)}`;
      await program.write(`${name}/instance.json`, { name, repository, checkout: `/home/me/${name}`, declined: [] });
    }
    await program.write('example-app-7f3a2c/state/slots.json', slots);
    await program.write(
      'example-app-7f3a2c/logs/dispatcher.log',
      '2026-12-28T09:58:00Z issue 12: check-failed, try 1\n',
    );
    await program.start();
    await use(program);
    await program.stop();
    await rm(program.home, { recursive: true });
  },
  // A page that logs an error or loads something foreign fails its test.
  problems: [async ({ page, program }, use) => {
    const problems: string[] = [];
    page.on('pageerror', (error) => problems.push(error.message));
    page.on('console', (message) => {
      if (['error', 'warning'].includes(message.type())) problems.push(message.text());
    });
    page.on('request', (request) => {
      if (!request.url().startsWith(program.url) && !request.url().startsWith('data:')) problems.push(request.url());
    });
    await use(problems);
    base.expect(problems).toEqual([]);
  }, { auto: true }],
});
