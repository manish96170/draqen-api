import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { App } from 'aws-cdk-lib';
import { buildStacks } from '../lib/app';
import { cliOverrides, loadConfigs } from '../lib/config/load';
import { DraqenConfig } from '../lib/config/schema';
import { removalPolicyFor } from '../lib/shared/removal';

const ROOT = path.join(__dirname, '..');
const FAKE = '000000000000';

function configs(cli: Record<string, string>, env: Record<string, string> = {}): DraqenConfig[] {
  return loadConfigs({ root: ROOT, env, cli: cliOverrides((k) => cli[k]) });
}

function synth(cs: DraqenConfig[]) {
  const outdir = fs.mkdtempSync(path.join(os.tmpdir(), 'dq-synth-'));
  const app = new App({ outdir, context: { 'aws:cdk:version-reporting': false } });
  cs.forEach((c) => buildStacks(app, c));
  return { asm: app.synth(), outdir };
}

const names = (cs: DraqenConfig[]) => synth(cs).asm.stacks.map((s) => s.stackName).sort();

describe('synth', () => {
  it('produces stacks named dq-<env>-*, empty except security, storage and messaging', () => {
    const { asm } = synth(configs({ env: 'dev' }));
    expect(asm.stacks.map((s) => s.stackName).sort()).toEqual(['dq-dev-compute', 'dq-dev-data', 'dq-dev-messaging', 'dq-dev-security', 'dq-dev-storage']);
    for (const s of asm.stacks) {
      if (!/-(security|storage|messaging)$/.test(s.stackName)) expect(Object.keys(s.template.Resources ?? {})).toEqual([]);
      expect(s.tags).toMatchObject({ 'dq:app': 'draqen', 'dq:env': 'dev', 'dq:stage': 'dev', 'dq:layout': 'split', owner: 'draqen' });
    }
  });

  it('the row command (-c stage=dev) and the default selection give the same stacks', () => {
    expect(names(configs({ stage: 'dev' }))).toEqual(names(configs({})));
  });

  it('single layout makes one stack per environment', () => {
    expect(names(configs({ env: 'prod', stackLayout: 'single' }))).toEqual(['dq-prod-all']);
  });

  it('is environment-agnostic without an account and pinned with one', () => {
    expect(synth(configs({})).asm.stacks[0].environment.account).toBe('unknown-account');
    expect(synth(configs({}, { DRAQEN_ACCOUNT_ID: FAKE })).asm.stacks[0].environment).toMatchObject({ account: FAKE, region: 'us-west-2' });
  });

  it('all environments in one account do not collide', () => {
    const n = names(configs({ env: 'all' }, { DRAQEN_ACCOUNT_ID: FAKE }));
    expect(n).toHaveLength(15);
    expect(new Set(n).size).toBe(15);
  });

  it('multi-account: each environment is pinned to its own account', () => {
    const env = { DRAQEN_ACCOUNT_ID_DEV: '000000000001', DRAQEN_ACCOUNT_ID_STAGING: '000000000002', DRAQEN_ACCOUNT_ID_PROD: '000000000003' };
    const accounts = synth(configs({ env: 'all' }, env)).asm.stacks.map((s) => `${s.stackName.split('-')[1]}:${s.environment.account}`);
    expect(new Set(accounts)).toEqual(new Set(['dev:000000000001', 'staging:000000000002', 'prod:000000000003']));
  });

  it('is deterministic', () => {
    const read = (dir: string) =>
      fs.readdirSync(dir).filter((f) => f.endsWith('.template.json')).sort().map((f) => fs.readFileSync(path.join(dir, f), 'utf8'));
    const a = read(synth(configs({ env: 'staging' })).outdir);
    expect(a).toHaveLength(5);
    expect(a).toEqual(read(synth(configs({ env: 'staging' })).outdir));
  });

  it('retains stateful resources outside dev', () => {
    expect(removalPolicyFor('dev')).toBe('destroy');
    expect(removalPolicyFor('prod')).toBe('retain');
  });
});
