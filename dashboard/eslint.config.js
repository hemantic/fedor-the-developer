import eslint from '@eslint/js';
import { defineConfig } from 'eslint/config';
import tseslint from 'typescript-eslint';

/** Ways to turn text into markup or code. The page has no use for them. */
const unsafe = ['innerHTML', 'outerHTML', 'insertAdjacentHTML', 'srcdoc'];

export default defineConfig(
  { ignores: ['test-results/'] },
  {
    files: ['**/*.ts'],
    extends: [eslint.configs.recommended, tseslint.configs.strictTypeChecked],
    languageOptions: { parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname } },
    rules: {
      complexity: ['error', 15],
      'no-restricted-properties': [
        'error',
        ...unsafe.map((property) => ({ property, message: 'Build elements with h(); text stays text.' })),
        { object: 'document', property: 'write', message: 'Build elements with h().' },
      ],
      '@typescript-eslint/restrict-template-expressions': ['error', { allowNumber: true }],
      '@typescript-eslint/switch-exhaustiveness-check': 'error',
    },
  },
  {
    // The runner of the unit tests reports on its own promises.
    files: ['test/**/*.ts', 'browser/**/*.ts'],
    rules: { '@typescript-eslint/no-floating-promises': 'off', 'no-empty-pattern': 'off' },
  },
);
