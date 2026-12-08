import { z } from 'zod';

export const STAGES = ['dev', 'staging', 'prod'] as const;
export const STACK_LAYOUTS = ['split', 'single'] as const;

export type Stage = (typeof STAGES)[number];
export type StackLayout = (typeof STACK_LAYOUTS)[number];

const region = z.string().regex(/^[a-z]{2}(-[a-z]+)+-\d$/, 'must look like us-west-2');
const accountId = z.string().regex(/^\d{12}$/, 'must be exactly 12 digits');
const tagKey = z.string().regex(/^(?!(aws|dq):)[A-Za-z0-9_.:/=+@-]{1,128}$/, 'invalid, or uses the reserved prefix aws: or dq:');

// Unknown keys fail (strictObject). accountId is optional here: load.ts fills it from the environment.
export const configSchema = z
  .strictObject({
    stage: z.enum(STAGES),
    accountId: accountId.optional(),
    primaryRegion: region,
    secondaryRegions: z.array(region).default([]),
    stackLayout: z.enum(STACK_LAYOUTS).default('split'),
    tags: z.record(tagKey, z.string().max(256)).default({}),
  })
  .superRefine((c, ctx) => {
    c.secondaryRegions.forEach((r, i) => {
      const dup = r === c.primaryRegion || c.secondaryRegions.indexOf(r) !== i;
      if (dup) ctx.addIssue({ code: 'custom', path: ['secondaryRegions', i], message: `duplicate region ${r}` });
    });
  });

export type DraqenConfig = z.output<typeof configSchema>;

export class ConfigError extends Error {
  constructor(source: string, issues: string[]) {
    super(`invalid configuration (${source}):\n${issues.map((i) => `  - ${i}`).join('\n')}`);
    this.name = 'ConfigError';
  }
}

export function parseConfig(raw: unknown, source: string): DraqenConfig {
  const r = configSchema.safeParse(raw);
  if (r.success) return r.data;
  throw new ConfigError(
    source,
    r.error.issues.map((i) => `${i.path.length ? i.path.join('.') : '(root)'}: ${i.message}`),
  );
}

export type AccountLayout = 'single-account' | 'multi-account';

// A set of environments (the environment-to-account map): one entry per stage, any number of accounts.
export function validateEnvironmentSet(envs: DraqenConfig[]): AccountLayout {
  const seen = new Set<string>();
  const problems: string[] = [];
  for (const e of envs) {
    if (seen.has(e.stage)) problems.push(`duplicate environment ${e.stage}`);
    seen.add(e.stage);
  }
  if (problems.length) throw new ConfigError('environment set', problems);
  const accounts = new Set(envs.map((e) => e.accountId ?? 'unset'));
  return accounts.size > 1 ? 'multi-account' : 'single-account';
}
