import { Duration } from 'aws-cdk-lib';
import * as iam from 'aws-cdk-lib/aws-iam';
import * as s3 from 'aws-cdk-lib/aws-s3';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';
import { AuditBucket } from './audit-bucket';
import { KmsKeys } from './kms-keys';
import { SecureBucket, abortMultipart7, noncurrent30 } from './secure-bucket';
import { SiteBucket } from './site-bucket';

export interface StorageProps {
  readonly config: DraqenConfig;
  readonly keys: KmsKeys;
  readonly tags?: Record<string, string>;
}

// The SES receipt rule set that writes raw mail (created by F27-I16); the bucket policy trusts rules of this set only.
export const inboundRuleSetName = (c: Pick<DraqenConfig, 'name'>): string => resourceName(c, 'inbound');

// The five buckets of F27 section 6.3. Names are dq-<env>-<account>-<purpose>.
export class Storage extends Construct {
  public readonly files: s3.Bucket;
  public readonly exports: s3.Bucket;
  public readonly mail: s3.Bucket;
  public readonly audit: s3.Bucket;
  public readonly site: s3.Bucket;

  constructor(scope: Construct, id: string, props: StorageProps) {
    super(scope, id);
    const { config, keys, tags } = props;
    const base = { config, tags };

    const origins = config.corsOrigins;
    this.files = new SecureBucket(this, 'Files', {
      ...base,
      purpose: 'files',
      key: keys.data,
      versioned: true,
      lifecycleRules: [noncurrent30(), abortMultipart7()],
      cors: origins.length
        ? [{ allowedOrigins: origins, allowedMethods: [s3.HttpMethods.GET, s3.HttpMethods.HEAD, s3.HttpMethods.POST, s3.HttpMethods.PUT], allowedHeaders: ['*'], exposedHeaders: ['ETag'], maxAge: 3000 }]
        : undefined,
    }).bucket;

    this.exports = new SecureBucket(this, 'Exports', {
      ...base,
      purpose: 'exports',
      key: keys.data,
      versioned: false,
      lifecycleRules: [{ id: 'expire-14d', expiration: Duration.days(14) }, abortMultipart7()],
    }).bucket;

    // SES cannot use an AWS managed key, so without a CMK the mail bucket falls back to SSE-S3.
    this.mail = new SecureBucket(this, 'Mail', {
      ...base,
      purpose: 'mail',
      key: keys.data,
      sse: keys.data ? undefined : 's3-managed',
      versioned: true,
      lifecycleRules: [{ id: 'standard-ia-30d', transitions: [{ storageClass: s3.StorageClass.INFREQUENT_ACCESS, transitionAfter: Duration.days(30) }] }],
    }).bucket;
    const stack = this.mail.stack;
    this.mail.addToResourcePolicy(
      new iam.PolicyStatement({
        sid: 'AllowSesRawMail',
        principals: [new iam.ServicePrincipal('ses.amazonaws.com')],
        actions: ['s3:PutObject'],
        resources: [this.mail.arnForObjects('raw/*')],
        conditions: {
          StringEquals: { 'aws:SourceAccount': stack.account },
          StringLike: { 'aws:SourceArn': `arn:${stack.partition}:ses:${stack.region}:${stack.account}:receipt-rule-set/${inboundRuleSetName(config)}:receipt-rule/*` },
        },
      }),
    );

    this.audit = new AuditBucket(this, 'Audit', { config, key: keys.audit, tags }).bucket;
    this.site = new SiteBucket(this, 'Site', { config, tags }).bucket;
  }
}
