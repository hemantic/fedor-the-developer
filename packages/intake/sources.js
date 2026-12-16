/**
 * The only project scope the intake daemon reads.
 * Access goes through the named Cursor MCP servers, not a copied API token.
 */
export const intakeSources = {
  sentry: {
    server: 'sentry',
    organizationSlug: 'zetique',
    project: 'zetique-crm',
    regionUrl: 'https://us.sentry.io',
  },
  grafana: {
    server: 'grafana',
    app: 'zetique-crm',
    composeProject: 'zetique-crm-prod',
  },
  aikido: {
    server: 'aikido',
    repoName: 'zetique-crm',
  },
};
