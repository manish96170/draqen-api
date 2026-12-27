import * as fs from 'fs';
import * as path from 'path';
import * as os from 'os';
import { App } from 'aws-cdk-lib';
import { Match, Template } from 'aws-cdk-lib/assertions';
import { buildStacks } from '../lib/app';
import { parseConfig } from '../lib/config/schema';
import { stackNames } from '../lib/shared/naming';
import { LOGIN_ROLES, migrateAssetDir } from '../lib/stacks/migrate-stack';

const FAKE = '000000000000';
const OPT = { allowPlaceholderAsset: true };
const base = { name: 'dev', stage: 'dev', primaryRegion: 'us-west-2', accountId: FAKE, dbAccess: 'rds', natAmi: 'ami-0123456789abcdef0', alarmEmails: ['ops@example.com'], tags: { owner: 'draqen' } };
const cfg = (extra: Record<string, unknown> = {}) => parseConfig({ ...base, ...extra }, 't');

function synth(extra: Record<string, unknown> = {}): Record<string, Template> {
  const app = new App({ context: { 'aws:cdk:version-reporting': false } });
  const out: Record<string, Template> = {};
  for (const s of buildStacks(app, cfg(extra), OPT)) out[s.stackName] = Template.fromStack(s);
  return out;
}
const flat = (v: unknown): string => JSON.stringify(v);
// The CDK auto-delete provider of dev buckets is a Lambda function too: it is not the function under test.
const own = (t: Template, type: string): any[] =>
  Object.entries(t.findResources(type)).filter(([id]) => !id.startsWith('CustomS3AutoDelete')).map(([, r]) => r);
const one = (t: Template, type: string): any => own(t, type)[0];
const list = (v: unknown): any[] => ([] as any[]).concat(v as any);
// The statements of the policies attached to one role (a name fragment of its logical id), or of every policy.
const statements = (t: Template, role = ''): any[] =>
  Object.values(t.findResources('AWS::IAM::Policy'))
    .filter((p: any) => !role || flat(p.Properties.Roles).includes(role))
    .flatMap((p: any) => list(p.Properties.PolicyDocument.Statement));

describe('migrate function', () => {
  const t = synth()['dq-dev-migrate'];

  it('is arm64 on provided.al2023 with 1024 MB, 900 s and reserved concurrency 1', () => {
    t.hasResourceProperties('AWS::Lambda::Function', {
      FunctionName: 'dq-dev-migrate',
      Runtime: 'provided.al2023',
      Architectures: ['arm64'],
      Handler: 'bootstrap',
      MemorySize: 1024,
      Timeout: 900,
      ReservedConcurrentExecutions: 1,
    });
  });

  it('runs the migrate profile and reads its DSNs by SSM name, never a value', () => {
    const env = one(t, 'AWS::Lambda::Function').Properties.Environment.Variables;
    expect(env).toMatchObject({ DB_PROFILE: 'migrate', DB_MIGRATE_DSN_SSM: '/draqen/dev/db/dsn-direct', DB_BOOTSTRAP_DSN_SSM: '/draqen/dev/db/dsn-bootstrap', STAGE: 'dev' });
    expect(Object.keys(env).filter((k) => k === 'DB_MIGRATE_DSN' || k === 'DB_BOOTSTRAP_DSN' || k.startsWith('PG'))).toEqual([]);
    const refs = String(env.DRAQEN_ROLE_SECRET_REFS).split(',');
    expect(refs).toHaveLength(LOGIN_ROLES.length);
    for (const r of refs) expect(r).toMatch(/^draqen_[a-z]+=ssm:\/draqen\/dev\/db\/role\/draqen_[a-z]+$/);
  });

  it('sits in the private-egress subnets behind the app security group (which may reach the database on 5432)', () => {
    const f = one(t, 'AWS::Lambda::Function').Properties.VpcConfig;
    expect(f.SubnetIds).toHaveLength(2);
    expect(flat(f.SecurityGroupIds)).toContain('app');
  });

  it('the app security group is the one the network stack allows to the db group on 5432', () => {
    const net = synth()['dq-dev-network'];
    net.hasResourceProperties('AWS::EC2::SecurityGroupEgress', { IpProtocol: 'tcp', FromPort: 5432, ToPort: 5432 });
  });

  it('its role has the lambda boundary, the logs, the ENI actions and exactly the named parameters, with no wildcard resource except the ENI actions', () => {
    t.hasResourceProperties('AWS::IAM::Role', { RoleName: 'dq-dev-migrate-role', PermissionsBoundary: Match.anyValue() });
    const st = statements(t, 'MigrateRole');
    const ssm = st.find((s) => s.Sid === 'ReadMigrateSecrets');
    const arns: string[] = list(ssm.Resource).map((r: unknown) => flat(r));
    expect(arns).toHaveLength(2 + LOGIN_ROLES.length);
    for (const a of arns) expect(a).not.toContain('*');
    expect(flat(arns)).toContain('draqen/dev/db/dsn-direct');
    expect(flat(arns)).toContain('draqen/dev/db/dsn-bootstrap');
    for (const s of st) {
      const resources: unknown[] = list(s.Resource);
      if (s.Sid === 'ManageOwnEni') continue;
      for (const r of resources) expect(flat(r)).not.toBe('"*"');
    }
    const actions = st.flatMap((s) => list(s.Action));
    expect(actions.filter((a: string) => a.endsWith('*'))).toEqual([]);
    expect(actions).not.toContain('secretsmanager:GetSecretValue');
    expect(actions).not.toContain('lambda:InvokeFunction');
  });

  it('with the default aws-managed keys there is no kms statement; with a CMK it decrypts the app key only', () => {
    expect(statements(t, 'MigrateRole').some((s) => list(s.Action).some((a: string) => a.startsWith('kms:')))).toBe(false);
    const prod = synth({ name: 'prod', stage: 'prod' })['dq-prod-migrate'];
    const kmsStatement = statements(prod, 'MigrateRole').find((s) => s.Sid === 'DecryptSecrets');
    expect(kmsStatement.Action).toBe('kms:Decrypt');
    expect(flat(kmsStatement.Resource)).toContain('GetAtt');
  });

  it('writes to its own log group only, kept one month', () => {
    t.hasResourceProperties('AWS::Logs::LogGroup', { LogGroupName: '/aws/lambda/dq-dev-migrate', RetentionInDays: 30 });
    const logsStatement = statements(t, 'MigrateRole').find((s) => s.Sid === 'WriteOwnLogs');
    expect(list(logsStatement.Action).sort()).toEqual(['logs:CreateLogStream', 'logs:PutLogEvents']);
  });

  it('uses the placeholder asset when no artifact is given', () => {
    const placeholder = path.join(__dirname, '..', 'assets', 'migrate-placeholder', 'bootstrap');
    expect(fs.existsSync(placeholder)).toBe(true);
    expect(fs.statSync(placeholder).mode & 0o111).not.toBe(0);
  });

  it('carries the standard tags and no em dash', () => {
    const f = one(t, 'AWS::Lambda::Function');
    expect(f.Properties.Tags).toEqual(expect.arrayContaining([expect.objectContaining({ Key: 'dq:env', Value: 'dev' })]));
    expect(flat(t.toJSON())).not.toContain('\u2014');
  });
});

describe('partition tick wiring', () => {
  const t = synth()['dq-dev-migrate'];

  it('schedules the tick daily at 03:15 UTC against this function', () => {
    t.hasResourceProperties('AWS::Scheduler::Schedule', { Name: 'dq-dev-partition-tick', ScheduleExpression: 'cron(15 3 * * ? *)' });
    const sched = one(t, 'AWS::Scheduler::Schedule');
    expect(flat(sched.Properties.Target.Arn)).toContain('GetAtt');
    expect(sched.Properties.Target.Input).toContain('tick-partitions-create');
    expect(sched.Properties.Target.Input).toContain('<aws.scheduler.scheduled-time>');
  });

  it('the scheduler role may invoke only this function', () => {
    const inv = statements(t, 'SchedulerRole').filter((s) => list(s.Action).includes('lambda:InvokeFunction'));
    expect(inv).toHaveLength(1);
    expect(flat(inv[0].Resource)).toContain('Function');
    expect(flat(inv[0].Resource)).not.toContain('"*"');
  });

  it('alarms on the dead-letter queue depth and notifies the alarm topic', () => {
    t.hasResourceProperties('AWS::CloudWatch::Alarm', {
      AlarmName: 'dq-dev-partition-tick-dlq-depth',
      MetricName: 'ApproximateNumberOfMessagesVisible',
      Namespace: 'AWS/SQS',
      Threshold: 1,
      ComparisonOperator: 'GreaterThanOrEqualToThreshold',
      TreatMissingData: 'notBreaching',
    });
    const alarm = one(t, 'AWS::CloudWatch::Alarm');
    expect(alarm.Properties.AlarmActions).toHaveLength(1);
    expect(flat(alarm.Properties.AlarmActions)).toContain('dq-dev-security:ExportsOutputRefAlarmTopic');
  });
});

describe('where the migrate stack exists', () => {
  it('rds and rds-proxy (split): a stack after data; neon: none', () => {
    expect(stackNames(cfg())).toContain('dq-dev-migrate');
    expect(stackNames(cfg({ dbAccess: 'rds-proxy' }))).toContain('dq-dev-migrate');
    expect(stackNames(cfg({ dbAccess: 'neon' }))).not.toContain('dq-dev-migrate');
    const order = stackNames(cfg());
    expect(order.indexOf('dq-dev-data')).toBeLessThan(order.indexOf('dq-dev-migrate'));
  });

  it('neon synthesizes no migrate function and no schedule', () => {
    const all = synth({ dbAccess: 'neon' });
    for (const t of Object.values(all)) {
      expect(own(t, 'AWS::Lambda::Function')).toHaveLength(0);
    }
    expect(Object.keys(all)).not.toContain('dq-dev-migrate');
    expect(Object.values(all).some((t) => own(t, 'AWS::Lambda::Function').length > 0)).toBe(false);
  });

  it('single layout: the function lives in dq-<env>-all', () => {
    const t = synth({ stackLayout: 'single' })['dq-dev-all'];
    t.hasResourceProperties('AWS::Lambda::Function', { FunctionName: 'dq-dev-migrate', ReservedConcurrentExecutions: 1 });
    t.hasResourceProperties('AWS::Scheduler::Schedule', { Name: 'dq-dev-partition-tick' });
  });

  it('the single layout and the split layout name the same parameters', () => {
    const a = one(synth()['dq-dev-migrate'], 'AWS::Lambda::Function').Properties.Environment.Variables;
    const b = one(synth({ stackLayout: 'single' })['dq-dev-all'], 'AWS::Lambda::Function').Properties.Environment.Variables;
    expect(b).toEqual(a);
  });
});

describe('role list', () => {
  it('equals the login roles of the Go roles bootstrap', () => {
    const src = fs.readFileSync(path.join(__dirname, '..', '..', '..', 'internal', 'platform', 'migrate', 'roles.go'), 'utf8');
    const m = /var LoginRoles = \[\]string\{([^}]*)\}/.exec(src);
    expect(m).not.toBeNull();
    const go = [...(m as RegExpExecArray)[1].matchAll(/"([a-z_]+)"/g)].map((x) => x[1]);
    expect([...LOGIN_ROLES]).toEqual(go);
  });
});

describe('the code asset guard', () => {
  const build = (extra: Record<string, unknown> = {}, opts = {}) => buildStacks(new App(), cfg(extra), opts);
  const fixture = (withBinary: boolean, mode = 0o755, deps: { migrations?: boolean; sql?: boolean } = { migrations: true, sql: true }): string => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dq-migrate-asset-'));
    if (withBinary) fs.writeFileSync(path.join(dir, 'bootstrap'), '#!/bin/sh\n', { mode });
    if (withBinary) fs.chmodSync(path.join(dir, 'bootstrap'), mode);
    if (deps.migrations) fs.mkdirSync(path.join(dir, 'db', 'migrations'), { recursive: true }), fs.writeFileSync(path.join(dir, 'db', 'migrations', 'modules.yaml'), 'modules: []\n');
    if (deps.sql) fs.mkdirSync(path.join(dir, 'deploy', 'sql'), { recursive: true }), fs.writeFileSync(path.join(dir, 'deploy', 'sql', 'draqen_roles.sql'), '-- roles\n');
    return dir;
  };
  const withDir = (dir: string) => build({ migrateAssetDir: path.basename(dir) }, { assetRoot: path.dirname(dir) });

  it('fails when bootstrap is not executable', () => {
    expect(() => withDir(fixture(true, 0o644))).toThrow(/not executable.*chmod \+x/);
  });

  it('fails without db/migrations/modules.yaml or without deploy/sql/draqen_roles.sql', () => {
    expect(() => withDir(fixture(true, 0o755, { sql: true }))).toThrow(/db\/migrations\/modules\.yaml/);
    expect(() => withDir(fixture(true, 0o755, { migrations: true }))).toThrow(/deploy\/sql\/draqen_roles\.sql/);
  });

  it('the opt-in is not applied to a configured directory: its checks still run', () => {
    const d = fixture(true, 0o644);
    expect(() => buildStacks(new App(), cfg({ migrateAssetDir: path.basename(d) }), { assetRoot: path.dirname(d), allowPlaceholderAsset: true })).toThrow(/not executable/);
  });

  it('fails synth for an rds layout without an asset directory, naming the key and the variable', () => {
    expect(() => build()).toThrow(/migrateAssetDir.*DRAQEN_MIGRATE_ASSET_DIR/s);
    expect(() => build({ dbAccess: 'rds-proxy' })).toThrow(/migrateAssetDir/);
    expect(() => build({ stackLayout: 'single' })).toThrow(/migrateAssetDir/);
  });

  it('passes with the explicit test-only opt-in', () => {
    expect(() => build({}, { allowPlaceholderAsset: true })).not.toThrow();
  });

  it('passes with a directory that holds a bootstrap file', () => {
    expect(() => withDir(fixture(true))).not.toThrow();
  });

  it('fails when the directory is missing or holds no bootstrap, even with the opt-in', () => {
    const empty = fixture(false);
    expect(() => build({ migrateAssetDir: path.basename(empty) }, { assetRoot: path.dirname(empty) })).toThrow(/does not hold a bootstrap/);
    expect(() => build({ migrateAssetDir: 'no/such/dir' }, { allowPlaceholderAsset: true })).toThrow(/does not hold a bootstrap/);
  });

  it('neon needs none', () => {
    expect(() => build({ dbAccess: 'neon' })).not.toThrow();
  });

  it('migrateAssetDir helper: placeholder only on opt-in', () => {
    expect(() => migrateAssetDir({ name: 'dev' })).toThrow();
    expect(migrateAssetDir({ name: 'dev' }, true)).toContain('migrate-placeholder');
  });

  it('the key is validated: relative, no .., not empty', () => {
    for (const bad of ['', '/abs/path', '../x', 'a/../b', 'a b']) expect(() => cfg({ migrateAssetDir: bad })).toThrow();
    expect(cfg({ migrateAssetDir: 'bin/migrate' }).migrateAssetDir).toBe('bin/migrate');
  });

  it('DRAQEN_MIGRATE_ASSET_DIR fills the key when the entry has none', () => {
    const { parseEnvironments } = jest.requireActual('../lib/config/environments');
    const f = { default: 'dev', environments: { dev: { stage: 'dev', dbAccess: 'rds', natAmi: 'ami-0123456789abcdef0' }, b: { stage: 'dev', dbAccess: 'rds', natAmi: 'ami-0123456789abcdef0', migrateAssetDir: 'x/y' } } };
    const m = parseEnvironments(f, { primaryRegion: 'us-west-2' }, { DRAQEN_MIGRATE_ASSET_DIR: 'bin/migrate' }, 't');
    expect(m.configs.map((c: any) => c.migrateAssetDir)).toEqual(['bin/migrate', 'x/y']);
  });
});
