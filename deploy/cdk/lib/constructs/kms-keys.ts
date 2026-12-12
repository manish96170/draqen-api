import { Duration, Tags } from 'aws-cdk-lib';
import * as iam from 'aws-cdk-lib/aws-iam';
import * as kms from 'aws-cdk-lib/aws-kms';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';
import { removalPolicyFor } from '../shared/removal';

export const KEY_PURPOSES = ['data', 'audit', 'app'] as const;
export type KeyPurpose = (typeof KEY_PURPOSES)[number];

export interface KmsKeysProps {
  readonly config: Pick<DraqenConfig, 'name' | 'stage' | 'kmsMode' | 'secondaryRegions'>;
  readonly tags?: Record<string, string>;
}

// The three customer managed keys of F27 section 5: data (RDS, S3, SES mail), audit (audit bucket), app (SSM SecureString, envelope KEK, SNS).
// kmsMode aws-managed creates none: consumers then use the AWS managed key of each service, which costs nothing.
export class KmsKeys extends Construct {
  public readonly data?: kms.Key;
  public readonly audit?: kms.Key;
  public readonly app?: kms.Key;

  constructor(scope: Construct, id: string, props: KmsKeysProps) {
    super(scope, id);
    const { config } = props;
    if (config.kmsMode !== 'cmk') return;
    for (const [k, v] of Object.entries(props.tags ?? {})) Tags.of(this).add(k, v);

    const make = (purpose: KeyPurpose, description: string): kms.Key =>
      new kms.Key(this, purpose, {
        alias: `alias/${resourceName(config, purpose)}`,
        description,
        enableKeyRotation: true,
        // Multi-Region primary when a secondary region is configured; the replicas belong to the DR stacks.
        multiRegion: config.secondaryRegions.length > 0,
        pendingWindow: Duration.days(30),
        // Key policy: the account root only (the CDK default), so IAM policies decide. Service grants are added below.
        removalPolicy: removalPolicyFor(config.stage),
      });

    this.data = make('data', `dq ${config.name} data key: RDS, S3 buckets and SES inbound mail`);
    this.audit = make('audit', `dq ${config.name} audit key: audit bucket (Object Lock) and anchors`);
    this.app = make('app', `dq ${config.name} app key: SSM SecureString, envelope KEK and the alarm topic`);

    // F27 section 5 (mail bucket): SES writes raw mail with the data key.
    this.data.addToResourcePolicy(
      new iam.PolicyStatement({
        sid: 'AllowSesGenerateDataKey',
        principals: [new iam.ServicePrincipal('ses.amazonaws.com')],
        actions: ['kms:GenerateDataKey*'],
        resources: ['*'], // key policies always say "this key"
        conditions: { StringEquals: { 'aws:SourceAccount': this.data.stack.account } },
      }),
    );
  }
}
