import { DraqenConfig } from '../config/schema';

// Empty placeholders; later F27 units add resources to these stacks (security-stack, data-stack, compute-stack ...).
export const STACK_PARTS = ['security', 'data', 'compute'] as const;

const PREFIX = 'dq';

// Names always carry the environment name, so several environments can share one account without a collision.
export function resourceName(c: Pick<DraqenConfig, 'name'>, purpose: string): string {
  return `${PREFIX}-${c.name}-${purpose}`;
}

export function stackNames(c: Pick<DraqenConfig, 'name' | 'stackLayout'>): string[] {
  return c.stackLayout === 'single' ? [resourceName(c, 'all')] : STACK_PARTS.map((p) => resourceName(c, p));
}
