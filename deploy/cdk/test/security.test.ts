import { App } from 'aws-cdk-lib';
import { Match, Template } from 'aws-cdk-lib/assertions';
import { parseConfig } from '../lib/config/schema';
import { ciSubjects } from '../lib/constructs/ci-deploy-role';
import { DENIED_ACTIONS, DENIED_EC2_ACTIONS, ENI_ACTIONS } from '../lib/constructs/permission-boundary';
import { standardTags } from '../lib/shared/tags';
import { SecurityStack } from '../lib/stacks/security-stack';

const FAKE = '000000000000';
const EMAILS = ['ops@example.invalid', 'oncall@example.invalid'];

function build(extra: Record<string, unknown> = {}) {
  const config = parseConfig({ name: 'dev', stage: 'dev', primaryRegion: 'us-west-2', accountId: FAKE, ...extra }, 't');
  const stack = new SecurityStack(new App(), 'dq-dev-security', { config, standardTags: standardTags(config), env: { account: FAKE, region: 'us-west-2' } });
  return Template.fromStack(stack);
}

const statements = (t: Template, type: string): any[] =>
  Object.values(t.findResources(type)).flatMap((r: any) => {
    const doc = r.Properties.PolicyDocument ?? r.Properties.AssumeRolePolicyDocument ?? r.Properties.KeyPolicy;
    return [].concat(doc.Statement);
  });
const list = (v: unknown): string[] => ([] as string[]).concat(v as string[]);

describe('KMS keys', () => {
  it('cmk mode: three keys with rotation, aliases dq-<env>-..., 30 day deletion window', () => {
    const t = build({ kmsMode: 'cmk' });
    t.resourceCountIs('AWS::KMS::Key', 3);
    for (const p of ['data', 'audit', 'app']) t.hasResourceProperties('AWS::KMS::Alias', { AliasName: `alias/dq-dev-${p}` });
    for (const k of Object.values(t.findResources('AWS::KMS::Key')) as any[]) {
      expect(k.Properties.EnableKeyRotation).toBe(true);
      expect(k.Properties.PendingWindowInDays).toBe(30);
      expect(k.DeletionPolicy).toBe('Delete');
    }
  });

  it('retains the keys in prod, and makes them multi-Region with a secondary region', () => {
    const t = build({ name: 'prod', stage: 'prod', secondaryRegions: ['us-east-1'] });
    const keys = Object.values(t.findResources('AWS::KMS::Key')) as any[];
    expect(keys).toHaveLength(3);
    for (const k of keys) {
      expect(k.DeletionPolicy).toBe('Retain');
      expect(k.Properties.MultiRegion).toBe(true);
    }
  });

  it('aws-managed mode creates no key and the topic uses alias/aws/sns', () => {
    const t = build({ kmsMode: 'aws-managed' });
    t.resourceCountIs('AWS::KMS::Key', 0);
    t.resourceCountIs('AWS::KMS::Alias', 0);
    const topic: any = Object.values(t.findResources('AWS::SNS::Topic'))[0];
    expect(JSON.stringify(topic.Properties.KmsMasterKeyId)).toContain('alias/aws/sns');
  });

  it('key policies have no wildcard principal, and service grants are bound to the account', () => {
    const t = build({ kmsMode: 'cmk' });
    for (const s of statements(t, 'AWS::KMS::Key')) {
      expect(s.Principal).not.toEqual({ AWS: '*' });
      expect(s.Principal).not.toEqual('*');
      if (s.Principal?.Service) expect(s.Condition?.StringEquals?.['aws:SourceAccount']).toBeDefined();
    }
  });
});

describe('permission boundary', () => {
  const t = build();
  const bounds = ['dq-dev-lambda-boundary', 'dq-dev-ci-boundary'];

  it.each(bounds)('%s denies the listed actions exactly', (name) => {
    const p: any = Object.values(t.findResources('AWS::IAM::ManagedPolicy')).find((r: any) => r.Properties.ManagedPolicyName === name);
    const deny = p.Properties.PolicyDocument.Statement.find((s: any) => s.Sid === 'DenyListedActions');
    expect(deny.Effect).toBe('Deny');
    expect(list(deny.Action).sort()).toEqual([...DENIED_ACTIONS].sort());
    const ec2 = p.Properties.PolicyDocument.Statement.find((s: any) => s.Sid === 'DenyEc2OutsideEni');
    expect(list(ec2.Action).sort()).toEqual([...DENIED_EC2_ACTIONS].sort());
  });

  it('the denied list is the one of F27 section 10.2', () => {
    expect([...DENIED_ACTIONS]).toEqual([
      'iam:*', 'organizations:*', 'kms:ScheduleKeyDeletion', 'kms:DisableKey', 's3:DeleteBucket*', 's3:PutBucketPolicy',
      's3:PutBucketObjectLockConfiguration', 's3:BypassGovernanceRetention', 'rds:Delete*', 'rds:Modify*', 'rds:Stop*',
    ]);
  });

  it('no ENI action is in the ec2 deny families, and there is no allow-all', () => {
    for (const eni of ENI_ACTIONS) {
      expect(DENIED_EC2_ACTIONS.filter((d) => new RegExp(`^${d.replace('*', '.*')}$`).test(eni))).toEqual([]);
    }
    for (const s of statements(t, 'AWS::IAM::ManagedPolicy').filter((x) => x.Effect === 'Allow')) {
      expect(list(s.Action)).not.toContain('*');
      expect(list(s.Action).filter((a) => a.endsWith(':*'))).toEqual([]);
    }
  });
});

describe('metrics namespace in the boundary', () => {
  it.each([['dev', 'dev'], ['staging', 'staging'], ['prod', 'prod']])('%s allows exactly Draqen/%s, no wildcard', (name, stage) => {
    const t = build({ name, stage });
    const p: any = Object.values(t.findResources('AWS::IAM::ManagedPolicy')).find((r: any) => r.Properties.ManagedPolicyName === `dq-${name}-lambda-boundary`);
    const st = p.Properties.PolicyDocument.Statement.find((s: any) => s.Sid === 'AllowMetricsInOwnNamespace');
    expect(st.Condition).toEqual({ StringEquals: { 'cloudwatch:namespace': `Draqen/${stage}` } });
    expect(JSON.stringify(p.Properties.PolicyDocument)).not.toMatch(/cloudwatch:namespace":"[^"]*\*/);
  });
});

describe('alarm topic', () => {
  it('has SSE, TLS-only policy and one email subscription per address', () => {
    const t = build({ kmsMode: 'cmk', alarmEmails: EMAILS });
    t.hasResourceProperties('AWS::SNS::Topic', { TopicName: 'dq-dev-alarms', KmsMasterKeyId: Match.anyValue() });
    t.resourceCountIs('AWS::SNS::Subscription', 2);
    for (const e of EMAILS) t.hasResourceProperties('AWS::SNS::Subscription', { Protocol: 'email', Endpoint: e });
    const deny = statements(t, 'AWS::SNS::TopicPolicy').find((s) => s.Effect === 'Deny');
    expect(deny.Condition).toEqual({ Bool: { 'aws:SecureTransport': 'false' } });
  });

  it('no emails, no subscriptions', () => {
    build().resourceCountIs('AWS::SNS::Subscription', 0);
  });
});

describe('CI deploy role', () => {
  const repo = 'acme/example-repo';
  const role = (t: Template) => Object.values(t.findResources('AWS::IAM::Role')).find((r: any) => r.Properties.RoleName === 'dq-dev-ci-deploy') as any;
  const trust = (t: Template) => role(t).Properties.AssumeRolePolicyDocument.Statement[0];

  it('is absent without ciRepository', () => {
    const t = build();
    expect(role(t)).toBeUndefined();
    t.resourceCountIs('AWS::IAM::OIDCProvider', 0);
  });

  it('trusts the GitHub issuer with aud sts.amazonaws.com and an exact, non-wildcard sub', () => {
    const t = build({ ciRepository: repo });
    t.hasResourceProperties('AWS::IAM::OIDCProvider', { Url: 'https://token.actions.githubusercontent.com', ClientIdList: ['sts.amazonaws.com'] });
    const s = trust(t);
    expect(s.Action).toBe('sts:AssumeRoleWithWebIdentity');
    expect(s.Condition.StringEquals['token.actions.githubusercontent.com:aud']).toBe('sts.amazonaws.com');
    const sub = list(s.Condition.StringEquals['token.actions.githubusercontent.com:sub']);
    expect(sub).toEqual([`repo:${repo}:ref:refs/heads/main`, `repo:${repo}:environment:dev`]);
    for (const v of sub) expect(v).not.toContain('*');
    expect(JSON.stringify(s.Condition)).not.toContain('StringLike');
  });

  it('prod trusts only the production environment; staging only the staging environment', () => {
    expect(ciSubjects(repo, 'prod', 'prod')).toEqual([`repo:${repo}:environment:production`]);
    expect(ciSubjects(repo, 'staging', 'staging')).toEqual([`repo:${repo}:environment:staging`]);
  });

  it('uses an existing provider arn instead of creating one', () => {
    const t = build({ ciRepository: repo, ciOidcProviderArn: `arn:aws:iam::${FAKE}:oidc-provider/token.actions.githubusercontent.com` });
    t.resourceCountIs('AWS::IAM::OIDCProvider', 0);
    expect(JSON.stringify(trust(t).Principal.Federated)).toContain('oidc-provider/token.actions.githubusercontent.com');
  });

  it('has the ci boundary, a 1 hour session, and may only assume bootstrap roles, invoke and update alias', () => {
    const t = build({ ciRepository: repo });
    const r = role(t);
    expect(r.Properties.PermissionsBoundary).toBeDefined();
    expect(r.Properties.MaxSessionDuration).toBe(3600);
    const allow = statements(t, 'AWS::IAM::Policy');
    expect(allow.flatMap((s) => list(s.Action)).sort()).toEqual(['lambda:InvokeFunction', 'lambda:UpdateAlias', 'sts:AssumeRole']);
    expect(JSON.stringify(allow)).toContain('role/cdk-dq-*-');
    for (const s of allow) expect(list(s.Resource)).not.toContain('*');
  });
});

describe('Resource * on allow statements', () => {
  it('only the three actions without resource-level permissions, each justified in the construct', () => {
    const t = build({ kmsMode: 'cmk', ciRepository: 'acme/example-repo', alarmEmails: EMAILS });
    const star = ['AWS::IAM::Policy', 'AWS::IAM::ManagedPolicy'].flatMap((ty) => statements(t, ty)).filter((s) => s.Effect === 'Allow' && list(s.Resource).includes('*'));
    expect([...new Set(star.map((s) => s.Sid))].sort()).toEqual(['AllowEniManagement', 'AllowMetricsInOwnNamespace', 'AllowTracing']);
  });
});

describe('tags', () => {
  it('standard tags reach the taggable resources', () => {
    const t = build({ kmsMode: 'cmk', ciRepository: 'acme/example-repo' });
    const tags = Match.arrayWith([{ Key: 'dq:app', Value: 'draqen' }, { Key: 'dq:env', Value: 'dev' }]);
    t.hasResourceProperties('AWS::KMS::Key', { Tags: tags });
    t.hasResourceProperties('AWS::SNS::Topic', { Tags: tags });
    t.hasResourceProperties('AWS::IAM::Role', { Tags: tags });
  });
});
