import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { App } from 'aws-cdk-lib';
import { buildStacks } from '../lib/app';
import { cliOverrides, loadConfig } from '../lib/config/load';
import { removalPolicyFor } from '../lib/shared/removal';
import { DraqenConfig } from '../lib/config/schema';

const ROOT = path.join(__dirname, '..');
const FAKE = '000000000000';

function config(cli: Record<string, string>, env: Record<string, string> = {}): DraqenConfig {
  return loadConfig({ root: ROOT, env, cli: cliOverrides((k) => cli[k]) });
}

function synth(c: DraqenConfig) {
  const outdir = fs.mkdtempSync(path.join(os.tmpdir(), 'dq-synth-'));
  const app = new App({ outdir, context: { 'aws:cdk:version-reporting': false } });
  buildStacks(app, c);
  const asm = app.synth();
  return { asm, outdir };
}

describe('synth', () => {
  it('produces empty stacks named dq-<stage>-* with no resources', () => {
    const { asm } = synth(config({ stage: 'dev' }));
    expect(asm.stacks.map((s) => s.stackName).sort()).toEqual(['dq-dev-compute', 'dq-dev-data', 'dq-dev-security']);
    for (const s of asm.stacks) {
      expect(Object.keys(s.template.Resources ?? {})).toEqual([]);
      expect(s.tags).toMatchObject({ 'dq:app': 'draqen', 'dq:stage': 'dev', 'dq:layout': 'split', owner: 'draqen' });
    }
  });

  it('single layout makes one stack', () => {
    const { asm } = synth(config({ stage: 'prod', stackLayout: 'single' }));
    expect(asm.stacks.map((s) => s.stackName)).toEqual(['dq-prod-all']);
  });

  it('is environment-agnostic without an account and pinned with one', () => {
    expect(synth(config({ stage: 'dev' })).asm.stacks[0].environment.account).toBe('unknown-account');
    const pinned = synth(config({ stage: 'dev' }, { DRAQEN_ACCOUNT_ID: FAKE })).asm.stacks[0].environment;
    expect(pinned).toMatchObject({ account: FAKE, region: 'us-west-2' });
  });

  it('three stages share one account without name collisions', () => {
    const env = { DRAQEN_ACCOUNT_ID: FAKE };
    const names = ['dev', 'staging', 'prod'].flatMap((stage) => synth(config({ stage }, env)).asm.stacks.map((s) => s.stackName));
    expect(new Set(names).size).toBe(names.length);
  });

  it('is deterministic', () => {
    const read = (dir: string) =>
      fs.readdirSync(dir).filter((f) => f.endsWith('.template.json')).sort().map((f) => fs.readFileSync(path.join(dir, f), 'utf8'));
    const a = read(synth(config({ stage: 'staging' })).outdir);
    const b = read(synth(config({ stage: 'staging' })).outdir);
    expect(a.length).toBe(3);
    expect(a).toEqual(b);
  });

  it('retains stateful resources outside dev', () => {
    expect(removalPolicyFor('dev')).toBe('destroy');
    expect(removalPolicyFor('prod')).toBe('retain');
  });
});
