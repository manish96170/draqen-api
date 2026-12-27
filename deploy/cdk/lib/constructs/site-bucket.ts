import * as s3 from 'aws-cdk-lib/aws-s3';
import { Construct } from 'constructs';
import { BucketConfig, SecureBucket, noncurrent30 } from './secure-bucket';

// UI and KB are public content served by CloudFront (F27-I17 adds the origin access control). SSE-S3 avoids KMS request cost and OAC plus KMS complexity.
// Prefixes: ui/<release_sha>/ (immutable), ui/current/ (entry file only), kb/ (rendered by events-publish), share/ (public snapshots).
export class SiteBucket extends Construct {
  public readonly bucket: s3.Bucket;

  constructor(scope: Construct, id: string, props: { readonly config: BucketConfig; readonly tags?: Record<string, string> }) {
    super(scope, id);
    this.bucket = new SecureBucket(this, 'Secure', {
      config: props.config,
      purpose: 'site',
      sse: 's3-managed',
      versioned: true,
      lifecycleRules: [noncurrent30()],
      tags: props.tags,
    }).bucket;
  }
}
