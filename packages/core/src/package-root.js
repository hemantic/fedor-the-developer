import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

/** Absolute path to the fedor-the-developer skill / repo root (contains defaults/). */
export function skillRoot() {
  return path.resolve(__dirname, '../../..');
}

export function defaultsDir() {
  return path.join(skillRoot(), 'defaults');
}
