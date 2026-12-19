import { Duration, Tags } from 'aws-cdk-lib';
import * as sqs from 'aws-cdk-lib/aws-sqs';
import { Construct } from 'constructs';
import { QueueSpec, visibilityTimeoutS } from '../config/queues';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';

export interface QueuePairProps {
  readonly config: Pick<DraqenConfig, 'name'>;
  readonly spec: QueueSpec;
  readonly tags?: Record<string, string>;
}

// A queue and its dead-letter queue (F27 6.4): dq-<env>-<name> and dq-<env>-<name>-dlq, SSE-SQS, TLS only, redrive after spec.maxReceive.
// A FIFO queue name ends in .fifo, so the DLQ is dq-<env>-<name>-dlq.fifo.
export class QueuePair extends Construct {
  public readonly queue: sqs.Queue;
  public readonly deadLetterQueue: sqs.Queue;

  constructor(scope: Construct, id: string, props: QueuePairProps) {
    super(scope, id);
    const { spec } = props;
    const suffix = spec.fifo ? '.fifo' : '';
    for (const [k, v] of Object.entries(props.tags ?? {})) Tags.of(this).add(k, v);

    this.deadLetterQueue = new sqs.Queue(this, 'Dlq', {
      queueName: `${resourceName(props.config, spec.name)}-dlq${suffix}`,
      fifo: spec.fifo ? true : undefined,
      encryption: sqs.QueueEncryption.SQS_MANAGED,
      enforceSSL: true,
      retentionPeriod: Duration.days(14),
    });
    this.queue = new sqs.Queue(this, 'Queue', {
      queueName: `${resourceName(props.config, spec.name)}${suffix}`,
      fifo: spec.fifo ? true : undefined,
      encryption: sqs.QueueEncryption.SQS_MANAGED,
      enforceSSL: true,
      retentionPeriod: Duration.days(4),
      visibilityTimeout: Duration.seconds(visibilityTimeoutS(spec)),
      deadLetterQueue: { queue: this.deadLetterQueue, maxReceiveCount: spec.maxReceive },
    });
  }
}
