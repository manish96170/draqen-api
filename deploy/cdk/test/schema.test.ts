import { ConfigError, parseConfig, validateEnvironmentSet } from '../lib/config/schema';

const FAKE = '000000000000';
const ok = { stage: 'dev', primaryRegion: 'us-west-2' };

describe('config schema', () => {
  it('accepts a minimal config and fills defaults', () => {
    expect(parseConfig(ok, 't')).toEqual({ ...ok, secondaryRegions: [], stackLayout: 'split', tags: {} });
  });

  it.each([
    ['unknown key', { ...ok, bogus: 1 }, 'bogus'],
    ['bad stage', { ...ok, stage: 'qa' }, 'stage'],
    ['missing stage', { primaryRegion: 'us-west-2' }, 'stage'],
    ['missing region', { stage: 'dev' }, 'primaryRegion'],
    ['bad region', { ...ok, primaryRegion: 'moon' }, 'primaryRegion'],
    ['short account id', { ...ok, accountId: '123' }, 'accountId'],
    ['bad layout', { ...ok, stackLayout: 'many' }, 'stackLayout'],
    ['reserved tag prefix', { ...ok, tags: { 'dq:stage': 'x' } }, 'tags'],
    ['secondary equals primary', { ...ok, secondaryRegions: ['us-west-2'] }, 'secondaryRegions.0'],
    ['duplicate secondary', { ...ok, secondaryRegions: ['us-east-1', 'us-east-1'] }, 'secondaryRegions.1'],
  ])('rejects %s with a clear message', (_n, raw, where) => {
    expect(() => parseConfig(raw, 'x')).toThrow(ConfigError);
    expect(() => parseConfig(raw, 'x')).toThrow(where);
  });

  it('accepts a 12-digit account id and a single layout', () => {
    const c = parseConfig({ ...ok, accountId: FAKE, stackLayout: 'single' }, 't');
    expect(c.accountId).toBe(FAKE);
    expect(c.stackLayout).toBe('single');
  });
});

describe('environment set', () => {
  const env = (stage: string, accountId?: string) => parseConfig({ ...ok, stage, accountId }, stage);

  it('single account is the default when no account is set', () => {
    expect(validateEnvironmentSet([env('dev'), env('staging'), env('prod')])).toBe('single-account');
  });
  it('one account for all stages is single-account', () => {
    expect(validateEnvironmentSet([env('dev', FAKE), env('prod', FAKE)])).toBe('single-account');
  });
  it('different accounts are multi-account, any number', () => {
    const ids = ['000000000001', '000000000002', '000000000003'];
    expect(validateEnvironmentSet([env('dev', ids[0]), env('staging', ids[1]), env('prod', ids[2])])).toBe('multi-account');
  });
  it('rejects duplicate environment names', () => {
    expect(() => validateEnvironmentSet([env('dev'), env('dev')])).toThrow('duplicate environment dev');
  });
});
