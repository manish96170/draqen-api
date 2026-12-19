import * as fs from 'fs';
import * as path from 'path';
import { ArnFormat, Duration, RemovalPolicy, Stack, StackProps, Tags } from 'aws-cdk-lib';
import * as cloudwatch from 'aws-cdk-lib/aws-cloudwatch';
import * as cwActions from 'aws-cdk-lib/aws-cloudwatch-actions';
import * as iam from 'aws-cdk-lib/aws-iam';
import * as kms from 'aws-cdk-lib/aws-kms';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import * as logs from 'aws-cdk-lib/aws-logs';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { ENI_ACTIONS } from '../constructs/permission-boundary';
import { PartitionTickSchedule } from '../constructs/partition-tick-schedule';
import { PgInstance } from '../constructs/pg-instance';
import { removalPolicyFor } from '../shared/removal';
import { resourceName } from '../shared/naming';
import { standardTags } from '../shared/tags';
import { Network, TIER_APP } from './network-stack';
import { SecurityStack } from './security-stack';

// F27 3.1 and 8.6: the migrate function (arm64, 1024 MB, 900 s, reserved concurrency 1, private-egress subnets, direct database connection).
export const MIGRATE_MEMORY_MB = 1024;
export const MIGRATE_TIMEOUT_S = 900;
// The login roles whose credentials the roles action sets (internal/platform/migrate/roles.go LoginRoles). A test compares this with the Go list.
export const LOGIN_ROLES = ['draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting', 'draqen_rollup', 'draqen_instance'] as const;
// The placeholder code asset: a stub that fails at init. Only the test-only opt-in uses it.
export const PLACEHOLDER_ASSET_DIR = path.join(__dirname, '..', '..', 'assets', 'migrate-placeholder');

// SSM SecureString names read by the function. They are created by the I09 and I70 units and the operator, never by this stack.
export const dbParam = (c: Pick<DraqenConfig, 'stage'>, name: string): string => `/draqen/${c.stage}/db/${name}`;
export const DSN_MIGRATE_PARAM = 'dsn-direct';
export const DSN_BOOTSTRAP_PARAM = 'dsn-bootstrap';
export const roleParam = (c: Pick<DraqenConfig, 'stage'>, role: string): string => dbParam(c, `role/${role}`);

export interface MigrateProps {
  readonly config: DraqenConfig;
  readonly network: Network;
  readonly security: Pick<SecurityStack, 'keys' | 'boundary' | 'alarmTopic'>;
  // The database: the function is created after it, so a first deploy never runs against nothing.
  readonly db: PgInstance;
  // Test-only opt-in (CDK context allowPlaceholderAsset=true): without a configured directory use the placeholder stub, which can never run.
  readonly allowPlaceholderAsset?: boolean;
  // Root the relative config.migrateAssetDir is resolved against. Default: the repository root.
  readonly assetRoot?: string;
}

const isFile = (p: string): boolean => fs.existsSync(p) && fs.statSync(p).isFile();

export const REPO_ROOT = path.join(__dirname, '..', '..', '..', '..');

// The directory of the function code. Fails synth, naming the key and the variable, when none is configured (unless the test-only opt-in is
// given) or when the configured one does not hold an executable-named `bootstrap`. A deploy without a built artifact must not be possible.
export function migrateAssetDir(config: Pick<DraqenConfig, 'name' | 'migrateAssetDir'>, allowPlaceholder = false, root = REPO_ROOT): string {
  if (!config.migrateAssetDir) {
    if (allowPlaceholder) return PLACEHOLDER_ASSET_DIR;
    throw new Error(
      `environment ${config.name}: the migrate function needs its built code: set migrateAssetDir (config key) or DRAQEN_MIGRATE_ASSET_DIR (environment variable) ` +
        'to the directory holding the arm64 bootstrap binary, db/migrations and deploy/sql. No packaging step exists yet; a deploy without it fails by design.',
    );
  }
  const dir = path.resolve(root, config.migrateAssetDir);
  const key = `environment ${config.name}: migrateAssetDir "${config.migrateAssetDir}"`;
  const bin = path.join(dir, 'bootstrap');
  if (!isFile(bin)) throw new Error(`${key} does not hold a bootstrap file (build the function first, see docs/runbooks/migrate-lambda.md)`);
  if ((fs.statSync(bin).mode & 0o111) === 0) throw new Error(`${key}: ${bin} is not executable (chmod +x ${bin})`);
  // The runtime reads these relative to the function root (/var/task): migrate.DefaultDir and migrate.DefaultRolesScript.
  if (!isFile(path.join(dir, 'db', 'migrations', 'modules.yaml'))) throw new Error(`${key} does not hold db/migrations/modules.yaml (the migration files the runner loads)`);
  if (!isFile(path.join(dir, 'deploy', 'sql', 'draqen_roles.sql'))) throw new Error(`${key} does not hold deploy/sql/draqen_roles.sql (the script of the roles action)`);
  return dir;
}

// The migrate function, its role and log group, the daily partition tick schedule and the alarm on the schedule's dead-letter queue. dbAccess neon
// has no migrate function yet (F27-I70 decides its shape: no VPC, DSN from SSM), so callers do not create this then.
export class Migrate extends Construct {
  public readonly function: lambda.Function;
  public readonly role: iam.Role;
  public readonly partitionTick: PartitionTickSchedule;
  public readonly dlqAlarm: cloudwatch.Alarm;

  constructor(scope: Construct, id: string, props: MigrateProps) {
    super(scope, id);
    const { config, network, security } = props;
    const tags = standardTags(config);
    for (const [k, v] of Object.entries(tags)) Tags.of(this).add(k, v);
    const stack = Stack.of(this);
    const name = resourceName(config, 'migrate');
    const appSg = network.securityGroups.app;

    const logGroup = new logs.LogGroup(this, 'Logs', {
      logGroupName: `/aws/lambda/${name}`,
      retention: logs.RetentionDays.ONE_MONTH,
      removalPolicy: removalPolicyFor(config.stage) === RemovalPolicy.DESTROY ? RemovalPolicy.DESTROY : RemovalPolicy.RETAIN,
    });

    this.role = new iam.Role(this, 'Role', {
      roleName: resourceName(config, 'migrate-role'),
      assumedBy: new iam.ServicePrincipal('lambda.amazonaws.com'),
      permissionsBoundary: security.boundary.lambdaBoundary,
    });
    this.role.addToPolicy(new iam.PolicyStatement({ sid: 'WriteOwnLogs', actions: ['logs:CreateLogStream', 'logs:PutLogEvents'], resources: [logGroup.logGroupArn, `${logGroup.logGroupArn}:*`] }));
    this.role.addToPolicy(new iam.PolicyStatement({ sid: 'ManageOwnEni', actions: [...ENI_ACTIONS], resources: ['*'] })); // ENI actions have no resource-level permissions
    const ssmArn = (param: string) => stack.formatArn({ service: 'ssm', resource: 'parameter', resourceName: param.replace(/^\//, ''), arnFormat: ArnFormat.SLASH_RESOURCE_NAME });
    this.role.addToPolicy(
      new iam.PolicyStatement({
        sid: 'ReadMigrateSecrets',
        actions: ['ssm:GetParameter', 'ssm:GetParameters'],
        resources: [DSN_MIGRATE_PARAM, DSN_BOOTSTRAP_PARAM].map((p) => ssmArn(dbParam(config, p))).concat(LOGIN_ROLES.map((r) => ssmArn(roleParam(config, r)))),
      }),
    );
    const key: kms.IKey | undefined = security.keys.app;
    if (key) this.role.addToPolicy(new iam.PolicyStatement({ sid: 'DecryptSecrets', actions: ['kms:Decrypt'], resources: [key.keyArn] }));

    this.function = new lambda.Function(this, 'Function', {
      functionName: name,
      description: `dq ${config.name} migrate: up, status, check-contract, bootstrap, roles and the partition tick`,
      runtime: lambda.Runtime.PROVIDED_AL2023,
      architecture: lambda.Architecture.ARM_64,
      handler: 'bootstrap',
      code: lambda.Code.fromAsset(migrateAssetDir(config, props.allowPlaceholderAsset, props.assetRoot)),
      memorySize: MIGRATE_MEMORY_MB,
      timeout: Duration.seconds(MIGRATE_TIMEOUT_S),
      // Migrations must never run concurrently: one execution at a time, and the advisory lock is the second guard.
      reservedConcurrentExecutions: 1,
      role: this.role,
      logGroup,
      vpc: network.vpc,
      vpcSubnets: { subnetGroupName: TIER_APP },
      securityGroups: [appSg],
      environment: {
        DB_PROFILE: 'migrate',
        // The migrate function always connects directly (rds and rds-proxy alike), so the mode only names the engine family.
        DB_MODE: 'rds',
        STAGE: config.stage,
        DB_MIGRATE_DSN_SSM: dbParam(config, DSN_MIGRATE_PARAM),
        DB_BOOTSTRAP_DSN_SSM: dbParam(config, DSN_BOOTSTRAP_PARAM),
        DRAQEN_ROLE_SECRET_REFS: LOGIN_ROLES.map((r) => `${r}=ssm:${roleParam(config, r)}`).join(','),
        GOMEMLIMIT: `${Math.floor(MIGRATE_MEMORY_MB * 0.8)}MiB`,
      },
    });
    this.function.node.addDependency(props.db);

    this.partitionTick = new PartitionTickSchedule(this, 'PartitionTick', { config, migrateFunction: this.function, tags });
    // Any message in the dead-letter queue means the daily tick could not be delivered after its retries; the 14 day coverage alert is the backstop.
    this.dlqAlarm = new cloudwatch.Alarm(this, 'PartitionTickDlqDepth', {
      alarmName: resourceName(config, 'partition-tick-dlq-depth'),
      alarmDescription: 'The daily partition tick reached its dead-letter queue: run dq migrate partitions and find out why',
      metric: this.partitionTick.deadLetterQueue.metricApproximateNumberOfMessagesVisible({ period: Duration.minutes(5), statistic: 'Maximum' }),
      threshold: 1,
      evaluationPeriods: 1,
      comparisonOperator: cloudwatch.ComparisonOperator.GREATER_THAN_OR_EQUAL_TO_THRESHOLD,
      treatMissingData: cloudwatch.TreatMissingData.NOT_BREACHING,
    });
    this.dlqAlarm.addAlarmAction(new cwActions.SnsAction(security.alarmTopic.topic));
  }
}

export interface MigrateStackProps extends MigrateProps {}

export class MigrateStack extends Stack {
  public readonly migrate: Migrate;

  constructor(scope: Construct, id: string, props: StackProps & MigrateStackProps) {
    const { config, network, security, db, allowPlaceholderAsset, assetRoot, ...stackProps } = props;
    super(scope, id, stackProps);
    this.migrate = new Migrate(this, 'Migrate', { config, network, security, db, allowPlaceholderAsset, assetRoot });
  }
}
