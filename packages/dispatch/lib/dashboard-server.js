import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import { packageRoot } from './paths.js';

/**
 * @returns {string}
 */
export function dashboardHtmlPath() {
  return path.join(packageRoot(), 'dashboard', 'index.html');
}

/**
 * Local read-only dashboard. Binds to 127.0.0.1 unless the caller picks another host.
 *
 * @param {{
 *   host?: string,
 *   port?: number,
 *   intervalMs?: number,
 *   htmlPath?: string,
 *   snapshot: () => any,
 * }} opts
 */
export function startDashboardServer(opts) {
  if (typeof opts?.snapshot !== 'function') {
    throw new Error('dashboard server needs a snapshot function');
  }
  const host = opts.host || '127.0.0.1';
  const port = opts.port ?? 4317;
  const intervalMs = opts.intervalMs ?? 1000;
  const htmlPath = opts.htmlPath || dashboardHtmlPath();
  /** @type {Set<import('node:http').ServerResponse>} */
  const clients = new Set();

  /**
   * @returns {any}
   */
  function take() {
    try {
      const next = opts.snapshot();
      if (!next || typeof next !== 'object') {
        return {
          generatedAt: new Date().toISOString(),
          error: 'snapshot returned nothing',
          dispatchers: [],
        };
      }
      return next;
    } catch (err) {
      return {
        generatedAt: new Date().toISOString(),
        error: err?.message || String(err),
        dispatchers: [],
      };
    }
  }

  let latest = take();

  /**
   * @param {any} snapshot
   */
  function broadcast(snapshot) {
    const payload = `data: ${JSON.stringify(snapshot)}\n\n`;
    for (const client of clients) {
      try {
        client.write(payload);
      } catch {
        clients.delete(client);
      }
    }
  }

  const timer = setInterval(() => {
    latest = take();
    broadcast(latest);
  }, intervalMs);

  const server = http.createServer((req, res) => {
    const url = new URL(req.url || '/', 'http://127.0.0.1');
    if (req.method !== 'GET' && req.method !== 'HEAD') {
      res.writeHead(405, { allow: 'GET, HEAD' });
      res.end();
      return;
    }
    if (url.pathname === '/api/snapshot') {
      const body = JSON.stringify(latest);
      res.writeHead(200, {
        'content-type': 'application/json; charset=utf-8',
        'cache-control': 'no-store',
        'x-content-type-options': 'nosniff',
      });
      res.end(req.method === 'HEAD' ? undefined : body);
      return;
    }
    if (url.pathname === '/api/stream') {
      res.writeHead(200, {
        'content-type': 'text/event-stream; charset=utf-8',
        'cache-control': 'no-store',
        connection: 'keep-alive',
        'x-content-type-options': 'nosniff',
      });
      if (req.method === 'HEAD') {
        res.end();
        return;
      }
      res.write(`data: ${JSON.stringify(latest)}\n\n`);
      clients.add(res);
      req.on('close', () => {
        clients.delete(res);
      });
      return;
    }
    if (url.pathname === '/' || url.pathname === '/index.html') {
      let html;
      try {
        html = fs.readFileSync(htmlPath);
      } catch {
        res.writeHead(500, { 'content-type': 'text/plain; charset=utf-8' });
        res.end('dashboard page is missing');
        return;
      }
      res.writeHead(200, {
        'content-type': 'text/html; charset=utf-8',
        'cache-control': 'no-store',
        'x-content-type-options': 'nosniff',
        'content-security-policy':
          "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'",
      });
      res.end(req.method === 'HEAD' ? undefined : html);
      return;
    }
    res.writeHead(404, { 'content-type': 'text/plain; charset=utf-8' });
    res.end('not found');
  });

  const ready = new Promise((resolve, reject) => {
    const fail = (err) => reject(err);
    server.once('error', fail);
    server.listen(port, host, () => {
      server.off('error', fail);
      const address = server.address();
      const bound = address && typeof address === 'object' ? address.port : port;
      const shown = host.includes(':') ? `[${host}]` : host;
      resolve(`http://${shown}:${bound}/`);
    });
  });

  return {
    server,
    ready,
    close() {
      clearInterval(timer);
      for (const client of clients) {
        client.end();
      }
      clients.clear();
      return new Promise((resolve, reject) => {
        server.close((err) => (err ? reject(err) : resolve()));
      });
    },
  };
}
