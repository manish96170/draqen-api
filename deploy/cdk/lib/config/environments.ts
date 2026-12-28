import { isObject, Raw } from './json';
import { AccountLayout, checkConfig, ConfigError, DraqenConfig, NAME_RE, validateEnvironmentSet } from './schema';

export type Env = Record<string, string | undefined>;

export interface Environments {
  default: string;
  configs: DraqenConfig[]; // in file order
  accountLayout: AccountLayout;
}

// Merge order, lowest to highest: cdk.json defaults < the environment entry < -c flags. tags merge key by key.
export function mergeConfig(...layers: Raw[]): Raw {
  const out: Raw = {};
  for (const layer of layers) {
    for (const [k, v] of Object.entries(layer)) {
      if (v === undefined) continue;
      out[k] = (k === 'tags' || k === 'features') && isObject(v) && isObject(out[k]) ? { ...(out[k] as Raw), ...v } : v;
    }
  }
  return out;
}

// dev -> DRAQEN_ACCOUNT_ID_DEV, dev-pr-12 -> DRAQEN_ACCOUNT_ID_DEV_PR_12 (upper case, hyphen to underscore).
export const accountEnvVar = (name: string): string => `DRAQEN_ACCOUNT_ID_${name.toUpperCase().replace(/-/g, '_')}`;

// Account order: the entry's accountId, then DRAQEN_ACCOUNT_ID_<NAME>, then DRAQEN_ACCOUNT_ID for all. No AWS call:
// CDK_DEFAULT_ACCOUNT is not used because the CLI resolves it with STS.
const accountFromEnv = (name: string, env: Env): string | undefined => env[accountEnvVar(name)] || env.DRAQEN_ACCOUNT_ID || undefined;

// Validates the whole map at once: every problem of every environment is reported together.
export function parseEnvironments(file: Raw, defaults: Raw, env: Env, source: string): Environments {
  const problems: string[] = [];
  for (const k of Object.keys(file)) if (k !== 'default' && k !== 'environments') problems.push(`${k}: unknown key`);
  const entries = isObject(file.environments) ? file.environments : undefined;
  if (!entries) problems.push('environments: must be an object (name -> environment)');
  const names = Object.keys(entries ?? {});
  if (entries && !names.length) problems.push('environments: at least one environment is required');
  const def = file.default;
  if (typeof def !== 'string' || !(def in (entries ?? {}))) {
    problems.push(`default: must name one of the environments (${names.join(', ') || 'none'})`);
  }
  const configs: DraqenConfig[] = [];
  for (const name of names) {
    const entry = entries?.[name];
    if (!NAME_RE.test(name)) problems.push(`${name}: invalid environment name (lowercase letters, digits, hyphens, starts with a letter, 20 characters at most)`);
    if (!isObject(entry)) { problems.push(`${name}: must be an object`); continue; }
    if ('name' in entry) { problems.push(`${name}.name: unknown key (the name is the map key)`); continue; }
    const merged = mergeConfig(defaults, entry, { name });
    merged.accountId ??= accountFromEnv(name, env);
    if (merged.migrateAssetDir === undefined && env.DRAQEN_MIGRATE_ASSET_DIR) merged.migrateAssetDir = env.DRAQEN_MIGRATE_ASSET_DIR;
    const r = checkConfig(merged);
    if (r.ok) configs.push(r.data);
    else problems.push(...r.issues.map((i) => `${name}.${i}`));
  }
  if (problems.length) throw new ConfigError(source, problems);
  return { default: def as string, configs, accountLayout: validateEnvironmentSet(configs) };
}
