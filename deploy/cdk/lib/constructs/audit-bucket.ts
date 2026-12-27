import { Duration } from 'aws-cdk-lib';
import * as iam from 'aws-cdk-lib/aws-iam';
import * as kms from 'aws-cdk-lib/aws-kms';
import * as s3 from 'aws-cdk-lib/aws-s3';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';
import { BucketConfig, SecureBucket } from './secure-bucket';

export const AUDIT_ANCHOR_RETENTION_DAYS = 365;
export const breakGlassRoleName = (c: Pick<DraqenConfig, 'name'>): string => resourceName(c, 'breakglass');

// F27 section 6.3: Object Lock default retention. prod: compliance mode, audit.anchor.retention_days. dev and staging: governance, 1 day, so stacks can be destroyed.
export function auditRetention(stage: DraqenConfig['stage']): s3.ObjectLockRetention {
  return stage === 'prod' ? s3.ObjectLockRetention.compliance(Duration.days(AUDIT_ANCHOR_RETENTION_DAYS)) : s3.ObjectLockRetention.governance(Duration.days(1));
}

export interface AuditBucketProps {
  readonly config: BucketConfig;
  readonly key?: kms.IKey;
  readonly tags?: Record<string, string>;
}

// The audit bucket (anchors/*). Write access for the worker-jobs role is an identity policy of the function (F27-I09); this bucket only holds the denies.
// The break-glass role is referenced by ARN only: this unit creates no role and no grant, and nobody assumes it by default.
export class AuditBucket extends Construct {
  public readonly bucket: s3.Bucket;

  constructor(scope: Construct, id: string, props: AuditBucketProps) {
    super(scope, id);
    const { config } = props;
    this.bucket = new SecureBucket(this, 'Secure', {
      config,
      purpose: 'audit',
      key: props.key,
      versioned: true,
      objectLock: auditRetention(config.stage),
      tags: props.tags,
    }).bucket;

    const stack = this.bucket.stack;
    const breakGlass = `arn:${stack.partition}:iam::${stack.account}:role/${breakGlassRoleName(config)}`;
    const everyone = [new iam.AnyPrincipal()];
    this.bucket.addToResourcePolicy(
      new iam.PolicyStatement({
        sid: 'DenyAuditDestruction',
        effect: iam.Effect.DENY,
        principals: everyone,
        actions: ['s3:DeleteObject*', 's3:PutBucketObjectLockConfiguration', 's3:BypassGovernanceRetention'],
        resources: [this.bucket.bucketArn, this.bucket.arnForObjects('*')],
        conditions: { ArnNotEquals: { 'aws:PrincipalArn': breakGlass } },
      }),
    );
    // Intentional deviation from F27 6.3 (which exempts only the break-glass role): the CDK bootstrap CloudFormation execution role is also exempt,
    // otherwise later deploys could not update this policy.
    this.bucket.addToResourcePolicy(
      new iam.PolicyStatement({
        sid: 'DenyPolicyChange',
        effect: iam.Effect.DENY,
        principals: everyone,
        actions: ['s3:PutBucketPolicy', 's3:DeleteBucketPolicy'],
        resources: [this.bucket.bucketArn],
        conditions: {
          ArnNotLike: {
            'aws:PrincipalArn': [breakGlass, `arn:${stack.partition}:iam::${stack.account}:role/cdk-*-cfn-exec-role-${stack.account}-*`],
          },
        },
      }),
    );
  }
}
