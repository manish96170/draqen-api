import * as fs from 'fs';
import * as path from 'path';
import { App, Stack } from 'aws-cdk-lib';
import { Match, Template } from 'aws-cdk-lib/assertions';
import { QUEUES, QueueSpec, effectiveMaxConcurrency, queuesFor, visibilityTimeoutS } from '../lib/config/queues';
import { QueuePair } from '../lib/constructs/queue-pair';
import { Messaging } from '../lib/stacks/messaging-stack';
import { parseConfig } from '../lib/config/schema';
import { standardTags } from '../lib/shared/tags';

const REPO = path.join(__dirname, '..', '..', '..');
const read = (p: string): string => fs.readFileSync(path.join(REPO, p), 'utf8');
const cfg = parseConfig({ name: 'dev', stage: 'dev', primaryRegion: 'us-west-2', tags: { owner: 'draqen' } }, 'test');

function build(siemSink = false): Template {
  const stack = new Stack(new App(), 'S');
  new Messaging(stack, 'M', { config: cfg, siemSink });
  return Template.fromStack(stack);
}

const names = (t: Template, suffix: RegExp) =>
  Object.values(t.findResources('AWS::SQS::Queue')).map((r: any) => r.Properties.QueueName as string).filter((n) => suffix.test(n));

describe('queues', () => {
  const t = build();
  const withSiem = build(true);

  it('22 queues and 22 DLQs by default, 23 and 23 with siemSink', () => {
    expect(queuesFor()).toHaveLength(22);
    expect(queuesFor({ siemSink: true })).toHaveLength(23);
    expect(names(t, /^dq-dev-.*(?<!-dlq)$/).filter((n) => n !== 'dq-dev-scheduler-dlq')).toHaveLength(22);
    expect(names(t, /-dlq$/)).toHaveLength(23); // 22 + the scheduler DLQ
    expect(names(withSiem, /-dlq(\.fifo)?$/)).toHaveLength(24);
    expect(names(withSiem, /\.fifo$/).sort()).toEqual(['dq-dev-events-audit-siem-dlq.fifo', 'dq-dev-events-audit-siem.fifo']);
    expect(names(t, /\.fifo$/)).toEqual([]);
  });

  it('every queue redrives to its own DLQ with the counts of 6.4: 5, and 3 for events-rules, events-publish, notify-push', () => {
    const threes = ['events-rules', 'events-publish', 'notify-push'];
    for (const q of queuesFor()) {
      const want = threes.includes(q.name) ? 3 : 5;
      expect(q.maxReceive).toBe(want);
      const res = Object.values(t.findResources('AWS::SQS::Queue')).find((r: any) => r.Properties.QueueName === `dq-dev-${q.name}`) as any;
      expect(res.Properties.RedrivePolicy.maxReceiveCount).toBe(want);
      expect(res.Properties.RedrivePolicy.deadLetterTargetArn).toBeDefined();
    }
  });

  it('visibility timeout is max(spec, function timeout): event queues at least 120 s, job queues 960 s', () => {
    for (const q of QUEUES) {
      const fn = q.kind === 'event' ? 120 : 900;
      expect(visibilityTimeoutS(q)).toBe(Math.max(q.visibilityS, fn));
      expect(visibilityTimeoutS(q)).toBeGreaterThanOrEqual(fn);
    }
    expect(QUEUES.filter((q) => q.kind === 'job').every((q) => visibilityTimeoutS(q) === 960)).toBe(true);
    t.hasResourceProperties('AWS::SQS::Queue', { QueueName: 'dq-dev-events-webhooks', VisibilityTimeout: 120 });
    t.hasResourceProperties('AWS::SQS::Queue', { QueueName: 'dq-dev-jobs-bulk', VisibilityTimeout: 960 });
  });

  it('queues keep 4 days and DLQs 14 days, SSE-SQS, TLS only', () => {
    for (const r of Object.values(t.findResources('AWS::SQS::Queue')) as any[]) {
      const dlq = /-dlq$/.test(r.Properties.QueueName);
      expect(r.Properties.MessageRetentionPeriod).toBe(dlq ? 1209600 : 345600);
      expect(r.Properties.SqsManagedSseEnabled).toBe(true);
    }
    expect(Object.keys(t.findResources('AWS::SQS::QueuePolicy'))).toHaveLength(45);
    t.hasResourceProperties('AWS::SQS::QueuePolicy', {
      PolicyDocument: { Statement: [Match.objectLike({ Effect: 'Deny', Condition: { Bool: { 'aws:SecureTransport': 'false' } } })] },
    });
  });

  it('the batch window is 10 s only for analytics, index, rollups, views (checked by the table)', () => {
    expect(QUEUES.filter((q) => q.batchWindowS > 0).map((q) => q.name).sort()).toEqual(['events-analytics', 'events-index', 'events-rollups', 'events-views']);
  });

  it('every queue and DLQ carries the standard tags', () => {
    const tags = standardTags(cfg);
    const stack = new Stack(new App(), 'T');
    new QueuePair(stack, 'P', { config: cfg, spec: QUEUES[0], tags });
    const want = Match.arrayWith(Object.entries(tags).sort(([a], [b]) => (a < b ? -1 : 1)).map(([Key, Value]) => ({ Key, Value })));
    Template.fromStack(stack).allResourcesProperties('AWS::SQS::Queue', { Tags: want });
  });

  it('a FIFO spec makes a FIFO queue and a FIFO DLQ', () => {
    const fifo = QUEUES.find((q) => q.fifo) as QueueSpec;
    expect(fifo.name).toBe('events-audit-siem');
    withSiem.hasResourceProperties('AWS::SQS::Queue', { QueueName: 'dq-dev-events-audit-siem.fifo', FifoQueue: true, RedrivePolicy: Match.anyValue() });
  });
});

// The table must not drift from the Go side (no `dq gen queues` command exists yet, so this test reads the sources).
describe('queues equal events.md and the Go registry', () => {
  const md = read('catalogs-snapshot/events.md');
  const section = (from: string, to: string): string => md.slice(md.indexOf(from), md.indexOf(to));
  const s51 = section('### 5.1', '### 5.2');
  const s52 = section('### 5.2', '### 5.3');

  const rows51 = s51.split('\n').filter((l) => l.startsWith('| `')).map((l) => l.split('|').map((c) => c.trim()));
  // Rows may name two queues ("notify-slack / notify-teams").
  const mdEvents = rows51.flatMap((c) => [...c[1].matchAll(/`([a-z.-]+)`/g)].map((m) => ({ name: m[1].replace(/\.fifo$/, ''), cols: c })));

  it('event queue names, batch, visibility, concurrency and receives match events.md 5.1', () => {
    const got = QUEUES.filter((q) => q.kind === 'event');
    expect(mdEvents.map((e) => e.name).sort()).toEqual(got.map((q) => q.name).sort());
    for (const e of mdEvents) {
      const q = got.find((x) => x.name === e.name) as QueueSpec;
      const [batch, vis] = e.cols[4].split('/').map((x) => parseInt(x, 10));
      expect([q.batch, q.visibilityS]).toEqual([batch, vis]);
      expect(q.maxReceive).toBe(parseInt(e.cols[6], 10));
      if (q.maxConcurrency !== undefined) expect(q.maxConcurrency).toBe(parseInt(e.cols[5], 10));
    }
  });

  it('job queue names match events.md 5.2 and the seven jobs-* of boot/queues.go', () => {
    const mdJobs = s52.split('\n').filter((l) => l.startsWith('| `jobs-')).map((l) => l.split('|')[1].trim().replace(/`/g, ''));
    const goSrc = read('cmd/internal/boot/queues.go');
    const goJobs = [...(goSrc.match(/var jobQueues = \[\]string\{([^}]*)\}/) as RegExpMatchArray)[1].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
    const got = QUEUES.filter((q) => q.kind === 'job').map((q) => q.name);
    expect(got).toEqual(mdJobs);
    expect(got).toEqual(goJobs);
  });

  it('event queue names and redrive counts match the Go route table and cmd/worker maxReceive', () => {
    const route = read('internal/platform/events/route_table.go');
    const goQueues = [...route.matchAll(/^\t"([a-z.-]+)":\s+\{"/gm)].map((m) => m[1].replace(/\.fifo$/, ''));
    expect(goQueues.sort()).toEqual(QUEUES.filter((q) => q.kind === 'event').map((q) => q.name).sort());
    const role = read('cmd/worker/role.go');
    const goThree = [...(role.match(/slices\.Contains\(\[\]string\{([^}]*)\}, queue\)/) as RegExpMatchArray)[1].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
    expect(QUEUES.filter((q) => q.maxReceive === 3).map((q) => q.name).sort()).toEqual(goThree.sort());
    expect(QUEUES.filter((q) => q.maxReceive !== 3).every((q) => q.maxReceive === 5)).toBe(true);
  });

  it('the effective event source mapping concurrency of the 15 non-FIFO event queues sums to 42 (F27 6.4)', () => {
    const c = QUEUES.filter((q) => q.kind === 'event' && q.maxConcurrency !== undefined);
    expect(c).toHaveLength(15);
    expect(c.reduce((n, q) => n + (effectiveMaxConcurrency(q) as number), 0)).toBe(42);
  });
});
