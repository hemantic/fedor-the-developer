/**
 * JSON GET with timeout. Returns null on non-2xx when `soft` is true.
 *
 * @param {string} url
 * @param {{ headers?: Record<string, string>, soft?: boolean, timeoutMs?: number }} [opts]
 */
export async function fetchJson(url, opts = {}) {
  const timeoutMs = opts.timeoutMs ?? 30_000;
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    const response = await fetch(url, {
      headers: opts.headers || {},
      signal: controller.signal,
    });
    if (!response.ok) {
      const text = await response.text().catch(() => '');
      if (opts.soft) {
        return null;
      }
      throw new Error(`HTTP ${response.status} for ${url}: ${text.slice(0, 200)}`);
    }
    return await response.json();
  } finally {
    clearTimeout(timer);
  }
}

/**
 * @param {string} url
 * @param {{ headers?: Record<string, string>, soft?: boolean, timeoutMs?: number }} [opts]
 */
export async function fetchText(url, opts = {}) {
  const timeoutMs = opts.timeoutMs ?? 15_000;
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    const response = await fetch(url, {
      headers: opts.headers || {},
      signal: controller.signal,
    });
    if (!response.ok) {
      if (opts.soft) {
        return null;
      }
      throw new Error(`HTTP ${response.status} for ${url}`);
    }
    return await response.text();
  } finally {
    clearTimeout(timer);
  }
}
