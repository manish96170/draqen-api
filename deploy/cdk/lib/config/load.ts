import * as fs from 'fs';
import * as path from 'path';
import { ConfigError, DraqenConfig, STAGES, parseConfig, validateEnvironmentSet, AccountLayout } from './schema';

type Raw = Record<string, unknown>;
export type Env = Record<string, string | undefined>;

const isObject = (v: unknown): v is Raw => typeof v === 'object' && v !== null && !Array.isArray(v);

// Merge order, lowest to highest: cdk.json defaults < config/<stage>.json < -c flags. tags merge key by key.
export function mergeConfig(defaults: Raw, stageFile: Raw, cli: Raw): Raw {
  const out: Raw = {};
  for (const layer of [defaults, stageFile, cli]) {
    for (const [k, v] of Object.entries(layer)) {
      if (v === undefined) continue;
      out[k] = k === 'tags' && isObject(v) && isObject(out[k]) ? { ...(out[k] as Raw), ...v } : v;
    }
  }
  return out;
}

// -c flags are strings. Only these keys are read, so unrelated CDK context never reaches the schema.
export function cliOverrides(get: (key: string) => unknown): Raw {
  const out: Raw = {};
  for (const k of ['stage', 'accountId', 'primaryRegion', 'stackLayout']) {
    const v = get(k);
    if (v !== undefined) out[k] = String(v);
  }
  const sec = get('secondaryRegions');
  if (sec !== undefined) out.secondaryRegions = String(sec) === '' ? [] : String(sec).split(',');
  return out;
}

// No AWS call: CDK_DEFAULT_ACCOUNT is not used because the CLI resolves it with STS.
function accountFromEnv(stage: string, env: Env): string | undefined {
  return env[`DRAQEN_ACCOUNT_ID_${stage.toUpperCase()}`] || env.DRAQEN_ACCOUNT_ID || undefined;
}

function readJson(file: string): Raw {
  let parsed: unknown;
  try {
    parsed = JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch (e) {
    throw new ConfigError(file, [`cannot read JSON: ${(e as Error).message}`]);
  }
  if (!isObject(parsed)) throw new ConfigError(file, ['top level must be an object']);
  return parsed;
}

export function loadDefaults(cdkJson: string): Raw {
  const ctx = readJson(cdkJson).context;
  const d = isObject(ctx) ? ctx.draqenDefaults : undefined;
  return isObject(d) ? d : {};
}

export interface LoadOptions {
  root: string; // deploy/cdk
  cli: Raw; // from cliOverrides
  env: Env;
}

export function loadConfig(opts: LoadOptions): DraqenConfig {
  const stage = opts.cli.stage;
  if (typeof stage !== 'string' || !(STAGES as readonly string[]).includes(stage)) {
    throw new ConfigError('-c stage', [`stage is required and must be one of ${STAGES.join(', ')} (use -c stage=dev)`]);
  }
  const file = path.join(opts.root, 'config', `${stage}.json`);
  const fileCfg = readJson(file);
  if (fileCfg.stage !== undefined && fileCfg.stage !== stage) {
    throw new ConfigError(file, [`stage "${String(fileCfg.stage)}" does not match the file name ${stage}`]);
  }
  const merged = mergeConfig(loadDefaults(path.join(opts.root, 'cdk.json')), fileCfg, opts.cli);
  merged.accountId ??= accountFromEnv(stage, opts.env);
  return parseConfig(merged, `${stage} (${path.relative(opts.root, file)})`);
}

// Every config/<stage>.json with defaults applied: the environment-to-account map.
export function loadAllEnvironments(root: string, env: Env = {}): { configs: DraqenConfig[]; layout: AccountLayout } {
  const configs = STAGES.filter((s) => fs.existsSync(path.join(root, 'config', `${s}.json`))).map((stage) =>
    loadConfig({ root, cli: { stage }, env }),
  );
  return { configs, layout: validateEnvironmentSet(configs) };
}
