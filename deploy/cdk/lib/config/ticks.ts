// The eight EventBridge Scheduler schedules of F27 6.4 (group dq-<env>). Each lists the ticks the scheduler function runs for that cadence.
// A tick name appears in exactly one schedule. Only tick names travel in `ticks`: job kinds (system.daily, usage.rollover, ...) are dispatched by the
// physical tick from job_schedules or by the named batch tick, never listed here. A schedule with no other tick lists its own name
// (tick-10m, tick-daily-0330, tick-weekly). system.jobs_reaper is left out: it is for container mode only, which has no Scheduler.
export interface TickSchedule {
  readonly name: string;
  // EventBridge Scheduler expression, UTC.
  readonly expression: string;
  readonly ticks: readonly string[];
  // Target retry policy: 2 retries; event age 300 s for tick-1m and tick-5m, else 3600 s.
  readonly maxEventAgeS: number;
}

export const SCHEDULER_RETRY_ATTEMPTS = 2;

export const TICK_SCHEDULES: readonly TickSchedule[] = [
  {
    name: 'tick-1m',
    expression: 'rate(1 minute)',
    maxEventAgeS: 300,
    ticks: [
      'tick-outbox', 'tick-jobs', 'tick-sla', 'tick-rule-delays', 'tick-rule-schedules', 'tick-snooze', 'tick-expiry-security',
      'tick-expiry-content', 'tick-webhook-retries', 'tick-health', 'tick-integrations-imap',
    ],
  },
  {
    name: 'tick-5m',
    expression: 'rate(5 minutes)',
    maxEventAgeS: 300,
    ticks: ['tick-reports', 'tick-views', 'tick-sync', 'tick-integrations-health', 'tick-synthetic'],
  },
  { name: 'tick-10m', expression: 'rate(10 minutes)', maxEventAgeS: 3600, ticks: ['tick-10m'] },
  { name: 'tick-15m', expression: 'rate(15 minutes)', maxEventAgeS: 3600, ticks: ['tick-digest'] },
  { name: 'tick-1h', expression: 'cron(0 * * * ? *)', maxEventAgeS: 3600, ticks: ['tick-cycles', 'tick-audit-anchor', 'tick-daily'] },
  {
    name: 'tick-daily-0200',
    expression: 'cron(0 2 * * ? *)',
    maxEventAgeS: 3600,
    ticks: ['tick-retention'],
  },
  {
    name: 'tick-daily-0330',
    expression: 'cron(30 3 * * ? *)',
    maxEventAgeS: 3600,
    // The kinds of the 0330 batch do not travel in the payload; files.reap_orphans is hourly only (job_schedules slot :53).
    ticks: ['tick-daily-0330'],
  },
  { name: 'tick-weekly', expression: 'cron(0 4 ? * SUN *)', maxEventAgeS: 3600, ticks: ['tick-weekly'] },
];
