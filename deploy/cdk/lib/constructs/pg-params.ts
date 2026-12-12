import * as rds from 'aws-cdk-lib/aws-rds';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';

export const PG_ENGINE_VERSION = rds.PostgresEngineVersion.VER_16;

// RDS formula for the default max_connections: LEAST(DBInstanceClassMemory / 9531392, 5000). DBInstanceClassMemory is a little below the
// nominal memory, so the nominal value here is an upper bound; F27 10.3 flags it unverified (read SHOW max_connections after the first deploy).
const BYTES_PER_CONNECTION = 9531392;
const GIB = 1024 ** 3;
const SIZE_GIB: Record<string, number> = { micro: 1, small: 2, medium: 4, large: 8, xlarge: 16, '2xlarge': 32, '4xlarge': 64, '8xlarge': 128 };
// Memory in GiB per size. The t, m families have the same figures from micro/large up; r has twice as much per size (m large 8, r large 16).
const FAMILY_FACTOR: Record<string, number> = { t3: 1, t4g: 1, m5: 1, m6g: 1, m6i: 1, m7g: 1, r5: 2, r6g: 2, r6i: 2, r7g: 2 };

export function memoryGiB(instanceClass: string): number {
  const [family, size] = instanceClass.replace(/^db\./, '').split('.');
  const base = SIZE_GIB[size];
  const factor = FAMILY_FACTOR[family];
  if (base === undefined || factor === undefined) {
    throw new Error(`dbInstanceClass ${instanceClass}: memory is unknown, add it to lib/constructs/pg-params.ts`);
  }
  return base * factor;
}

export function maxConnections(instanceClass: string): number {
  return Math.min(Math.floor((memoryGiB(instanceClass) * GIB) / BYTES_PER_CONNECTION), 5000);
}

export interface PgParamsProps {
  readonly config: Pick<DraqenConfig, 'name'>;
  readonly instanceClass: string;
}

// The parameter group of F27 6.1 and 10.6. rds.force_ssl is the transport rule (clients use verify-full with the RDS CA bundle). max_connections is
// set to the value the connection budget check (F27 10.3) uses, so check and server agree. pg_stat_statements is the only preloaded library;
// extensions (pgvector, pg_trgm, pgcrypto, citext, ...) are created by migrations, not here.
export class PgParams extends Construct {
  public readonly group: rds.ParameterGroup;
  public readonly maxConnections: number;

  constructor(scope: Construct, id: string, props: PgParamsProps) {
    super(scope, id);
    this.maxConnections = maxConnections(props.instanceClass);
    this.group = new rds.ParameterGroup(this, 'Group', {
      name: resourceName(props.config, 'pg16'),
      description: `dq ${props.config.name} PostgreSQL 16`,
      engine: rds.DatabaseInstanceEngine.postgres({ version: PG_ENGINE_VERSION }),
      parameters: {
        'rds.force_ssl': '1',
        max_connections: String(this.maxConnections),
        shared_preload_libraries: 'pg_stat_statements',
        log_min_duration_statement: '1000',
        log_lock_waits: '1',
      },
    });
  }
}
