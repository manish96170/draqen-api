import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { cliOverrides, loadAllEnvironments, loadConfig, mergeConfig } from '../lib/config/load';

const ROOT = path.join(__dirname, '..');
const FAKE = '000000000000';

function tmpRoot(cdkContext: object, files: Record<string, object>): string {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'dq-cdk-'));
  fs.mkdirSync(path.join(root, 'config'));
  fs.writeFileSync(path.join(root, 'cdk.json'), JSON.stringify({ context: { draqenDefaults: cdkContext } }));
  for (const [n, v] of Object.entries(files)) fs.writeFileSync(path.join(root, 'config', `${n}.json`), JSON.stringify(v));
  return root;
}

describe('merge order: cdk.json < config/<stage>.json < -c', () => {
  it('higher layers win, tags merge key by key', () => {
    const m = mergeConfig(
      { primaryRegion: 'a', stackLayout: 'split', tags: { x: '1', y: '1' } },
      { primaryRegion: 'b', tags: { y: '2' } },
      { primaryRegion: 'c' },
    );
    expect(m).toEqual({ primaryRegion: 'c', stackLayout: 'split', tags: { x: '1', y: '2' } });
  });

  it('applies through loadConfig', () => {
    const root = tmpRoot({ primaryRegion: 'us-west-2', stackLayout: 'split' }, { dev: { stage: 'dev', primaryRegion: 'eu-west-1' } });
    const get = (cli: object) => loadConfig({ root, env: {}, cli: cliOverrides((k) => (cli as Record<string, unknown>)[k]) });
    expect(get({ stage: 'dev' }).primaryRegion).toBe('eu-west-1');
    expect(get({ stage: 'dev', primaryRegion: 'ap-south-1' }).primaryRegion).toBe('ap-south-1');
    expect(get({ stage: 'dev', stackLayout: 'single' }).stackLayout).toBe('single');
  });

  it('only reads known -c keys and splits secondaryRegions', () => {
    const o = cliOverrides((k) => ({ stage: 'dev', other: 'x', secondaryRegions: 'us-east-1,eu-west-1' })[k as 'stage']);
    expect(o).toEqual({ stage: 'dev', secondaryRegions: ['us-east-1', 'eu-west-1'] });
  });
});

describe('loadConfig', () => {
  it('requires a valid stage', () => {
    expect(() => loadConfig({ root: ROOT, env: {}, cli: {} })).toThrow('use -c stage=dev');
    expect(() => loadConfig({ root: ROOT, env: {}, cli: { stage: 'qa' } })).toThrow('stage is required');
  });
  it('fails on a missing region', () => {
    const root = tmpRoot({}, { dev: { stage: 'dev' } });
    expect(() => loadConfig({ root, env: {}, cli: { stage: 'dev' } })).toThrow('primaryRegion');
  });
  it('fails on an unknown key in the stage file', () => {
    const root = tmpRoot({ primaryRegion: 'us-west-2' }, { dev: { stage: 'dev', typo: true } });
    expect(() => loadConfig({ root, env: {}, cli: { stage: 'dev' } })).toThrow('typo');
  });
  it('fails when the file stage differs from its name', () => {
    const root = tmpRoot({ primaryRegion: 'us-west-2' }, { dev: { stage: 'prod' } });
    expect(() => loadConfig({ root, env: {}, cli: { stage: 'dev' } })).toThrow('does not match');
  });
  it('takes the account from the environment: per stage first, then the shared one', () => {
    const env = { DRAQEN_ACCOUNT_ID: FAKE, DRAQEN_ACCOUNT_ID_PROD: '000000000009' };
    expect(loadConfig({ root: ROOT, env, cli: { stage: 'dev' } }).accountId).toBe(FAKE);
    expect(loadConfig({ root: ROOT, env, cli: { stage: 'prod' } }).accountId).toBe('000000000009');
    expect(loadConfig({ root: ROOT, env: {}, cli: { stage: 'dev' } }).accountId).toBeUndefined();
  });
  it('rejects a malformed account id from the environment', () => {
    expect(() => loadConfig({ root: ROOT, env: { DRAQEN_ACCOUNT_ID: 'nope' }, cli: { stage: 'dev' } })).toThrow('accountId');
  });
});

describe('shipped config', () => {
  it('has dev, staging and prod and defaults to one account', () => {
    const r = loadAllEnvironments(ROOT);
    expect(r.configs.map((c) => c.stage)).toEqual(['dev', 'staging', 'prod']);
    expect(r.layout).toBe('single-account');
  });
  it('is multi-account when the environment names several accounts', () => {
    const env = { DRAQEN_ACCOUNT_ID_DEV: '000000000001', DRAQEN_ACCOUNT_ID_STAGING: '000000000002', DRAQEN_ACCOUNT_ID_PROD: '000000000003' };
    expect(loadAllEnvironments(ROOT, env).layout).toBe('multi-account');
  });
});
