import { Stack, StackProps } from 'aws-cdk-lib';
import * as sqs from 'aws-cdk-lib/aws-sqs';
import { Construct } from 'constructs';
import { queuesFor } from '../config/queues';
import { DraqenConfig } from '../config/schema';
import { QueuePair } from '../constructs/queue-pair';
import { SchedulerGroup } from '../constructs/scheduler-group';
import { TickSchedules } from '../constructs/tick-schedules';
import { standardTags } from '../shared/tags';

export interface MessagingProps {
  readonly config: DraqenConfig;
  // The instance setting siemSink (F27 4.2): adds the FIFO queue events-audit-siem.fifo (23 queues). Default false.
  readonly siemSink?: boolean;
}

// The contents of the messaging stack (F27 6.4), as a construct so the single stack layout can hold it too. Queues use SSE-SQS (no KMS key), so the
// stack needs nothing from the security stack.
export class Messaging extends Construct {
  public readonly queues: Record<string, sqs.Queue> = {};
  public readonly deadLetterQueues: Record<string, sqs.Queue> = {};
  public readonly ticks: TickSchedules;

  constructor(scope: Construct, id: string, props: MessagingProps) {
    super(scope, id);
    const tags = standardTags(props.config);
    for (const spec of queuesFor({ siemSink: props.siemSink })) {
      const pair = new QueuePair(this, `Queue-${spec.name}`, { config: props.config, spec, tags });
      this.queues[spec.name] = pair.queue;
      this.deadLetterQueues[spec.name] = pair.deadLetterQueue;
    }
    const { group } = new SchedulerGroup(this, 'Group', { config: props.config, tags });
    this.ticks = new TickSchedules(this, 'Ticks', { config: props.config, group, tags });
  }
}

export class MessagingStack extends Stack {
  public readonly messaging: Messaging;

  constructor(scope: Construct, id: string, props: StackProps & MessagingProps) {
    const { config, siemSink, ...stackProps } = props;
    super(scope, id, stackProps);
    this.messaging = new Messaging(this, 'Messaging', { config, siemSink });
  }
}
