import { Duration, Stack, Tags } from 'aws-cdk-lib';
import * as kms from 'aws-cdk-lib/aws-kms';
import * as s3 from 'aws-cdk-lib/aws-s3';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';
import { autoDeleteObjectsFor, removalPolicyFor } from '../shared/removal';

export type BucketConfig = Pick<DraqenConfig, 'name' | 'stage' | 'kmsMode'>;

export interface SecureBucketProps {
  readonly config: BucketConfig;
  // Bucket purpose in the name dq-<env>-<account>-<purpose>.
  readonly purpose: string;
  // The customer managed key (kmsMode cmk). Unset: the AWS managed key aws/s3. Ignored when sse is s3-managed.
  readonly key?: kms.IKey;
  readonly sse?: 's3-managed';
  readonly versioned: boolean;
  readonly lifecycleRules?: s3.LifecycleRule[];
  readonly cors?: s3.CorsRule[];
  readonly tags?: Record<string, string>;
  // Audit only: Object Lock at creation (this also forces versioning). No autoDeleteObjects, locked objects cannot be removed that way.
  readonly objectLock?: s3.ObjectLockRetention;
}

// The shared bucket baseline of F27 section 6.3: block public access, TLS only, SSE with a bucket key, RETAIN outside dev.
export class SecureBucket extends Construct {
  public readonly bucket: s3.Bucket;

  constructor(scope: Construct, id: string, props: SecureBucketProps) {
    super(scope, id);
    const { config } = props;
    for (const [k, v] of Object.entries(props.tags ?? {})) Tags.of(this).add(k, v);
    const s3Managed = props.sse === 's3-managed';
    this.bucket = new s3.Bucket(this, 'Bucket', {
      bucketName: resourceName(config, `${Stack.of(this).account}-${props.purpose}`),
      blockPublicAccess: s3.BlockPublicAccess.BLOCK_ALL,
      enforceSSL: true,
      encryption: s3Managed ? s3.BucketEncryption.S3_MANAGED : props.key ? s3.BucketEncryption.KMS : s3.BucketEncryption.KMS_MANAGED,
      encryptionKey: s3Managed ? undefined : props.key,
      bucketKeyEnabled: !s3Managed,
      versioned: props.versioned || props.objectLock !== undefined,
      objectLockEnabled: props.objectLock !== undefined ? true : undefined,
      objectLockDefaultRetention: props.objectLock,
      lifecycleRules: props.lifecycleRules,
      cors: props.cors,
      removalPolicy: removalPolicyFor(config.stage),
      autoDeleteObjects: props.objectLock === undefined && autoDeleteObjectsFor(config.stage),
    });
  }
}

export const noncurrent30 = (): s3.LifecycleRule => ({ id: 'noncurrent-30d', noncurrentVersionExpiration: Duration.days(30) });
export const abortMultipart7 = (): s3.LifecycleRule => ({ id: 'abort-multipart-7d', abortIncompleteMultipartUploadAfter: Duration.days(7) });
