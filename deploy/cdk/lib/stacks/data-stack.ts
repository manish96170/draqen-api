import { Stack, StackProps, Tags } from 'aws-cdk-lib';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { assertConnectionBudget } from '../constructs/connection-budget';
import { dbAccessPlan, dbSettings } from '../constructs/db-access';
import { KmsKeys } from '../constructs/kms-keys';
import { PgInstance } from '../constructs/pg-instance';
import { maxConnections } from '../constructs/pg-params';
import { standardTags } from '../shared/tags';
import { AlarmTopic } from '../constructs/alarm-topic';
import { Network, TIER_DATA } from './network-stack';

export interface DataProps {
  readonly config: DraqenConfig;
  readonly network: Network;
  readonly keys: KmsKeys;
  readonly alarmTopic: AlarmTopic;
}

// The contents of the data stack (F27 6.1) for dbAccess rds and rds-proxy, as a construct so the single layout can hold it too. dbAccess
// neon has no AWS database resources: callers do not create it then (see dbAccessPlan). The RDS Proxy of rds-proxy mode is F27-I06.
export class Data extends Construct {
  public readonly db: PgInstance;

  constructor(scope: Construct, id: string, props: DataProps) {
    super(scope, id);
    const { config, network, keys, alarmTopic } = props;
    const plan = dbAccessPlan(config);
    if (!plan.createInstance) throw new Error(`dbAccess ${config.dbAccess} creates no database resources: do not create the data construct`);
    const db = network.securityGroups.db;
    if (!db) throw new Error('the db security group is missing: dbAccess rds needs the network stack with a database tier');
    const tags = standardTags(config);
    for (const [k, v] of Object.entries(tags)) Tags.of(this).add(k, v);

    const settings = dbSettings(config);
    if (plan.budgetCheck) {
      assertConnectionBudget(config, settings.instanceClass, { apiReservedConcurrency: settings.apiReservedConcurrency, maxConnections: maxConnections(settings.instanceClass) });
    }
    this.db = new PgInstance(this, 'Pg', {
      config,
      settings,
      vpc: network.vpc,
      subnetGroupName: TIER_DATA,
      securityGroup: db,
      dataKey: keys.data,
      appKey: keys.app,
      alarmTopic: alarmTopic.topic,
      tags,
    });
  }
}

export class DataStack extends Stack {
  public readonly data: Data;

  constructor(scope: Construct, id: string, props: StackProps & DataProps) {
    const { config, network, keys, alarmTopic, ...stackProps } = props;
    super(scope, id, stackProps);
    this.data = new Data(this, 'Data', { config, network, keys, alarmTopic });
  }
}
