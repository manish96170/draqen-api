// Copied from events.md 5.1 (event queues) and 5.2 (job queues); F27 6.4 gives the rules. test/queues.test.ts compares this table with
// catalogs-snapshot/events.md and with the Go registry, so it cannot drift.
export type QueueKind = 'event' | 'job';

export interface QueueSpec {
  readonly name: string;
  readonly kind: QueueKind;
  readonly batch: number;
  // Visibility timeout of the spec (seconds). The queue gets max(visibilityS, function timeout), see visibilityTimeoutS.
  readonly visibilityS: number;
  // Event source mapping concurrency from the spec; unset where the spec has none (siem: 1 per workspace; job queues: not specified).
  readonly maxConcurrency?: number;
  // Redrive: receives before the message moves to the DLQ.
  readonly maxReceive: number;
  readonly fifo?: boolean;
  readonly batchWindowS: number;
  // Created only when the instance setting siemSink is true.
  readonly requires?: 'siemSink';
}

// worker-events has timeout 120 s, worker-jobs 900 s (F27 6.4). A job queue spec is the function timeout plus 60 s (960 s).
export const FUNCTION_TIMEOUT_S: Record<QueueKind, number> = { event: 120, job: 900 };

// SQS rejects an event source mapping concurrency below 2, so a spec of 1 becomes 2 (F27 6.4).
export const SQS_MIN_MAX_CONCURRENCY = 2;

// Visibility timeout = max(spec visibility, function timeout).
export const visibilityTimeoutS = (q: QueueSpec): number => Math.max(q.visibilityS, FUNCTION_TIMEOUT_S[q.kind]);
export const effectiveMaxConcurrency = (q: QueueSpec): number | undefined =>
  q.maxConcurrency === undefined ? undefined : Math.max(q.maxConcurrency, SQS_MIN_MAX_CONCURRENCY);

const ev = (name: string, batch: number, visibilityS: number, maxConcurrency: number, maxReceive = 5, batchWindowS = 0): QueueSpec => ({
  name, kind: 'event', batch, visibilityS, maxConcurrency, maxReceive, batchWindowS,
});
const job = (name: string): QueueSpec => ({ name, kind: 'job', batch: 1, visibilityS: 960, maxReceive: 5, batchWindowS: 0 });

export const QUEUES: readonly QueueSpec[] = [
  ev('events-webhooks', 10, 30, 5),
  ev('events-notifications', 10, 30, 5),
  ev('notify-email', 10, 60, 3),
  ev('notify-slack', 5, 30, 2),
  ev('notify-teams', 5, 30, 2),
  ev('notify-push', 10, 30, 3, 3),
  ev('events-rules', 1, 120, 5, 3),
  ev('events-sla', 10, 30, 3),
  ev('events-analytics', 100, 60, 2, 5, 10),
  ev('events-sync', 5, 120, 2),
  ev('events-index', 25, 60, 2, 5, 10),
  ev('events-rollups', 25, 60, 2, 5, 10),
  ev('events-views', 25, 120, 1, 5, 10),
  ev('events-publish', 5, 120, 2, 3),
  ev('events-config', 10, 30, 2),
  { name: 'events-audit-siem', kind: 'event', batch: 10, visibilityS: 60, maxReceive: 5, fifo: true, batchWindowS: 0, requires: 'siemSink' },
  job('jobs-import'),
  job('jobs-export'),
  job('jobs-reports'),
  job('jobs-bulk'),
  job('jobs-translate'),
  job('jobs-index'),
  job('jobs-maintenance'),
];

export const queuesFor = (opts: { siemSink?: boolean } = {}): QueueSpec[] =>
  QUEUES.filter((q) => q.requires !== 'siemSink' || opts.siemSink === true);
