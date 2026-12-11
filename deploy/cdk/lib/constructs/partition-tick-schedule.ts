import { Duration, Stack, Tags } from 'aws-cdk-lib';
import * as iam from 'aws-cdk-lib/aws-iam';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import * as scheduler from 'aws-cdk-lib/aws-scheduler';
import * as targets from 'aws-cdk-lib/aws-scheduler-targets';
import * as sqs from 'aws-cdk-lib/aws-sqs';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';

export const PARTITION_TICK = 'tick-partitions-create';

export interface PartitionTickScheduleProps {
  readonly config: Pick<DraqenConfig, 'name'>;
  // The function of the migrate profile (DB_PROFILE=migrate), the one that serves the tick.
  readonly migrateFunction: lambda.IFunction;
  // UTC time of day, a quiet hour. Default 03:15.
  readonly hourUtc?: number;
  readonly minuteUtc?: number;
  readonly retryAttempts?: number;
  readonly maxEventAge?: Duration;
  // Standard tags (shared/tags.ts standardTags); applied to every taggable resource of the construct.
  readonly tags?: Record<string, string>;
}

// Daily EventBridge Scheduler schedule for the partition creator (docs/runbooks/partitions.md, "The scheduled owner job").
// The payload is adapters.TickEvent: {"tick": ..., "due": <scheduled time of the slot, RFC 3339>}.
export class PartitionTickSchedule extends Construct {
  public readonly schedule: scheduler.Schedule;
  public readonly deadLetterQueue: sqs.Queue;

  constructor(scope: Construct, id: string, props: PartitionTickScheduleProps) {
    super(scope, id);
    const hour = props.hourUtc ?? 3;
    const minute = props.minuteUtc ?? 15;
    if (!Number.isInteger(hour) || hour < 0 || hour > 23) throw new Error(`hourUtc must be an integer 0-23, got ${hour}`);
    if (!Number.isInteger(minute) || minute < 0 || minute > 59) throw new Error(`minuteUtc must be an integer 0-59, got ${minute}`);

    for (const [k, v] of Object.entries(props.tags ?? {})) Tags.of(this).add(k, v);

    this.deadLetterQueue = new sqs.Queue(this, 'DeadLetterQueue', {
      queueName: resourceName(props.config, 'partition-tick-dlq'),
      encryption: sqs.QueueEncryption.SQS_MANAGED,
      enforceSSL: true,
      retentionPeriod: Duration.days(14),
    });

    // The role lives in the construct (not the library's stack-level singleton) so it is tagged and named with the rest.
    const role = new iam.Role(this, 'SchedulerRole', {
      roleName: resourceName(props.config, 'partition-tick-role'),
      assumedBy: new iam.ServicePrincipal('scheduler.amazonaws.com', {
        conditions: {
          StringEquals: {
            'aws:SourceAccount': Stack.of(this).account,
            'aws:SourceArn': Stack.of(this).formatArn({ service: 'scheduler', resource: 'schedule-group', resourceName: 'default' }),
          },
        },
      }),
    });

    this.schedule = new scheduler.Schedule(this, 'Schedule', {
      scheduleName: resourceName(props.config, 'partition-tick'),
      description: 'Daily partition creator tick (tick-partitions-create) for the migrate profile function',
      schedule: scheduler.ScheduleExpression.cron({ minute: String(minute), hour: String(hour) }),
      timeWindow: scheduler.TimeWindow.off(),
      target: new targets.LambdaInvoke(props.migrateFunction, {
        input: scheduler.ScheduleTargetInput.fromObject({ tick: PARTITION_TICK, due: scheduler.ContextAttribute.scheduledTime }),
        role,
        retryAttempts: props.retryAttempts ?? 3,
        maxEventAge: props.maxEventAge ?? Duration.hours(2),
        deadLetterQueue: this.deadLetterQueue,
      }),
    });
  }
}
