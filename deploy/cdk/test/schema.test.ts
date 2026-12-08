import { ConfigError, parseConfig, validateEnvironmentSet } from '../lib/config/schema';

const FAKE = '000000000000';
const ok = { name: 'dev', stage: 'dev', primaryRegion: 'us-west-2' };

describe('config schema', () => {
  it('accepts a minimal config and fills defaults', () => {
    expect(parseConfig(ok, 't')).toEqual({ ...ok, secondaryRegions: [], stackLayout: 'split', tags: {} });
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
