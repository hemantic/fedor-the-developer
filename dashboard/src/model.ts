/**
 * What `/api/snapshot` sends. `internal/cli/dashboard.go` writes it, and
 * `test/snapshot.json` holds both sides to the same names.
 */
export interface Snapshot {
  program: string;
  machine: Machine;
  instances: Instance[];
  problem?: string;
}

export interface Machine {
  maxSessions: number;
  sessions: { instance: string; launch: string; kind: string }[];
  waiting: { instance: string; since: string }[];
  github: { name: string; apis: Record<string, Budget> }[];
  selfImprovement: string;
  updates: Updates;
  problem?: string;
}

export interface Updates {
  version: string;
  waiting?: { version: string; from: string };
  failure?: { version: string; reason: string };
  question?: { version: string; text: string };
  problem?: string;
}

export interface Budget {
  limit: number;
  remaining: number;
  reset: string;
}

export interface Instance {
  name: string;
  repository: string;
  checkout: string;
  version: string;
  running: boolean;
  claiming: boolean;
  startsAtLogin: boolean;
  harness: string;
  model?: string;
  places: number;
  usedPlaces: number;
  heartbeat: string | null;
  problem?: string;
  setup: string;
  takesNoTickets?: string;
  skipped: { issue: number; reason: string }[];
  selfHeal?: string;
  recovery?: string;
  sources: string[];
  tasks: Task[];
  verdict: string;
  harnessPausedUntil: string | null;
  harnessPauseReason?: string;
  missingLabels: string[];
  mergeQueue: MergeQueue;
  numbers: Sample[];
  log: string[];
}

export interface Task {
  issue: number;
  title: string;
  phase: string;
  state: string;
  reason?: string;
  pullRequest?: number;
  branch: string;
  session?: number;
  owner: string;
  needsPerson: boolean;
  attempt: number;
  worktree: string;
  head?: string;
  problem?: string;
  tries: Record<string, number>;
  nextTry: string | null;
  ciSince: string | null;
  landRequested: boolean;
  sessions: Session[];
}

export interface Session {
  role: string;
  for?: string;
  harness: string;
  model?: string;
  phase: string;
  started: string;
  cut: boolean;
}

export interface MergeQueue {
  state: string;
  issues: number[];
  candidate?: string;
  since: string | null;
  tries: number;
  waiting: number[];
  suspects: number[][];
}

export interface Sample {
  name: string;
  labels: Record<string, string>;
  value: number;
}

/** What the person chose on the page. The program never learns it. */
export interface Choice {
  instance: string;
  issue: number | null;
  filter: string;
  raw: boolean;
}
