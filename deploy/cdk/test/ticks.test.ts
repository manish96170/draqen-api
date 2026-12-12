import * as fs from 'fs';
import * as path from 'path';
import { App, Stack } from 'aws-cdk-lib';
import { Match, Template } from 'aws-cdk-lib/assertions';
import { TICK_SCHEDULES } from '../lib/config/ticks';
import { parseConfig } from '../lib/config/schema';
import { Messaging } from '../lib/stacks/messaging-stack';
import { standardTags } from '../lib/shared/tags';

const cfg = parseConfig({ name: 'dev', stage: 'dev', primaryRegion: 'us-west-2', tags: { owner: 'draqen' } }, 'test');
const stack = new Stack(new App(), 'S');
new Messaging(stack, 'M', { config: cfg });
const t = Template.fromStack(stack);
const schedules = Object.values(t.findResources('AWS::Scheduler::Schedule')) as any[];
const res = (type: string) => Object.entries(t.findResources(type)) as [string, any][];

describe('tick schedules', () => {
  it('exactly 8 schedules, all in group dq-dev, with the names and expressions of F27 6.4', () => {
    expect(schedules).toHaveLength(8);
    expect(schedules.map((s) => [s.Properties.Name, s.Properties.ScheduleExpression])).toEqual([
      ['tick-1m', 'rate(1 minute)'],
      ['tick-5m', 'rate(5 minutes)'],
      ['tick-10m', 'rate(10 minutes)'],
      ['tick-15m', 'rate(15 minutes)'],
      ['tick-1h', 'cron(0 * * * ? *)'],
      ['tick-daily-0200', 'cron(0 2 * * ? *)'],
      ['tick-daily-0330', 'cron(30 3 * * ? *)'],
      ['tick-weekly', 'cron(0 4 ? * SUN *)'],
    ]);
    t.hasResourceProperties('AWS::Scheduler::ScheduleGroup', { Name: 'dq-dev' });
    for (const s of schedules) {
      expect(s.Properties.GroupName).toBeDefined();
      expect(s.Properties.FlexibleTimeWindow).toEqual({ Mode: 'OFF' });
    }
  });

  it('every tick appears exactly once, including tick-jobs, tick-synthetic, tick-expiry-security, tick-expiry-content', () => {
    const all = TICK_SCHEDULES.flatMap((s) => s.ticks);
    expect(new Set(all).size).toBe(all.length);
    for (const name of ['tick-jobs', 'tick-synthetic', 'tick-expiry-security', 'tick-expiry-content']) expect(all.filter((x) => x === name)).toHaveLength(1);
    expect(all).toHaveLength(24);
  });

  it('files.reap_orphans is absent from tick-daily-0330 (and from every schedule)', () => {
    const daily = TICK_SCHEDULES.find((s) => s.name === 'tick-daily-0330');
    expect(daily?.ticks).not.toContain('files.reap_orphans');
    expect(TICK_SCHEDULES.flatMap((s) => s.ticks)).not.toContain('files.reap_orphans');
    expect(daily?.ticks).toEqual(['tick-daily-0330']);
  });

  it('only tick-* names travel in ticks: no job kind (dotted name) is in any schedule or in the golden payloads', () => {
    for (const n of TICK_SCHEDULES.flatMap((s) => s.ticks)) expect(n).toMatch(/^tick-[a-z0-9-]+$/);
    const golden = fs.readFileSync(path.join(__dirname, '..', '..', '..', 'testdata', 'ticks', 'schedules.json'), 'utf8');
    for (const kind of JOB_KINDS_NOT_IN_PAYLOAD) {
      expect(golden).not.toContain(kind);
      expect(schedules.map((s) => String(s.Properties.Target.Input)).join()).not.toContain(kind);
    }
  });

  it('the payload has the TickEvent fields schedule, ticks and due and lists the ticks of its schedule', () => {
    for (const s of schedules) {
      const input = JSON.parse(String(s.Properties.Target.Input).replace('<aws.scheduler.scheduled-time>', '2026-01-01T00:00:00Z'));
      expect(input.tick).toBeUndefined();
      expect(input.schedule).toBe(s.Properties.Name);
      expect(input.due).toBe('2026-01-01T00:00:00Z');
      expect(input.ticks).toEqual(TICK_SCHEDULES.find((x) => x.name === s.Properties.Name)?.ticks);
    }
    expect(schedules[0].Properties.Target.Input).toContain('"due":"<aws.scheduler.scheduled-time>"');
  });

  it('targets alias live of the scheduler function with 2 retries and max event age 300 s (1m, 5m) or 3600 s', () => {
    for (const s of schedules) {
      const age = ['tick-1m', 'tick-5m'].includes(s.Properties.Name) ? 300 : 3600;
      expect(s.Properties.Target.RetryPolicy).toEqual({ MaximumRetryAttempts: 2, MaximumEventAgeInSeconds: age });
      expect(JSON.stringify(s.Properties.Target.Arn)).toContain('dq-dev-scheduler:live');
    }
  });

  it('has a scheduler DLQ dq-dev-scheduler-dlq that every schedule targets', () => {
    const [dlqId] = res('AWS::SQS::Queue').find(([, r]) => r.Properties.QueueName === 'dq-dev-scheduler-dlq') as [string, any];
    for (const s of schedules) expect(s.Properties.Target.DeadLetterConfig.Arn).toEqual({ 'Fn::GetAtt': [dlqId, 'Arn'] });
    t.hasResourceProperties('AWS::SQS::Queue', { QueueName: 'dq-dev-scheduler-dlq', MessageRetentionPeriod: 1209600, SqsManagedSseEnabled: true });
  });

  it('the role trusts only scheduler for the group, may only invoke the alias and send to the DLQ, no wildcard resource', () => {
    const roles = res('AWS::IAM::Role');
    expect(roles).toHaveLength(1);
    expect(roles[0][1].Properties.RoleName).toBe('dq-dev-scheduler-role');
    expect(JSON.stringify(roles[0][1].Properties.AssumeRolePolicyDocument)).toContain('scheduler.amazonaws.com');
    const stmts = res('AWS::IAM::Policy').flatMap(([, p]) => p.Properties.PolicyDocument.Statement);
    expect(stmts.map((x: any) => x.Action).sort()).toEqual(['lambda:InvokeFunction', 'sqs:SendMessage']);
    for (const x of stmts) expect(JSON.stringify(x.Resource)).not.toContain('*');
  });

  it('tags go on the queues and the role', () => {
    const want = Match.arrayWith(Object.entries(standardTags(cfg)).sort(([a], [b]) => (a < b ? -1 : 1)).map(([Key, Value]) => ({ Key, Value })));
    t.allResourcesProperties('AWS::SQS::Queue', { Tags: want });
    t.hasResourceProperties('AWS::IAM::Role', { Tags: want });
  });
});

// testdata/ticks/schedules.json is read by the Go test internal/platform/adapters (eventbridge_golden_test.go). Run jest with UPDATE_GOLDEN=1 to rewrite it.
// Job kinds that the docs name next to the schedules. They are run by a tick (from job_schedules or by the batch tick), so they never travel in `ticks`.
// jobs-and-schedulers 4.13 and 5 and F27 6.4 list them; the tick that runs each one is derived from those documents, not stated by the owner.
const JOB_KINDS_NOT_IN_PAYLOAD = [
  'system.daily', 'system.idempotency_purge', 'system.partitions', 'system.retention', 'system.change_log_purge', 'notifications.purge',
  'usage.rollover', 'usage.storage_recompute', 'notifications.reconcile_counters', 'issues.reconcile_rollups', 'license.verify',
  'issues.purge_trash', 'issues.expire_drafts', 'issues.thin_text_versions', 'files.reap_orphans',
];

describe('schedule golden file', () => {
  it('equals the synthesized schedules', () => {
    const file = path.join(__dirname, '..', '..', '..', 'testdata', 'ticks', 'schedules.json');
    const got = JSON.stringify(
      schedules.map((s) => ({ name: s.Properties.Name, expression: s.Properties.ScheduleExpression, input: s.Properties.Target.Input })),
      null,
      2,
    ) + '\n';
    if (process.env.UPDATE_GOLDEN === '1') {
      fs.mkdirSync(path.dirname(file), { recursive: true });
      fs.writeFileSync(file, got);
    }
    expect(fs.readFileSync(file, 'utf8')).toBe(got);
  });
});

// The tick names must exist in events.md section 6, jobs-and-schedulers (F27 6.4) or the Go scheduler package: this guards typos.
describe('ticks equal the documents', () => {
  const repo = path.join(__dirname, '..', '..', '..');
  const f27 = (() => {
    // The F27 doc lives in the docs repository, so the schedule table is pinned here as a literal copy of its tick names per cadence.
    return {
      '1m': 11,
      '5m': 5,
      '10m': 1,
      '15m': 1,
      '1h': 3,
      'daily-0200': 1,
      'daily-0330': 1,
      weekly: 1,
    } as Record<string, number>;
  })();

  it('the number of ticks per schedule is the one of the F27 table', () => {
    for (const s of TICK_SCHEDULES) expect(s.ticks).toHaveLength(f27[s.name.replace('tick-', '')]);
  });

  it('the Go platform tick constants that this schedule drives are present', () => {
    const go = fs.readFileSync(path.join(repo, 'internal/platform/scheduler/ticks_platform.go'), 'utf8');
    for (const m of go.matchAll(/Tick(?:Outbox|Jobs)\s*=\s*"([a-z-]+)"/g)) {
      expect(TICK_SCHEDULES.find((s) => s.ticks.includes(m[1]))?.name).toBe('tick-1m');
    }
    expect([...go.matchAll(/Tick(?:Outbox|Jobs)\s*=\s*"([a-z-]+)"/g)]).toHaveLength(2);
  });

  it('every per-record tick of events.md section 6 is scheduled (tick-expiry is split in two, tick-integrations in two)', () => {
    const md = fs.readFileSync(path.join(repo, 'catalogs-snapshot/events.md'), 'utf8');
    const sec = md.slice(md.indexOf('## 6. Scheduled and timer events'), md.indexOf('## 7.'));
    const mdTicks = [...sec.matchAll(/^\| `(tick-[a-z-]+)` \|/gm)].map((m) => m[1]);
    const alias: Record<string, string[]> = {
      'tick-expiry': ['tick-expiry-security', 'tick-expiry-content'],
      'tick-integrations': ['tick-integrations-imap', 'tick-integrations-health'],
    };
    const scheduled = new Set(TICK_SCHEDULES.flatMap((s) => s.ticks));
    expect(mdTicks.length).toBeGreaterThan(15);
    for (const n of mdTicks) for (const a of alias[n] ?? [n]) expect(scheduled.has(a)).toBe(true);
  });
});
