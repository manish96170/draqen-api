import { DraqenConfig } from '../config/schema';
import { removalPolicyFor } from '../shared/removal';
import { RemovalPolicy } from 'aws-cdk-lib';

export const DEFAULT_DB_CLASS = 't4g.small';
export const DEFAULT_DB_STORAGE_GB = 50;
export const DEFAULT_API_RESERVED_CONCURRENCY = 40;
// F27 4.2: storage autoscales to four times the allocation (50 GB up to 200 GB).
export const STORAGE_AUTOSCALE_FACTOR = 4;
export const BACKUP_DAYS = { standard: 7, ha: 14 } as const;

type Input = Pick<DraqenConfig, 'stage' | 'dbAccess' | 'dbInstanceClass' | 'dbStorageGb' | 'backupProfile' | 'apiReservedConcurrency'>;

// What the `dbAccess` switch means for the data stack (F27 4.2 and 6.1).
//  neon      : nothing here. No VPC, no RDS, no Secrets Manager (the Neon data stack is F27-I70).
//  rds       : the RDS instance; Lambda connects directly with IAM database authentication and the connection budget check applies.
//  rds-proxy : the same instance, plus an RDS Proxy that is built by F27-I06 (lib/constructs/pg-proxy.ts), not here. The proxy multiplexes
//              connections, so the budget check does not apply (F27 10.3). The migrate function still connects to the instance directly.
export interface DbAccessPlan {
  readonly createInstance: boolean;
  readonly dbMode: 'rds' | 'rds-proxy' | 'neon';
  readonly proxy: boolean;
  readonly budgetCheck: boolean;
}

export function dbAccessPlan(c: Pick<DraqenConfig, 'dbAccess'>): DbAccessPlan {
  switch (c.dbAccess) {
    case 'rds':
      return { createInstance: true, dbMode: 'rds', proxy: false, budgetCheck: true };
    case 'rds-proxy':
      return { createInstance: true, dbMode: 'rds-proxy', proxy: true, budgetCheck: false };
    default:
      return { createInstance: false, dbMode: 'neon', proxy: false, budgetCheck: false };
  }
}

export interface DbSettings {
  readonly instanceClass: string;
  readonly storageGb: number;
  readonly maxStorageGb: number;
  readonly multiAz: boolean;
  readonly backupDays: number;
  readonly deletionProtection: boolean;
  readonly removalPolicy: RemovalPolicy;
  readonly apiReservedConcurrency: number;
}

// Instance class without the `db.` prefix, the form the config documents and the CDK instance type takes.
export const normalizeClass = (v: string): string => v.replace(/^db\./, '');

export function dbSettings(c: Input): DbSettings {
  const profile = c.backupProfile ?? 'standard';
  const storageGb = c.dbStorageGb ?? DEFAULT_DB_STORAGE_GB;
  const dev = c.stage === 'dev';
  return {
    instanceClass: normalizeClass(c.dbInstanceClass ?? DEFAULT_DB_CLASS),
    storageGb,
    maxStorageGb: storageGb * STORAGE_AUTOSCALE_FACTOR,
    multiAz: profile === 'ha',
    backupDays: BACKUP_DAYS[profile],
    // F27 11.1: deletion protection and a final snapshot. Dev is torn down with its stack (cdk destroy), so it has neither.
    deletionProtection: !dev,
    removalPolicy: removalPolicyFor(c.stage) === RemovalPolicy.DESTROY ? RemovalPolicy.DESTROY : RemovalPolicy.SNAPSHOT,
    apiReservedConcurrency: c.apiReservedConcurrency ?? DEFAULT_API_RESERVED_CONCURRENCY,
  };
}
