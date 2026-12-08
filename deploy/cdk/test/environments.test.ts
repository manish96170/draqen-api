import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { accountEnvVar, mergeConfig, parseEnvironments } from '../lib/config/environments';
import { duplicateKeys, readJson } from '../lib/config/json';
import { ConfigError } from '../lib/config/schema';

const D = { primaryRegion: 'us-west-2', stackLayout: 'split' };
const parse = (file: object, env = {}, defaults: Record<string, unknown> = D) => parseEnvironments(file as never, defaults, env, 't');
const one = { default: 'dev', environments: { dev: { stage: 'dev' } } };

describe('environments map', () => {
  it('single environment, no account: single-account', () => {
    const m = parse(one);
    expect(m.configs).toHaveLength(1);
    expect(m.accountLayout).toBe('single-account');
    expect(m.configs[0]).toMatchObject({ name: 'dev', stage: 'dev', primaryRegion: 'us-west-2', stackLayout: 'split' });
  });

  it('multi-account map with one account per environment', () => {
    const m = parse(
      { default: 'dev', environments: { dev: { stage: 'dev', accountId: '000000000001' }, prod: { stage: 'prod', accountId: '000000000002' } } },
    );
    expect(m.accountLayout).toBe('multi-account');
  });

  it('any number of environments, several per stage', () => {
    const environments: Record<string, object> = {};
    for (let i = 0; i < 12; i++) environments[`dev-pr-${i}`] = { stage: 'dev' };
    environments.prod = { stage: 'prod' };
    const m = parse({ default: 'prod', environments });
    expect(m.configs).toHaveLength(13);
    expect(m.configs.filter((c) => c.stage === 'dev')).toHaveLength(12);
  });

  it('mixed layouts: the default applies unless an environment says otherwise', () => {
    const m = parse({ default: 'dev', environments: { dev: { stage: 'dev' }, prod: { stage: 'prod', stackLayout: 'single' } } });
    expect(m.configs.map((c) => c.stackLayout)).toEqual(['split', 'single']);
  });

  it('resolves accounts from the environment per name, then shared; a file value wins', () => {
    const file = {
      default: 'dev',
      environments: { dev: { stage: 'dev' }, 'dev-pr-7': { stage: 'dev' }, prod: { stage: 'prod', accountId: '000000000005' } },
    };
    const m = parse(file, { DRAQEN_ACCOUNT_ID: '000000000001', DRAQEN_ACCOUNT_ID_DEV_PR_7: '000000000002', DRAQEN_ACCOUNT_ID_PROD: '000000000009' });
    expect(m.configs.map((c) => c.accountId)).toEqual(['000000000001', '000000000002', '000000000005']);
  });

  it('normalises the variable name', () => {
    expect(accountEnvVar('dev-pr-12')).toBe('DRAQEN_ACCOUNT_ID_DEV_PR_12');
    expect(accountEnvVar('prod')).toBe('DRAQEN_ACCOUNT_ID_PROD');
  });

  it.each([
    ['no environments', { default: 'dev', environments: {} }, 'at least one environment'],
    ['environments missing', { default: 'dev' }, 'environments: must be an object'],
    ['no default', { environments: one.environments }, 'default: must name'],
    ['default not in the map', { default: 'prod', environments: one.environments }, 'default: must name'],
    ['unknown top-level key', { ...one, extra: 1 }, 'extra: unknown key'],
    ['upper case name', { default: 'Dev', environments: { Dev: { stage: 'dev' } } }, 'invalid environment name'],
    ['underscore name', { default: 'dev_a', environments: { dev_a: { stage: 'dev' } } }, 'invalid environment name'],
    ['entry not an object', { default: 'dev', environments: { dev: 'x' } }, 'dev: must be an object'],
    ['name key inside the entry', { default: 'dev', environments: { dev: { stage: 'dev', name: 'dev' } } }, 'name: unknown key'],
    ['bad stage', { default: 'dev', environments: { dev: { stage: 'qa' } } }, 'dev.stage'],
    ['bad region', { default: 'dev', environments: { dev: { stage: 'dev', primaryRegion: 'x' } } }, 'dev.primaryRegion'],
    ['bad account', { default: 'dev', environments: { dev: { stage: 'dev', accountId: '12' } } }, 'dev.accountId'],
    ['unknown entry key', { default: 'dev', environments: { dev: { stage: 'dev', typo: 1 } } }, 'dev.(root): Unrecognized key'],
  ])('fails loudly: %s', (_n, file, msg) => {
    expect(() => parse(file)).toThrow(ConfigError);
    expect(() => parse(file)).toThrow(msg);
  });

  it('reports every problem of every environment together', () => {
    const file = { default: 'dev', environments: { dev: { stage: 'qa' }, prod: { stage: 'prod', primaryRegion: 'x' } } };
    expect(() => parse(file)).toThrow(/dev\.stage[\s\S]*prod\.primaryRegion/);
  });

  it('rejects a malformed account id from the environment', () => {
    expect(() => parse(one, { DRAQEN_ACCOUNT_ID: 'nope' })).toThrow('dev.accountId');
  });

  it('missing region without defaults', () => {
    expect(() => parse(one, {}, {})).toThrow('dev.primaryRegion');
  });

  it('merges tags key by key: defaults < entry', () => {
    expect(mergeConfig({ tags: { a: '1', b: '1' } }, { tags: { b: '2' } })).toEqual({ tags: { a: '1', b: '2' } });
  });
});

describe('json reading', () => {
  const tmp = (text: string) => {
    const f = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'dq-json-')), 'x.json');
    fs.writeFileSync(f, text);
    return f;
  };

  it('finds duplicate keys at any depth, not equal keys in different objects', () => {
    expect(duplicateKeys('{"a":{"dev":1,"dev":2},"b":{"dev":1},"s":"dev:\\"x\\"","l":[{"k":1},{"k":2}]}')).toEqual(['dev']);
  });

  it('fails loudly on a duplicate environment name', () => {
    expect(() => readJson(tmp('{"environments":{"dev":{},"dev":{}}}'))).toThrow('duplicate key "dev"');
  });

  it('reports the position, never the content', () => {
    let msg = '';
    try {
      readJson(tmp('{"secret-value": oops}'));
    } catch (e) {
      msg = (e as Error).message;
    }
    expect(msg).toMatch(/invalid JSON( at position \d+)?\n?$/);
    expect(msg).not.toMatch(/secret-value|oops/);
  });

  it('rejects a missing file and a non-object', () => {
    expect(() => readJson('/nonexistent/x.json')).toThrow('cannot read the file');
    expect(() => readJson(tmp('[1]'))).toThrow('top level must be an object');
  });
});
