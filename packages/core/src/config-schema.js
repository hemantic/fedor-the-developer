import { z } from 'zod';

export const LabelsSchema = z.object({
  go: z.string().default('go'),
  planRequired: z.string().default('plan-required'),
  approved: z.string().default('approved'),
  claimed: z.string().default('1. claimed'),
  plan: z.string().default('2. plan'),
  review: z.string().default('3. review'),
  ready: z.string().default('4. ready'),
  needsInput: z.string().default('needs-input'),
  blocked: z.string().default('blocked'),
  shipAuto: z.string().default('ship:auto'),
  renames: z.array(z.tuple([z.string(), z.string()])).default([
    ['dispatch-claimed', '1. claimed'],
    ['dispatch-plan', '2. plan'],
    ['dispatch-review', '3. review'],
    ['ready', '4. ready'],
  ]),
});

export const CiGateSchema = z.object({
  workflowName: z.string().default('Quality'),
  checkName: z.string().default('check'),
  statusContext: z.string().default('Quality / check'),
});

export const StateMachineSchema = z.object({
  maxSlots: z.number().int().positive().default(5),
  maxResumes: z.number().int().positive().default(4),
  ciHoldMs: z.number().int().nonnegative().default(120_000),
  runTimeoutMin: z.number().int().positive().default(120),
  tickIntervalMs: z.number().int().min(5000).default(60_000),
  model: z.string().default('composer-2.5'),
  reviewModel: z.string().optional(),
  capacityPhases: z
    .array(z.string())
    .default(['provisioning', 'plan', 'implement', 'publishing', 'awaiting_ci']),
  labels: LabelsSchema.default({}),
  ciGate: CiGateSchema.default({}),
  provisionCommand: z.string().nullable().default(null),
  devCommand: z.string().nullable().default(null),
  stopDevCommand: z.string().nullable().default(null),
  formatCommand: z.string().nullable().default(null),
  prepushCommand: z.string().nullable().default(null),
  composerVendorGate: z.boolean().default(false),
  serviceName: z.string().default(''),
  worktreesBase: z
    .enum(['fedor', 'cursor'])
    .default('fedor')
    .describe('Home subdirectory: ~/.fedor/worktrees or ~/.cursor/worktrees'),
});

export const AdaptersSchema = z.object({
  github: z
    .object({
      kind: z.enum(['gh-cli']).default('gh-cli'),
      command: z.string().default('gh'),
    })
    .default({}),
  agent: z
    .object({
      kind: z.enum(['cursor-sdk', 'cursor-cli', 'bb', 'claude-code']).default('cursor-sdk'),
      command: z.string().default('cursor'),
      apiKeyEnv: z.string().default('CURSOR_API_KEY'),
      claude: z
        .object({
          command: z.string().default('claude'),
          model: z.string().default(''),
          permissionMode: z
            .enum(['acceptEdits', 'auto', 'bypassPermissions', 'manual', 'dontAsk', 'plan'])
            .default('bypassPermissions'),
        })
        .default({}),
      bb: z
        .object({
          command: z.string().default('bb'),
          provider: z.string().default(''),
          model: z.string().default(''),
          permissionMode: z.enum(['accept-edits', 'auto', 'full']).default('full'),
          projectId: z.string().default(''),
          serverUrl: z.string().default(''),
        })
        .default({}),
    })
    .default({}),
});

export const ShipGateSchema = z.object({
  uiPathPrefixes: z.array(z.string()).default([]),
  forbiddenPathPrefixes: z.array(z.string()).default([]),
  forbiddenPathExact: z.array(z.string()).default([]),
  forbiddenPathSubstrings: z.array(z.string()).default([]),
  requireShipAutoLabel: z.boolean().default(true),
  dependabotLockfileOnly: z.boolean().default(true),
});

export const QualitySchema = z.object({
  enabled: z.boolean().default(false),
  baselineFiles: z.array(z.string()).default([]),
  workflowName: z.string().default('Quality'),
  jobNamePattern: z.string().default('jscpd|analyse|phpstan|lint'),
});

export const DeploySchema = z.object({
  enabled: z.boolean().default(false),
  command: z.string().nullable().default(null),
  healthUrl: z.string().nullable().default(null),
  promqlProbe: z.string().nullable().default(null),
  publishWorkflowName: z.string().default('Publish image'),
  defaultBranch: z.string().default('main'),
});

export const GrafanaSchema = z.object({
  enabled: z.boolean().default(false),
  server: z.string().default('grafana'),
  url: z.string().default(''),
  app: z.string().default(''),
  composeProject: z.string().default(''),
  infraAlertNames: z.array(z.string()).default([]),
});

export const SentrySchema = z.object({
  enabled: z.boolean().default(false),
  server: z.string().default('sentry'),
  host: z.string().default('https://sentry.io'),
  regionUrl: z.string().default(''),
  org: z.string().default(''),
  project: z.string().default(''),
  minEvents: z.number().int().nonnegative().default(1),
});

export const DependabotSchema = z.object({
  enabled: z.boolean().default(true),
});

export const AikidoSchema = z.object({
  enabled: z.boolean().default(false),
  server: z.string().default('aikido'),
  repoName: z.string().default(''),
  repoBranchName: z.string().default(''),
  workspaceName: z.string().default(''),
  severities: z.array(z.enum(['low', 'medium', 'high', 'critical'])).default(['high', 'critical']),
  issueTypes: z.array(z.string()).default([]),
  maxPages: z.number().int().positive().default(1),
});

export const IntakeSchema = z.object({
  tickIntervalMs: z.number().int().min(5000).default(300_000),
  maxOpen: z.number().int().positive().default(20),
  serviceName: z.string().default(''),
  shipGate: ShipGateSchema.default({}),
  quality: QualitySchema.default({}),
  deploy: DeploySchema.default({}),
  grafana: GrafanaSchema.default({}),
  sentry: SentrySchema.default({}),
  dependabot: DependabotSchema.default({}),
  aikido: AikidoSchema.default({}),
});

export const PromptsSchema = z.object({
  agentsFiles: z.array(z.string()).default(['AGENTS.md']),
  extraIncludes: z.array(z.string()).default([]),
  useBaseWhenMissing: z.boolean().default(true),
});

export const FedorConfigSchema = z.object({
  stateMachine: StateMachineSchema.default({}),
  adapters: AdaptersSchema.default({}),
  intake: IntakeSchema.default({}),
  prompts: PromptsSchema.default({}),
});

/** @typedef {z.infer<typeof FedorConfigSchema>} FedorConfig */
/** @typedef {z.infer<typeof StateMachineSchema>} StateMachineConfig */
/** @typedef {z.infer<typeof LabelsSchema>} LabelsConfig */
