import { cliOverrides, selectConfigs } from '../lib/config/load';
import { parseEnvironments } from '../lib/config/environments';
import { parseConfig } from '../lib/config/schema';
import { FeatureGates } from '../lib/constructs/feature-gates';

const ok = { name: 'dev', stage: 'dev', primaryRegion: 'us-west-2' };
const gates = (extra: object) => new FeatureGates(parseConfig({ ...ok, ...extra }, 't'));

describe('feature flags', () => {
  it('default to off and advertise poll', () => {
    const g = gates({});
    expect([g.collabEnabled, g.pushEnabled]).toEqual([false, false]);
    expect(g.env()).toEqual({ DRAQEN_FEATURES_COLLAB: 'off', DRAQEN_FEATURES_PUSH: 'off', REALTIME_MODE: 'poll' });
  });

  it.each(['off', 'apigw', 'container'])('accepts collab %s', (v) => {
    expect(gates({ features: { collab: v } }).collabTransport).toBe(v);
  });

  it.each(['off', 'ws', 'sse'])('accepts push %s', (v) => {
    const g = gates({ features: { push: v } });
    expect(g.pushTransport).toBe(v);
    expect(g.env().REALTIME_MODE).toBe(v === 'off' ? 'poll' : v);
  });

  it('rejects unknown values and keys', () => {
    expect(() => parseConfig({ ...ok, features: { collab: 'ws' } }, 't')).toThrow('features.collab');
    expect(() => parseConfig({ ...ok, features: { push: 'apigw' } }, 't')).toThrow('features.push');
    expect(() => parseConfig({ ...ok, features: { bogus: 'on' } }, 't')).toThrow('features');
    expect(() => parseConfig({ ...ok, pushTransport: 'off' }, 't')).toThrow('pushTransport');
  });

  it('reads the deprecated pushTransport alias only when features.push is absent', () => {
    const c = parseConfig({ ...ok, pushTransport: 'sse' }, 't');
    expect(c.features.push).toBe('sse');
    expect('pushTransport' in c).toBe(false);
    expect(gates({ pushTransport: 'ws', features: { push: 'ws' } }).pushTransport).toBe('ws');
    expect(() => parseConfig({ ...ok, pushTransport: 'ws', features: { push: 'sse' } }, 't')).toThrow('conflicts');
  });

  it('merges cdk.json defaults, the environment entry and -c flags key by key', () => {
    const file = { default: 'dev', environments: { dev: { stage: 'dev', primaryRegion: 'us-west-2', features: { push: 'ws' } } } };
    const map = parseEnvironments(file, { features: { collab: 'apigw' } }, {}, 't');
    expect(map.configs[0].features).toEqual({ collab: 'apigw', push: 'ws' });
    const cli = cliOverrides((k) => ({ 'features.push': 'sse' } as Record<string, string>)[k]);
    expect(selectConfigs(map, cli)[0].features).toEqual({ collab: 'apigw', push: 'sse' });
    expect(() => selectConfigs(map, cliOverrides((k) => (k === 'features.push' ? 'bad' : undefined)))).toThrow('features.push');
  });
});
