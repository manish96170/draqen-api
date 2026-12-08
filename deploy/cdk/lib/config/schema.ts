import { z } from 'zod';

export const STAGES = ['dev', 'staging', 'prod'] as const;
export const STACK_LAYOUTS = ['split', 'single'] as const;

export type Stage = (typeof STAGES)[number];
export type StackLayout = (typeof STACK_LAYOUTS)[number];

export const NAME_RE = /^[a-z](?:[a-z0-9-]{0,18}[a-z0-9])?$/;
const region = z.string().regex(/^[a-z]{2}(-[a-z]+)+-\d$/, 'must look like us-west-2');
const accountId = z.string().regex(/^\d{12}$/, 'must be exactly 12 digits');
// aws: is reserved by CloudFormation in any case, dq: by this project (teardown tooling trusts dq:*).
const TAG_KEY_RE = /^(?!(?:aws|dq):)[a-z0-9_.:/=+@-]{1,128}$/i;

// One resolved environment. Unknown keys fail (strictObject). accountId is optional: it is never a repo value.
export const configSchema = z
  .strictObject({
    name: z.string().regex(NAME_RE, 'must be lowercase letters, digits and hyphens, start with a letter, 20 characters at most'),
    stage: z.enum(STAGES),
    accountId: accountId.optional(),
    primaryRegion: region,
    secondaryRegions: z.array(region).default([]),
    stackLayout: z.enum(STACK_LAYOUTS).default('split'),
    tags: z.record(z.string(), z.string().max(256)).default({}),
  })
  .superRefine((c, ctx) => {
    for (const k of Object.keys(c.tags)) {
      if (!TAG_KEY_RE.test(k)) ctx.addIssue({ code: 'custom', path: ['tags', k], message: 'tag key is invalid, or uses the reserved prefix aws: or dq: (any case)' });
    }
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

export type Checked = { ok: true; data: DraqenConfig } | { ok: false; issues: string[] };

export function checkConfig(raw: unknown): Checked {
  const r = configSchema.safeParse(raw);
  if (r.success) return { ok: true, data: r.data };
  return { ok: false, issues: r.error.issues.map((i) => `${i.path.length ? i.path.join('.') : '(root)'}: ${i.message}`) };
}

export function parseConfig(raw: unknown, source: string): DraqenConfig {
  const r = checkConfig(raw);
  if (r.ok) return r.data;
  throw new ConfigError(source, r.issues);
}

export type AccountLayout = 'single-account' | 'multi-account';

// The environment-to-account map as a whole: names are unique; one distinct account (or none set) is single-account.
export function validateEnvironmentSet(envs: DraqenConfig[]): AccountLayout {
  const seen = new Set<string>();
  const problems: string[] = [];
  for (const e of envs) {
    if (seen.has(e.name)) problems.push(`duplicate environment ${e.name}`);
    seen.add(e.name);
  }
  if (!envs.length) problems.push('at least one environment is required');
  if (problems.length) throw new ConfigError('environment set', problems);
  return new Set(envs.map((e) => e.accountId ?? 'unset')).size > 1 ? 'multi-account' : 'single-account';
}
