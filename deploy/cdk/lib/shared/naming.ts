import { DraqenConfig } from '../config/schema';

// security, data and compute are empty placeholders; later F27 units add resources to them. messaging is real (F27-I08).
export const STACK_PARTS = ['security', 'data', 'messaging', 'compute'] as const;
// The network stack exists only when the environment has a VPC (networkMode is not none): dbAccess neon creates none.
export const NETWORK_PART = 'network';

const PREFIX = 'dq';

// Names always carry the environment name, so several environments can share one account without a collision.
export function resourceName(c: Pick<DraqenConfig, 'name'>, purpose: string): string {
  return `${PREFIX}-${c.name}-${purpose}`;
}

// The shared prefix of one environment, e.g. dq-dev (the EventBridge Scheduler group name).
export const envPrefix = (c: Pick<DraqenConfig, 'name'>): string => `${PREFIX}-${c.name}`;

export function stackNames(c: Pick<DraqenConfig, 'name' | 'stackLayout' | 'networkMode'>): string[] {
  if (c.stackLayout === 'single') return [resourceName(c, 'all')];
  const parts: string[] = c.networkMode === 'none' ? [...STACK_PARTS] : [NETWORK_PART, ...STACK_PARTS];
  return parts.map((p) => resourceName(c, p));
}
