import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { cliOverrides, loadConfigs, loadEnvironments, selectConfigs } from '../lib/config/load';

const ROOT = path.join(__dirname, '..');
const flags = (o: Record<string, unknown>) => cliOverrides((k) => o[k]);

function tmpRoot(defaults: object, environments: object, def = 'dev'): string {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'dq-cdk-'));
  fs.mkdirSync(path.join(root, 'config'));
  fs.writeFileSync(path.join(root, 'cdk.json'), JSON.stringify({ context: { draqenDefaults: defaults } }));
  fs.writeFileSync(path.join(root, 'config', 'environments.json'), JSON.stringify({ default: def, environments }));
  return root;
}

describe('merge order: cdk.json < environment entry < -c', () => {
  const root = tmpRoot({ primaryRegion: 'us-west-2', stackLayout: 'split' }, { dev: { stage: 'dev', primaryRegion: 'eu-west-1' } });
  const get = (o: Record<string, unknown>) => loadConfigs({ root, env: {}, cli: flags(o) })[0];

  it('higher layers win', () => {
    expect(get({}).primaryRegion).toBe('eu-west-1');
    expect(get({ primaryRegion: 'ap-south-1' }).primaryRegion).toBe('ap-south-1');
    expect(get({ stackLayout: 'single' }).stackLayout).toBe('single');
  });

  it('only reads known -c keys and splits secondaryRegions', () => {
    const c = flags({ env: 'dev', other: 'x', secondaryRegions: 'us-east-1,eu-west-1' });
    expect(c).toEqual({ select: 'dev', overrides: { secondaryRegions: ['us-east-1', 'eu-west-1'] } });
  });

  it('-c flags are validated', () => {
    expect(() => get({ accountId: 'abc' })).toThrow('accountId');
  });
});

describe('selection', () => {
  const map = loadEnvironments(ROOT, {});

  it('uses the default environment when nothing is selected', () => {
    expect(selectConfigs(map, flags({})).map((c) => c.name)).toEqual(['dev']);
  });
  it('selects by env or by its alias stage; both may be given when equal', () => {
    expect(selectConfigs(map, flags({ env: 'prod' }))[0].name).toBe('prod');
    expect(selectConfigs(map, flags({ stage: 'staging' }))[0].name).toBe('staging');
    expect(flags({ env: 'dev', stage: 'dev' }).select).toBe('dev');
    expect(() => flags({ env: 'dev', stage: 'prod' })).toThrow('disagree');
  });
  it('rejects an unknown environment and lists the known ones', () => {
    expect(() => selectConfigs(map, flags({ env: 'qa' }))).toThrow(/unknown environment "qa" \(known: dev, staging, prod/);
  });
  it('env=all selects every environment but takes no flags', () => {
    expect(selectConfigs(map, flags({ env: 'all' }))).toHaveLength(3);
    expect(() => selectConfigs(map, flags({ env: 'all', accountId: '000000000000' }))).toThrow('env=all');
  });
});

describe('shipped config', () => {
  it('has dev, staging and prod and defaults to one account', () => {
    const m = loadEnvironments(ROOT, {});
    expect(m.configs.map((c) => c.name)).toEqual(['dev', 'staging', 'prod']);
    expect(m.default).toBe('dev');
    expect(m.accountLayout).toBe('single-account');
  });
  it('is multi-account when the environment names several accounts', () => {
    const env = { DRAQEN_ACCOUNT_ID_DEV: '000000000001', DRAQEN_ACCOUNT_ID_STAGING: '000000000002', DRAQEN_ACCOUNT_ID_PROD: '000000000003' };
    expect(loadEnvironments(ROOT, env).accountLayout).toBe('multi-account');
  });
  it('one shared account keeps single-account', () => {
    expect(loadEnvironments(ROOT, { DRAQEN_ACCOUNT_ID: '000000000000' }).accountLayout).toBe('single-account');
  });
});
