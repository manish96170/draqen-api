import { DraqenConfig } from '../config/schema';

// data and compute are empty placeholders; later F27 units add resources to them. messaging (F27-I08) and storage (F27-I07) are real.
export const STACK_PARTS = ['security', 'storage', 'data', 'messaging', 'compute'] as const;
// The network stack exists only when the environment has a VPC (networkMode is not none): dbAccess neon creates none.
export const NETWORK_PART = 'network';
// The migrate stack exists only with a database in the account (dbAccess rds and rds-proxy); neon has no migrate function yet (F27-I70).
export const MIGRATE_PART = 'migrate';

const PREFIX = 'dq';

// Names always carry the environment name, so several environments can share one account without a collision.
export function resourceName(c: Pick<DraqenConfig, 'name'>, purpose: string): string {
  return `${PREFIX}-${c.name}-${purpose}`;
}

// The shared prefix of one environment, e.g. dq-dev (the EventBridge Scheduler group name).
export const envPrefix = (c: Pick<DraqenConfig, 'name'>): string => `${PREFIX}-${c.name}`;

export function stackNames(c: Pick<DraqenConfig, 'name' | 'stackLayout' | 'networkMode' | 'dbAccess'>): string[] {
  if (c.stackLayout === 'single') return [resourceName(c, 'all')];
  const parts: string[] = c.networkMode === 'none' ? [...STACK_PARTS] : [NETWORK_PART, ...STACK_PARTS];
  if (c.dbAccess !== 'neon' && c.networkMode !== 'none') parts.push(MIGRATE_PART);
  return parts.map((p) => resourceName(c, p));
}
