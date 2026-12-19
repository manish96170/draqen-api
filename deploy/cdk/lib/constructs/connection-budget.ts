import { DraqenConfig } from '../config/schema';

export interface FunctionBudget {
  readonly name: string;
  readonly maxInstances: number;
  readonly poolMax: number;
}

export interface BudgetInput {
  readonly apiReservedConcurrency: number;
  readonly maxConnections: number;
  // Feature-gated rows of F27 10.3. Unset: the function does not exist. stream and push are alternatives.
  readonly stream?: boolean;
  readonly collab?: boolean;
  readonly push?: boolean;
}

export interface Budget {
  readonly rows: FunctionBudget[];
  readonly reserve: number;
  readonly total: number;
  readonly limit: number;
  readonly ok: boolean;
}

// RDS and superuser reserve (F27 10.3), and the share of max_connections the functions may use.
export const RESERVE = 15;
export const BUDGET_SHARE = 0.9;

// F27 10.3: worst case of simultaneous connections, instances x pool size per function, against 90 percent of max_connections. Pure.
export function connectionBudget(i: BudgetInput): Budget {
  const rows: FunctionBudget[] = [
    { name: 'api', maxInstances: i.apiReservedConcurrency, poolMax: 2 },
    { name: 'worker-events', maxInstances: 42, poolMax: 1 },
    { name: 'worker-jobs', maxInstances: 5, poolMax: 2 },
    ...(i.stream ? [{ name: 'stream', maxInstances: 20, poolMax: 1 }] : []),
    ...(i.collab ? [{ name: 'collab', maxInstances: 10, poolMax: 1 }] : []),
    ...(i.push ? [{ name: 'push', maxInstances: 10, poolMax: 1 }] : []),
    { name: 'authorizer', maxInstances: 10, poolMax: 1 },
    { name: 'email-in', maxInstances: 5, poolMax: 1 },
    { name: 'scheduler', maxInstances: 3, poolMax: 2 },
    { name: 'migrate', maxInstances: 1, poolMax: 1 },
  ];
  const total = rows.reduce((n, r) => n + r.maxInstances * r.poolMax, 0) + RESERVE;
  const limit = Math.floor(i.maxConnections * BUDGET_SHARE);
  return { rows, reserve: RESERVE, total, limit, ok: total <= limit };
}

export function budgetTable(b: Budget): string {
  const lines = b.rows.map((r) => `  ${r.name.padEnd(14)} ${String(r.maxInstances).padStart(4)} x ${r.poolMax} = ${String(r.maxInstances * r.poolMax).padStart(4)}`);
  return [...lines, `  ${'RDS reserve'.padEnd(14)} ${String(b.reserve).padStart(15)}`, `  ${'total'.padEnd(14)} ${String(b.total).padStart(15)} (limit ${b.limit})`].join('\n');
}

export function assertConnectionBudget(c: Pick<DraqenConfig, 'name'>, instanceClass: string, i: BudgetInput): Budget {
  const b = connectionBudget(i);
  if (!b.ok) {
    throw new Error(
      `${c.name}: the database connection budget is exceeded (F27 10.3, RULE-5): ${b.total} connections against ${b.limit} ` +
        `(90% of max_connections ${i.maxConnections} on ${instanceClass}).\n${budgetTable(b)}\n` +
        'Lower apiReservedConcurrency, choose a larger dbInstanceClass, or use dbAccess rds-proxy.',
    );
  }
  return b;
}
