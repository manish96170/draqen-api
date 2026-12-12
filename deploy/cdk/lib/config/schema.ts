import { z } from 'zod';

export const STAGES = ['dev', 'staging', 'prod'] as const;
export const STACK_LAYOUTS = ['split', 'single'] as const;
export const KMS_MODES = ['cmk', 'aws-managed'] as const;

export type Stage = (typeof STAGES)[number];
export type StackLayout = (typeof STACK_LAYOUTS)[number];
export type KmsMode = (typeof KMS_MODES)[number];

export const NAME_RE = /^[a-z](?:[a-z0-9-]{0,18}[a-z0-9])?$/;
const region = z.string().regex(/^[a-z]{2}(-[a-z]+)+-\d$/, 'must look like us-west-2');
const accountId = z.string().regex(/^\d{12}$/, 'must be exactly 12 digits');
// GitHub owner/name: no wildcard can pass, because the value goes into the OIDC sub condition of the CI deploy role.
const REPO_RE = /^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})\/[A-Za-z0-9._-]{1,100}$/;
const ALARM_EMAIL_RE = /^[^\s@*]+@[^\s@*]+\.[^\s@*]+$/;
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
    // prod cmk, else aws-managed (F27 section 5): a CMK costs about 1 USD a month.
    kmsMode: z.enum(KMS_MODES).optional(),
    alarmEmails: z.array(z.string().max(254).regex(ALARM_EMAIL_RE, 'must be an email address')).default([]),
    // GitHub repository (owner/name) allowed to assume the CI deploy role. Unset: no CI role is created.
    ciRepository: z.string().regex(REPO_RE, 'must be owner/name, without wildcards').optional(),
    // An OIDC provider for token.actions.githubusercontent.com exists once per account: set this on all but one environment of a shared account.
    ciOidcProviderArn: z.string().regex(/^arn:aws:iam::\d{12}:oidc-provider\/token\.actions\.githubusercontent\.com$/, 'must be the ARN of the GitHub Actions OIDC provider').optional(),
  })
  .superRefine((c, ctx) => {
    for (const k of Object.keys(c.tags)) {
      if (!TAG_KEY_RE.test(k)) ctx.addIssue({ code: 'custom', path: ['tags', k], message: 'tag key is invalid, or uses the reserved prefix aws: or dq: (any case)' });
    }
    if (new Set(c.alarmEmails.map((e) => e.toLowerCase())).size !== c.alarmEmails.length) {
      ctx.addIssue({ code: 'custom', path: ['alarmEmails'], message: 'duplicate email' });
    }
    c.secondaryRegions.forEach((r, i) => {
      const dup = r === c.primaryRegion || c.secondaryRegions.indexOf(r) !== i;
      if (dup) ctx.addIssue({ code: 'custom', path: ['secondaryRegions', i], message: `duplicate region ${r}` });
    });
  })
  .transform((c) => ({ ...c, kmsMode: c.kmsMode ?? (c.stage === 'prod' ? ('cmk' as const) : ('aws-managed' as const)) }));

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
