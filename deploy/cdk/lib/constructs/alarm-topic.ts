import { Tags } from 'aws-cdk-lib';
import * as iam from 'aws-cdk-lib/aws-iam';
import * as kms from 'aws-cdk-lib/aws-kms';
import * as sns from 'aws-cdk-lib/aws-sns';
import * as subs from 'aws-cdk-lib/aws-sns-subscriptions';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';

export interface AlarmTopicProps {
  readonly config: Pick<DraqenConfig, 'name' | 'alarmEmails'>;
  // The app key (kmsMode cmk). Unset: the AWS managed key alias/aws/sns.
  readonly appKey?: kms.IKey;
  readonly tags?: Record<string, string>;
}

// The alarm SNS topic (F27 section 5): server-side encrypted, TLS only, one email subscription per config.alarmEmails entry.
export class AlarmTopic extends Construct {
  public readonly topic: sns.Topic;

  constructor(scope: Construct, id: string, props: AlarmTopicProps) {
    super(scope, id);
    for (const [k, v] of Object.entries(props.tags ?? {})) Tags.of(this).add(k, v);
    this.topic = new sns.Topic(this, 'Topic', {
      topicName: resourceName(props.config, 'alarms'),
      displayName: `dq ${props.config.name} alarms`,
      masterKey: props.appKey ?? kms.Alias.fromAliasName(this, 'SnsManagedKey', 'alias/aws/sns'),
      enforceSSL: true,
    });
    // CloudWatch alarms and Budgets publish here, so the app key policy must let them use the key.
    if (props.appKey) {
      props.appKey.addToResourcePolicy(
        new iam.PolicyStatement({
          sid: 'AllowAlarmPublishers',
          principals: [new iam.ServicePrincipal('cloudwatch.amazonaws.com'), new iam.ServicePrincipal('budgets.amazonaws.com')],
          actions: ['kms:Decrypt', 'kms:GenerateDataKey*'],
          resources: ['*'], // key policies always say "this key"
          conditions: { StringEquals: { 'aws:SourceAccount': this.topic.stack.account } },
        }),
      );
    }
    props.config.alarmEmails.forEach((email) => this.topic.addSubscription(new subs.EmailSubscription(email)));
  }
}
