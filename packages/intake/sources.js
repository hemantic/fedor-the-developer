/**
 * MCP server names the intake daemon calls.
 * Project scope (Sentry org, Grafana app, Aikido repo) comes from dispatcher
 * settings, not from this file.
 */
export const intakeSources = {
  sentry: {
    server: 'sentry',
  },
  grafana: {
    server: 'grafana',
  },
  aikido: {
    server: 'aikido',
  },
};
