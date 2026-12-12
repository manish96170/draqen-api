import { Duration, Stack, Tags } from 'aws-cdk-lib';
import * as iam from 'aws-cdk-lib/aws-iam';
import * as scheduler from 'aws-cdk-lib/aws-scheduler';
import * as sqs from 'aws-cdk-lib/aws-sqs';
import { Construct } from 'constructs';
import { SCHEDULER_RETRY_ATTEMPTS, TICK_SCHEDULES, TickSchedule } from '../config/ticks';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';

export interface TickSchedulesProps {
  readonly config: Pick<DraqenConfig, 'name'>;
  readonly group: scheduler.IScheduleGroup;
  readonly schedules?: readonly TickSchedule[];
  readonly tags?: Record<string, string>;
}

// The name of the alias the schedules invoke. The compute unit (F27-I13/I14) must create function dq-<env>-scheduler with alias live.
export const SCHEDULER_FUNCTION_PURPOSE = 'scheduler';
export const SCHEDULER_ALIAS = 'live';

// The eight tick schedules of F27 6.4 in group dq-<env>, all invoking alias live of the scheduler function with
// {"schedule": <schedule name>, "ticks": [...], "due": <slot time>} (adapters.TickEvent). The function is addressed by its conventional name, so this stack does not depend on the
// compute stack. One role (created here so it is tagged) may only invoke that alias and send to the scheduler DLQ dq-<env>-scheduler-dlq.
export class TickSchedules extends Construct {
  public readonly schedules: scheduler.Schedule[] = [];
  public readonly deadLetterQueue: sqs.Queue;
  public readonly role: iam.Role;

  constructor(scope: Construct, id: string, props: TickSchedulesProps) {
    super(scope, id);
    const stack = Stack.of(this);
    for (const [k, v] of Object.entries(props.tags ?? {})) Tags.of(this).add(k, v);

    this.deadLetterQueue = new sqs.Queue(this, 'Dlq', {
      queueName: resourceName(props.config, 'scheduler-dlq'),
      encryption: sqs.QueueEncryption.SQS_MANAGED,
      enforceSSL: true,
      retentionPeriod: Duration.days(14),
    });

    const aliasArn = stack.formatArn({
      service: 'lambda',
      resource: 'function',
      resourceName: `${resourceName(props.config, SCHEDULER_FUNCTION_PURPOSE)}:${SCHEDULER_ALIAS}`,
    });
    this.role = new iam.Role(this, 'Role', {
      roleName: resourceName(props.config, 'scheduler-role'),
      assumedBy: new iam.ServicePrincipal('scheduler.amazonaws.com', {
        conditions: {
          StringEquals: {
            'aws:SourceAccount': stack.account,
            'aws:SourceArn': stack.formatArn({ service: 'scheduler', resource: 'schedule-group', resourceName: props.group.scheduleGroupName }),
          },
        },
      }),
    });
    this.role.addToPolicy(new iam.PolicyStatement({ actions: ['lambda:InvokeFunction'], resources: [aliasArn] }));
    this.role.addToPolicy(new iam.PolicyStatement({ actions: ['sqs:SendMessage'], resources: [this.deadLetterQueue.queueArn] }));

    for (const s of props.schedules ?? TICK_SCHEDULES) {
      this.schedules.push(
        new scheduler.Schedule(this, `Schedule-${s.name}`, {
          scheduleName: s.name,
          scheduleGroup: props.group,
          description: `Tick schedule ${s.name} for the scheduler function, alias ${SCHEDULER_ALIAS}`,
          schedule: scheduler.ScheduleExpression.expression(s.expression),
          timeWindow: scheduler.TimeWindow.off(),
          target: {
            bind: () => ({
              arn: aliasArn,
              role: this.role,
              input: scheduler.ScheduleTargetInput.fromObject({ schedule: s.name, ticks: s.ticks, due: scheduler.ContextAttribute.scheduledTime }),
              retryPolicy: { maximumRetryAttempts: SCHEDULER_RETRY_ATTEMPTS, maximumEventAgeInSeconds: s.maxEventAgeS },
              deadLetterConfig: { arn: this.deadLetterQueue.queueArn },
            }),
          },
        }),
      );
    }
  }
}
