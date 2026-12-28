import { z } from 'zod';
import { featuresInput, featuresProblems, resolveFeatures } from './features';

export const STAGES = ['dev', 'staging', 'prod'] as const;
export const STACK_LAYOUTS = ['split', 'single'] as const;
export const BACKUP_PROFILES = ['standard', 'ha'] as const;
export const KMS_MODES = ['cmk', 'aws-managed'] as const;

export const DB_ACCESS = ['neon', 'rds', 'rds-proxy'] as const;
// F27 section 4.2 lists more modes (vpc-privatelink, vpc-nat-gateway, vpc-endpoints); they come with the units that build them.
export const NETWORK_MODES = ['none', 'vpc-nat-instance'] as const;

export type Stage = (typeof STAGES)[number];
export type StackLayout = (typeof STACK_LAYOUTS)[number];
export type DbAccess = (typeof DB_ACCESS)[number];
export type NetworkMode = (typeof NETWORK_MODES)[number];
export type BackupProfile = (typeof BACKUP_PROFILES)[number];
export type KmsMode = (typeof KMS_MODES)[number];

export const NAME_RE = /^[a-z](?:[a-z0-9-]{0,18}[a-z0-9])?$/;
const region = z.string().regex(/^[a-z]{2}(-[a-z]+)+-\d$/, 'must look like us-west-2');
const accountId = z.string().regex(/^\d{12}$/, 'must be exactly 12 digits');
// GitHub owner/name: no wildcard can pass, because the value goes into the OIDC sub condition of the CI deploy role.
const REPO_RE = /^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})\/[A-Za-z0-9._-]{1,100}$/;
const DEFAULT_VPC_CIDR = '10.0.0.0/20';

// RFC 1918 IPv4 block, network address aligned to its prefix, /16 to /20 (the three tiers in two AZs need a /20 at least).
export function vpcCidrProblem(v: string): string | undefined {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\/(\d{1,2})$/.exec(v);
  if (!m) return 'must be an IPv4 CIDR such as 10.0.0.0/20';
  const o = m.slice(1, 5).map(Number);
  const prefix = Number(m[5]);
  if (o.some((n) => n > 255)) return 'octets must be 0-255';
  if (prefix < 16 || prefix > 20) return 'prefix must be between /16 and /20';
  const n = (((o[0] << 24) | (o[1] << 16) | (o[2] << 8) | o[3]) >>> 0);
  if ((n & (0xffffffff >>> prefix)) !== 0) return 'host bits must be zero (use the network address)';
  const private10 = o[0] === 10;
  const private172 = o[0] === 172 && o[1] >= 16 && o[1] <= 31;
  const private192 = o[0] === 192 && o[1] === 168;
  return private10 || private172 || private192 ? undefined : 'must be a private (RFC 1918) range';
}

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
    // Browser origins allowed by the files bucket CORS rule (UI origins and host dashboard origins). https only, no wildcard, no path.
    corsOrigins: z.array(z.string().max(253).regex(/^https:\/\/[A-Za-z0-9.-]+(?::\d{1,5})?$/, 'must be an https origin without path or wildcard')).max(20).default([]),
    // F27 section 4.2: neon (default) creates no VPC; rds and rds-proxy need one.
    dbAccess: z.enum(DB_ACCESS).default('neon'),
    // Unset: none with neon, vpc-nat-instance with rds and rds-proxy.
    networkMode: z.enum(NETWORK_MODES).optional(),
    // RULE-14: a NAT instance with neon (fixed egress IP) must be asked for explicitly.
    forceVpc: z.boolean().default(false),
    vpcCidr: z.string().default(DEFAULT_VPC_CIDR),
    // RDS settings (F27 section 4.2), used only with dbAccess rds and rds-proxy. Unset: t4g.small, 50 GB, standard, 40 (defaults live in lib/constructs/db-access.ts).
    dbInstanceClass: z.string().regex(/^(?:db\.)?[a-z][a-z0-9]*\.[a-z0-9]+$/, 'must be an instance class such as t4g.small').optional(),
    dbStorageGb: z.number().int().min(20).max(4000).optional(),
    // standard: single-AZ, backups 7 d. ha: Multi-AZ, backups 14 d (F27 11.1).
    backupProfile: z.enum(BACKUP_PROFILES).optional(),
    // Reserved concurrency of the api function: an input of the connection budget check (F27 10.3).
    apiReservedConcurrency: z.number().int().min(1).max(1000).optional(),
    // Pins the NAT instance AMI (an arm64 image of Amazon Linux 2023 in primaryRegion). Unset: the latest AL2023 arm64 SSM parameter, resolved at deploy time.
    // Directory (relative to the repository root, no ..) with the built migrate function: the arm64 `bootstrap` binary, db/migrations and deploy/sql.
    // Env var DRAQEN_MIGRATE_ASSET_DIR fills it when unset. Needed whenever the migrate stack exists (dbAccess rds and rds-proxy).
    migrateAssetDir: z.string().min(1).max(200).regex(/^(?!\/)(?!.*(?:^|\/)\.\.(?:\/|$))[A-Za-z0-9._\/-]+$/, 'must be a relative path without .. (for example bin/migrate)').optional(),
    ...featuresInput,
    natAmi: z.string().regex(/^ami-[0-9a-f]{8}(?:[0-9a-f]{9})?$/, 'must be an AMI id such as ami-0123456789abcdef0').optional(),
  })
  .superRefine((c, ctx) => {
    const bad = vpcCidrProblem(c.vpcCidr);
    if (bad) ctx.addIssue({ code: 'custom', path: ['vpcCidr'], message: bad });
    const mode = c.networkMode ?? (c.dbAccess === 'neon' ? 'none' : 'vpc-nat-instance');
    if (c.dbAccess === 'neon' && mode !== 'none' && !c.forceVpc) {
      ctx.addIssue({ code: 'custom', path: ['networkMode'], message: 'dbAccess neon creates no VPC: a NAT instance needs forceVpc true (RULE-14)' });
    }
    if (c.dbAccess !== 'neon' && mode === 'none') {
      ctx.addIssue({ code: 'custom', path: ['networkMode'], message: 'dbAccess rds and rds-proxy need a VPC: networkMode none is not allowed (RULE-14)' });
    }
    if (c.forceVpc && !(c.dbAccess === 'neon' && mode !== 'none')) {
      ctx.addIssue({ code: 'custom', path: ['forceVpc'], message: 'forceVpc applies only to dbAccess neon with a VPC networkMode' });
    }
    for (const p of featuresProblems(c)) ctx.addIssue({ code: 'custom', ...p });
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
  .transform(({ pushTransport: _alias, ...c }) => ({
    ...c,
    features: resolveFeatures({ features: c.features, pushTransport: _alias }),
    kmsMode: c.kmsMode ?? (c.stage === 'prod' ? ('cmk' as const) : ('aws-managed' as const)),
    networkMode: c.networkMode ?? (c.dbAccess === 'neon' ? ('none' as const) : ('vpc-nat-instance' as const)),
  }));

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
