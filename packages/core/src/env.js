import fs from 'node:fs';
import path from 'node:path';

/**
 * Fill empty environment variables from the checkout `.env`.
 * Does not override variables that are already set.
 *
 * @param {string} root
 */
export function loadProjectEnv(root) {
  const file = path.join(root, '.env');
  if (!fs.existsSync(file)) {
    return;
  }
  for (const line of fs.readFileSync(file, 'utf8').split('\n')) {
    const match = line.match(/^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)\s*$/);
    if (!match) {
      continue;
    }
    if (process.env[match[1]] != null && process.env[match[1]] !== '') {
      continue;
    }
    let value = match[2].trim();
    if (
      (value.startsWith('"') && value.endsWith('"')) ||
      (value.startsWith("'") && value.endsWith("'"))
    ) {
      value = value.slice(1, -1);
    }
    process.env[match[1]] = value;
  }
}
