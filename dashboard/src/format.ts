import type { Sample } from './model.ts';

const MINUTE = 60;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/** How long a span is, in its largest useful unit. */
export function span(seconds: number): string {
  if (seconds < MINUTE) return `${Math.round(seconds)}s`;
  if (seconds < HOUR) return `${Math.round(seconds / MINUTE)}m`;
  if (seconds < 2 * DAY) return `${Math.round(seconds / HOUR)}h`;
  return `${Math.round(seconds / DAY)}d`;
}

/** A time beside now: `5m ago`, or `in 5m`. */
export function relative(iso: string | null, now: number): string {
  const at = Date.parse(iso ?? '');
  if (Number.isNaN(at)) return 'never';
  const seconds = (now - at) / 1000;
  return seconds < 0 ? `in ${span(-seconds)}` : `${span(seconds)} ago`;
}

export function clock(at: number): string {
  return new Date(at).toLocaleTimeString([], { hour12: false });
}

export function short(sha: string | undefined): string {
  return sha ? sha.slice(0, 7) : '';
}

export function count(amount: number, one: string, many = `${one}s`): string {
  return `${amount} ${amount === 1 ? one : many}`;
}

/**
 * An address on GitHub, or nothing when the name of the repository is not
 * plain. The name comes from a file, so it is not trusted to build a link.
 */
export function github(repository: string, kind: 'issues' | 'pull', number: number): string {
  if (!/^[\w.-]+\/[\w.-]+$/.test(repository) || !Number.isInteger(number)) return '';
  return `https://github.com/${repository}/${kind}/${number}`;
}

interface Shown {
  name: string;
  label: string;
  /** The label whose values are shown apart. Without it they are added up. */
  by?: string;
  format?: (value: number) => string;
}

const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 });

const SHOWN: Shown[] = [
  { name: 'dispatch_claimable', label: 'Ready tickets' },
  { name: 'dispatch_stall_slots', label: 'Tasks without progress' },
  { name: 'dispatch_run_stale', label: 'Silent sessions' },
  { name: 'dispatch_outcome_invalid', label: 'Unreadable results' },
  { name: 'dispatch_false_needs_input', label: 'Wait although checks passed' },
  { name: 'dispatch_launches_total', label: 'Sessions', by: 'prompt' },
  { name: 'dispatch_publish_total', label: 'Published', by: 'result' },
  { name: 'dispatch_ci_class_total', label: 'CI failures', by: 'class' },
  { name: 'dispatch_run_active_seconds_total', label: 'Agent time', format: span },
  { name: 'dispatch_tokens_total', label: 'Tokens', by: 'kind' },
];

/** The metrics that help a person, added up over the labels that do not. */
export function numbers(samples: Sample[]): { label: string; value: string }[] {
  return SHOWN.flatMap(({ name, label, by, format = (value: number) => compact.format(value) }) => {
    const sums = new Map<string, number>();
    for (const sample of samples.filter((item) => item.name === name)) {
      const key = by ? `${label}, ${sample.labels[by] ?? 'unknown'}` : label;
      sums.set(key, (sums.get(key) ?? 0) + sample.value);
    }
    return [...sums].map(([key, value]) => ({ label: key, value: format(value) }));
  });
}
