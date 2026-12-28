import * as path from 'path';
import { Env, Environments, mergeConfig, parseEnvironments } from './environments';
import { isObject, Raw, readJson } from './json';
import { ConfigError, DraqenConfig, parseConfig } from './schema';

export type { Env } from './environments';

export interface Cli {
  select?: string; // -c env=<name> (or -c stage=<name>), "all", or unset for the default environment
  overrides: Raw;
}

// -c flags are strings. Only these keys are read, so unrelated CDK context never reaches the schema.
export function cliOverrides(get: (key: string) => unknown): Cli {
  const str = (k: string): string | undefined => (get(k) === undefined ? undefined : String(get(k)));
  const [env, stage] = [str('env'), str('stage')];
  if (env !== undefined && stage !== undefined && env !== stage) {
    throw new ConfigError('-c', [`env=${env} and stage=${stage} disagree: stage is an alias of env, pass one`]);
  }
  const overrides: Raw = {};
  for (const k of ['accountId', 'primaryRegion', 'stackLayout']) {
    const v = str(k);
    if (v !== undefined) overrides[k] = v;
  }
  const features: Raw = {};
  for (const k of ['collab', 'push']) {
    const v = str(`features.${k}`);
    if (v !== undefined) features[k] = v;
  }
  if (Object.keys(features).length) overrides.features = features;
  const sec = str('secondaryRegions');
  if (sec !== undefined) overrides.secondaryRegions = sec === '' ? [] : sec.split(',');
  return { select: env ?? stage, overrides };
}

export function loadDefaults(cdkJson: string): Raw {
  const ctx = readJson(cdkJson).context;
  const d = isObject(ctx) ? ctx.draqenDefaults : undefined;
  return isObject(d) ? d : {};
}

export function loadEnvironments(root: string, env: Env): Environments {
  const file = path.join(root, 'config', 'environments.json');
  return parseEnvironments(readJson(file), loadDefaults(path.join(root, 'cdk.json')), env, 'config/environments.json');
}

// The environments to synthesize. Flags apply to one environment, never to "all".
export function selectConfigs(map: Environments, cli: Cli): DraqenConfig[] {
  const name = cli.select ?? map.default;
  if (name === 'all') {
    if (Object.keys(cli.overrides).length) throw new ConfigError('-c', ['accountId, primaryRegion, stackLayout, secondaryRegions and features.* cannot be combined with env=all']);
    return map.configs;
  }
  const found = map.configs.find((c) => c.name === name);
  if (!found) throw new ConfigError('-c env', [`unknown environment "${name}" (known: ${map.configs.map((c) => c.name).join(', ')}, or all)`]);
  return [parseConfig(mergeConfig(found, cli.overrides), `environment ${name} with -c flags`)];
}

export function loadConfigs(opts: { root: string; cli: Cli; env: Env }): DraqenConfig[] {
  return selectConfigs(loadEnvironments(opts.root, opts.env), opts.cli);
}
