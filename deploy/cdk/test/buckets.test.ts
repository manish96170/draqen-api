import { App } from 'aws-cdk-lib';
import { Match, Template } from 'aws-cdk-lib/assertions';
import { buildStacks } from '../lib/app';
import { parseConfig } from '../lib/config/schema';

const FAKE = '000000000000';

function build(extra: Record<string, unknown> = {}) {
  const config = parseConfig({ name: 'dev', stage: 'dev', primaryRegion: 'us-west-2', accountId: FAKE, ...extra }, 't');
  const stacks = buildStacks(new App({ context: { 'aws:cdk:version-reporting': false } }), config);
  const stack = stacks.find((s) => /-(storage|all)$/.test(s.stackName))!;
  return Template.fromStack(stack);
}

const buckets = (t: Template): Record<string, any> => {
  const out: Record<string, any> = {};
  for (const r of Object.values(t.findResources('AWS::S3::Bucket')) as any[]) out[String(r.Properties.BucketName).split('-').pop()!] = r;
  return out;
};

describe('buckets', () => {
  it('creates exactly the five buckets, named dq-<env>-<account>-<purpose>', () => {
    const t = build();
    t.resourceCountIs('AWS::S3::Bucket', 5);
    expect(Object.keys(buckets(t)).sort()).toEqual(['audit', 'exports', 'files', 'mail', 'site']);
    t.hasResourceProperties('AWS::S3::Bucket', { BucketName: `dq-dev-${FAKE}-files` });
  });

  it('all buckets block public access, enforce TLS and encrypt with a bucket key', () => {
    const t = build({ kmsMode: 'cmk' });
    for (const [purpose, b] of Object.entries(buckets(t))) {
      expect(b.Properties.PublicAccessBlockConfiguration).toEqual({ BlockPublicAcls: true, BlockPublicPolicy: true, IgnorePublicAcls: true, RestrictPublicBuckets: true });
      const rule = b.Properties.BucketEncryption.ServerSideEncryptionConfiguration[0];
      expect(rule.BucketKeyEnabled).toBe(purpose !== 'site');
      expect(rule.ServerSideEncryptionByDefault.SSEAlgorithm).toBe(purpose === 'site' ? 'AES256' : 'aws:kms');
    }
    const policies = Object.values(t.findResources('AWS::S3::BucketPolicy')) as any[];
    expect(policies).toHaveLength(5);
    expect(JSON.stringify(policies)).toContain('aws:SecureTransport');
  });

  it('versioning and lifecycle follow the table', () => {
    const b = buckets(build());
    expect(b.files.Properties.VersioningConfiguration.Status).toBe('Enabled');
    expect(b.exports.Properties.VersioningConfiguration).toBeUndefined();
    expect(b.mail.Properties.VersioningConfiguration.Status).toBe('Enabled');
    expect(b.site.Properties.VersioningConfiguration.Status).toBe('Enabled');
    const rules = (n: string): any[] => b[n].Properties.LifecycleConfiguration.Rules;
    expect(rules('files')).toEqual(expect.arrayContaining([
      expect.objectContaining({ NoncurrentVersionExpiration: { NoncurrentDays: 30 } }),
      expect.objectContaining({ AbortIncompleteMultipartUpload: { DaysAfterInitiation: 7 } }),
    ]));
    expect(rules('exports')[0].ExpirationInDays).toBe(14);
    expect(rules('mail')[0].Transitions).toEqual([{ StorageClass: 'STANDARD_IA', TransitionInDays: 30 }]);
    expect(rules('mail')[0].ExpirationInDays).toBeUndefined();
    expect(rules('site')[0].NoncurrentVersionExpiration).toEqual({ NoncurrentDays: 30 });
    expect(b.audit.Properties.LifecycleConfiguration).toBeUndefined();
  });

  it('audit: Object Lock at creation, governance 1 d in dev, compliance 365 d in prod', () => {
    const dev = buckets(build()).audit.Properties;
    expect(dev.ObjectLockEnabled).toBe(true);
    expect(dev.VersioningConfiguration.Status).toBe('Enabled');
    expect(dev.ObjectLockConfiguration.Rule.DefaultRetention).toEqual({ Mode: 'GOVERNANCE', Days: 1 });
    const prod = buckets(build({ name: 'prod', stage: 'prod' })).audit.Properties;
    expect(prod.ObjectLockConfiguration.Rule.DefaultRetention).toEqual({ Mode: 'COMPLIANCE', Days: 365 });
  });

  it('audit policy denies destruction to everyone except the break-glass role', () => {
    const t = build();
    const doc = JSON.stringify(Object.values(t.findResources('AWS::S3::BucketPolicy')));
    for (const a of ['s3:DeleteObject*', 's3:PutBucketObjectLockConfiguration', 's3:BypassGovernanceRetention', 's3:PutBucketPolicy']) expect(doc).toContain(a);
    expect(doc).toContain('s3:DeleteBucketPolicy');
    expect(doc).toContain('role/dq-dev-breakglass');
    expect(doc).toContain('cfn-exec-role');
  });

  it('dev destroys and empties buckets, except audit; staging and prod retain', () => {
    const dev = buckets(build());
    expect(dev.files.DeletionPolicy).toBe('Delete');
    expect(dev.audit.DeletionPolicy).toBe('Delete');
    const t = build({ name: 'prod', stage: 'prod' });
    for (const b of Object.values(buckets(t))) {
      expect(b.DeletionPolicy).toBe('Retain');
      expect(b.UpdateReplacePolicy).toBe('Retain');
    }
    t.resourceCountIs('Custom::S3AutoDeleteObjects', 0);
    expect(Object.keys(build().findResources('Custom::S3AutoDeleteObjects'))).toHaveLength(4);
  });

  it('mail: SES may write raw/* only for this account and rule set', () => {
    const doc = JSON.stringify(Object.values(build().findResources('AWS::S3::BucketPolicy')));
    expect(doc).toContain('ses.amazonaws.com');
    expect(doc).toContain('receipt-rule-set/dq-dev-inbound:receipt-rule/*');
    expect(doc).toContain('/raw/*');
  });

  it('files: CORS only from configured https origins', () => {
    expect(buckets(build()).files.Properties.CorsConfiguration).toBeUndefined();
    const cors = buckets(build({ corsOrigins: ['https://app.example.invalid'] })).files.Properties.CorsConfiguration.CorsRules;
    expect(cors[0].AllowedOrigins).toEqual(['https://app.example.invalid']);
    expect(() => build({ corsOrigins: ['*'] })).toThrow();
    expect(() => build({ corsOrigins: ['http://a.example.invalid'] })).toThrow();
  });

  it('cmk mode: data and audit keys are used; aws-managed mode uses the service key', () => {
    const t = build({ kmsMode: 'cmk' });
    const b = buckets(t);
    expect(JSON.stringify(b.files.Properties.BucketEncryption)).toContain('KMSMasterKeyID');
    const m = buckets(build({ kmsMode: 'aws-managed' }));
    expect(m.files.Properties.BucketEncryption.ServerSideEncryptionConfiguration[0].ServerSideEncryptionByDefault.KMSMasterKeyID).toBeUndefined();
    expect(m.mail.Properties.BucketEncryption.ServerSideEncryptionConfiguration[0].ServerSideEncryptionByDefault.SSEAlgorithm).toBe('AES256');
  });

  it('single layout holds the buckets in the one stack', () => {
    build({ stackLayout: 'single' }).resourceCountIs('AWS::S3::Bucket', 5);
  });

  it('no wildcard principal outside the explicit deny statements', () => {
    const t = build();
    for (const p of Object.values(t.findResources('AWS::S3::BucketPolicy')) as any[]) {
      for (const s of p.Properties.PolicyDocument.Statement) {
        if (s.Effect === 'Allow') expect(s.Principal).not.toEqual(Match.objectLike({ AWS: '*' }));
      }
    }
  });
});
