import { App, Duration, Stack } from 'aws-cdk-lib';
import { Match, Template } from 'aws-cdk-lib/assertions';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import { PartitionTickSchedule, PartitionTickScheduleProps } from '../lib/constructs/partition-tick-schedule';

function build(extra: Partial<PartitionTickScheduleProps> = {}) {
  const stack = new Stack(new App(), 'S');
  const fn = new lambda.Function(stack, 'Stub', {
    runtime: lambda.Runtime.NODEJS_22_X,
    handler: 'index.handler',
    code: lambda.Code.fromInline('exports.handler = async () => ({});'),
  });
  new PartitionTickSchedule(stack, 'Tick', { config: { name: 'dev' }, migrateFunction: fn, ...extra });
  return Template.fromStack(stack);
}

const one = (t: Template, type: string, skip = '') => Object.values(t.findResources(type)).filter((r: any) => !skip || !JSON.stringify(r).includes(skip))[0] as any;
const idOf = (t: Template, type: string) => Object.keys(t.findResources(type))[0];
const arn = (id: string) => ({ 'Fn::GetAtt': [id, 'Arn'] });

describe('PartitionTickSchedule', () => {
  const t = build();

  it('runs daily at 03:15 UTC with no flexible window', () => {
    t.hasResourceProperties('AWS::Scheduler::Schedule', {
      Name: 'dq-dev-partition-tick',
      ScheduleExpression: 'cron(15 3 * * ? *)',
      FlexibleTimeWindow: { Mode: 'OFF' },
      State: 'ENABLED',
    });
  });

  it('applies the given tags to the queue and the role', () => {
    const t = build({ tags: { 'dq:app': 'draqen', 'dq:env': 'dev' } });
    const want = Match.arrayWith([{ Key: 'dq:app', Value: 'draqen' }, { Key: 'dq:env', Value: 'dev' }]);
    t.hasResourceProperties('AWS::SQS::Queue', { Tags: want });
    t.hasResourceProperties('AWS::IAM::Role', { Tags: want, AssumeRolePolicyDocument: Match.anyValue() });
  });

  it('the role trust is limited to this account and the default schedule group', () => {
    const t = build();
    t.hasResourceProperties('AWS::IAM::Role', {
      RoleName: 'dq-dev-partition-tick-role',
      AssumeRolePolicyDocument: { Statement: [Match.objectLike({ Condition: { StringEquals: Match.objectLike({ 'aws:SourceAccount': Match.anyValue(), 'aws:SourceArn': Match.anyValue() }) } })] },
    });
  });

  it('is configurable', () => {
    build({ hourUtc: 4, minuteUtc: 5 }).hasResourceProperties('AWS::Scheduler::Schedule', { ScheduleExpression: 'cron(5 4 * * ? *)' });
    expect(() => build({ hourUtc: 24 })).toThrow(/hourUtc/);
    expect(() => build({ minuteUtc: -1 })).toThrow(/minuteUtc/);
  });

  it('targets the function with the exact TickEvent payload', () => {
    const s = one(t, 'AWS::Scheduler::Schedule').Properties.Target;
    expect(s.Arn).toEqual(arn(idOf(t, 'AWS::Lambda::Function')));
    expect(s.Input).toBe('{"tick":"tick-partitions-create","due":"<aws.scheduler.scheduled-time>"}');
  });

  it('retries a few times for a bounded age and dead-letters failures', () => {
    const s = one(t, 'AWS::Scheduler::Schedule').Properties.Target;
    expect(s.RetryPolicy).toEqual({ MaximumEventAgeInSeconds: 7200, MaximumRetryAttempts: 3 });
    expect(s.DeadLetterConfig.Arn).toEqual(arn(idOf(t, 'AWS::SQS::Queue')));
    t.hasResourceProperties('AWS::SQS::Queue', { QueueName: 'dq-dev-partition-tick-dlq', SqsManagedSseEnabled: true, MessageRetentionPeriod: 1209600 });
  });

  it('retry settings are configurable', () => {
    const s = one(build({ retryAttempts: 5, maxEventAge: Duration.hours(1) }), 'AWS::Scheduler::Schedule').Properties.Target;
    expect(s.RetryPolicy).toEqual({ MaximumEventAgeInSeconds: 3600, MaximumRetryAttempts: 5 });
  });

  it('role trusts only the scheduler and may only invoke the function and send to the DLQ, no wildcard resource', () => {
    const role = one(t, 'AWS::IAM::Role', 'lambda.amazonaws.com');
    expect(JSON.stringify(role.Properties.AssumeRolePolicyDocument)).toContain('scheduler.amazonaws.com');
    const policies = Object.values(t.findResources('AWS::IAM::Policy')) as any[];
    const stmts = policies.flatMap((p) => p.Properties.PolicyDocument.Statement);
    const byAction = (a: string) => stmts.filter((x) => [].concat(x.Action).includes(a as never));
    expect(stmts.flatMap((x) => [].concat(x.Action)).sort()).toEqual(['lambda:InvokeFunction', 'sqs:SendMessage']);
    const invoke = byAction('lambda:InvokeFunction');
    expect(invoke).toHaveLength(1);
    expect(invoke[0].Resource).toEqual([arn(idOf(t, 'AWS::Lambda::Function')), { 'Fn::Join': ['', [arn(idOf(t, 'AWS::Lambda::Function')), ':*']] }]);
    expect(JSON.stringify(stmts)).not.toContain('"Resource":"*"');
    expect(byAction('sqs:SendMessage')[0].Resource).toEqual(arn(idOf(t, 'AWS::SQS::Queue')));
  });
});
