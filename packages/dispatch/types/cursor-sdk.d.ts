/**
 * `@cursor/sdk` is installed in the dispatcher's own node_modules, which the
 * CI image does not install — and the local-runtime calls the dispatcher makes
 * are wider than the published types anyway. `tsconfig.json` maps the import
 * here so the check reads the same with or without that install.
 */
export const Agent: any;
