import { ConfigError, parseConfig, validateEnvironmentSet } from '../lib/config/schema';

const FAKE = '000000000000';
const ok = { name: 'dev', stage: 'dev', primaryRegion: 'us-west-2' };

describe('config schema', () => {
  it('accepts a minimal config and fills defaults', () => {
    expect(parseConfig(ok, 't')).toEqual({ ...ok, secondaryRegions: [], stackLayout: 'split', tags: {}, alarmEmails: [], corsOrigins: [], kmsMode: 'aws-managed', dbAccess: 'neon', networkMode: 'none', forceVpc: false, vpcCidr: '10.0.0.0/20', features: { collab: 'off', push: 'off' } });
  });

  it.each([
    ['unknown key', { ...ok, bogus: 1 }, 'bogus'],
    ['bad stage', { ...ok, stage: 'qa' }, 'stage'],
    ['missing stage', { name: 'dev', primaryRegion: 'us-west-2' }, 'stage'],
    ['missing region', { name: 'dev', stage: 'dev' }, 'primaryRegion'],
    ['bad region', { ...ok, primaryRegion: 'moon' }, 'primaryRegion'],
    ['short account id', { ...ok, accountId: '123' }, 'accountId'],
    ['bad layout', { ...ok, stackLayout: 'many' }, 'stackLayout'],
    ['upper case name', { ...ok, name: 'Dev' }, 'name'],
    ['name with underscore', { ...ok, name: 'dev_1' }, 'name'],
    ['name ending in hyphen', { ...ok, name: 'dev-' }, 'name'],
    ['name starting with a digit', { ...ok, name: '1dev' }, 'name'],
    ['name too long', { ...ok, name: 'a'.repeat(21) }, 'name'],
    ['secondary equals primary', { ...ok, secondaryRegions: ['us-west-2'] }, 'secondaryRegions.0'],
    ['duplicate secondary', { ...ok, secondaryRegions: ['us-east-1', 'us-east-1'] }, 'secondaryRegions.1'],
  ])('rejects %s with a clear message', (_n, raw, where) => {
    expect(() => parseConfig(raw, 'x')).toThrow(ConfigError);
    expect(() => parseConfig(raw, 'x')).toThrow(where);
  });

  it.each(['dq:stage', 'DQ:stage', 'Dq:x', 'aws:x', 'AWS:x', 'Aws:cloudformation:stack-name'])('rejects the reserved tag key %s in any case', (k) => {
    expect(() => parseConfig({ ...ok, tags: { [k]: 'x' } }, 'x')).toThrow('reserved prefix');
  });

  it('accepts ordinary tag keys, including ones that merely contain the prefix', () => {
    expect(parseConfig({ ...ok, tags: { owner: 'a', 'team:x': 'b', 'my-aws:x': 'c', dqx: 'd' } }, 't').tags).toHaveProperty('dqx');
  });

  it('accepts a 12-digit account id and a single layout', () => {
    const c = parseConfig({ ...ok, accountId: FAKE, stackLayout: 'single' }, 't');
    expect([c.accountId, c.stackLayout]).toEqual([FAKE, 'single']);
  });
});

describe('security keys', () => {
  it('kmsMode defaults to cmk in prod and aws-managed elsewhere, and can be set', () => {
    expect(parseConfig({ ...ok, name: 'prod', stage: 'prod' }, 't').kmsMode).toBe('cmk');
    expect(parseConfig({ ...ok, stage: 'staging' }, 't').kmsMode).toBe('aws-managed');
    expect(parseConfig({ ...ok, kmsMode: 'cmk' }, 't').kmsMode).toBe('cmk');
    expect(parseConfig({ ...ok, name: 'prod', stage: 'prod', kmsMode: 'aws-managed' }, 't').kmsMode).toBe('aws-managed');
  });

  it.each([
    ['bad kmsMode', { kmsMode: 'hsm' }, 'kmsMode'],
    ['bad email', { alarmEmails: ['nobody'] }, 'alarmEmails.0'],
    ['wildcard email', { alarmEmails: ['*@example.invalid'] }, 'alarmEmails.0'],
    ['duplicate email', { alarmEmails: ['a@example.invalid', 'A@example.invalid'] }, 'duplicate email'],
    ['repo without owner', { ciRepository: 'repo' }, 'ciRepository'],
    ['repo wildcard', { ciRepository: 'acme/*' }, 'ciRepository'],
    ['owner wildcard', { ciRepository: '*/repo' }, 'ciRepository'],
    ['provider arn of another issuer', { ciOidcProviderArn: 'arn:aws:iam::000000000000:oidc-provider/example.invalid' }, 'ciOidcProviderArn'],
  ])('rejects %s', (_n, extra, where) => {
    expect(() => parseConfig({ ...ok, ...extra }, 'x')).toThrow(where);
  });

  it('accepts emails, a repository and a provider arn', () => {
    const c = parseConfig({ ...ok, alarmEmails: ['ops@example.invalid'], ciRepository: 'acme/repo.api', ciOidcProviderArn: 'arn:aws:iam::000000000000:oidc-provider/token.actions.githubusercontent.com' }, 't');
    expect([c.alarmEmails, c.ciRepository]).toEqual([['ops@example.invalid'], 'acme/repo.api']);
  });
});

describe('environment set', () => {
  const env = (name: string, accountId?: string) => parseConfig({ ...ok, name, accountId }, name);

  it('single account is the default when no account is set', () => {
    expect(validateEnvironmentSet([env('dev'), env('staging'), env('prod')])).toBe('single-account');
  });
  it('one account for all environments is single-account', () => {
    expect(validateEnvironmentSet([env('dev', FAKE), env('prod', FAKE)])).toBe('single-account');
  });
  it('different accounts are multi-account', () => {
    expect(validateEnvironmentSet([env('dev', '000000000001'), env('prod', '000000000002')])).toBe('multi-account');
  });
  it('rejects duplicate names and an empty set', () => {
    expect(() => validateEnvironmentSet([env('dev'), env('dev')])).toThrow('duplicate environment dev');
    expect(() => validateEnvironmentSet([])).toThrow('at least one environment');
  });
});

describe('network keys', () => {
  const ok2 = { name: 'dev', stage: 'dev', primaryRegion: 'us-west-2' };

  it('neon (default) means no network; rds and rds-proxy default to the NAT instance', () => {
    expect(parseConfig(ok2, 't').networkMode).toBe('none');
    expect(parseConfig({ ...ok2, dbAccess: 'rds' }, 't').networkMode).toBe('vpc-nat-instance');
    expect(parseConfig({ ...ok2, dbAccess: 'rds-proxy' }, 't').networkMode).toBe('vpc-nat-instance');
    expect(parseConfig({ ...ok2, dbAccess: 'neon', networkMode: 'vpc-nat-instance', forceVpc: true }, 't').networkMode).toBe('vpc-nat-instance');
  });

  it.each([
    ['neon with a NAT without forceVpc', { networkMode: 'vpc-nat-instance' }, 'networkMode'],
    ['rds with networkMode none', { dbAccess: 'rds', networkMode: 'none' }, 'networkMode'],
    ['forceVpc without a VPC', { forceVpc: true }, 'forceVpc'],
    ['bad dbAccess', { dbAccess: 'sqlite' }, 'dbAccess'],
    ['not a CIDR', { vpcCidr: 'ten' }, 'vpcCidr'],
    ['octet over 255', { vpcCidr: '10.0.300.0/20' }, 'vpcCidr'],
    ['public range', { vpcCidr: '8.8.0.0/20' }, 'private'],
    ['prefix too long', { vpcCidr: '10.0.0.0/24' }, 'prefix'],
    ['prefix too short', { vpcCidr: '10.0.0.0/8' }, 'prefix'],
    ['host bits set', { vpcCidr: '10.0.1.0/20' }, 'host bits'],
    ['172 outside 16-31', { vpcCidr: '172.32.0.0/20' }, 'private'],
  ])('rejects %s', (_n, extra, needle) => {
    expect(() => parseConfig({ ...ok2, ...extra }, 't')).toThrow(needle);
  });

  it('natAmi is optional and must be an AMI id', () => {
    expect(parseConfig(ok2, 't').natAmi).toBeUndefined();
    expect(parseConfig({ ...ok2, natAmi: 'ami-0123456789abcdef0' }, 't').natAmi).toBe('ami-0123456789abcdef0');
    for (const bad of ['ami-xyz', 'i-0123456789abcdef0', 'ami-0123456789abcdef0; rm']) expect(() => parseConfig({ ...ok2, natAmi: bad }, 't')).toThrow('natAmi');
  });

  it('accepts the three private ranges', () => {
    for (const c of ['10.8.16.0/20', '172.16.0.0/16', '192.168.0.0/20']) expect(parseConfig({ ...ok2, vpcCidr: c }, 't').vpcCidr).toBe(c);
  });
});
