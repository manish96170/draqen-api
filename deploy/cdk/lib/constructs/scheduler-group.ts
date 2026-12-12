import { Tags } from 'aws-cdk-lib';
import * as scheduler from 'aws-cdk-lib/aws-scheduler';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { envPrefix } from '../shared/naming';

export interface SchedulerGroupProps {
  readonly config: Pick<DraqenConfig, 'name'>;
  readonly tags?: Record<string, string>;
}

// The EventBridge Scheduler schedule group dq-<env> that holds the tick schedules (F27 6.4).
export class SchedulerGroup extends Construct {
  public readonly group: scheduler.ScheduleGroup;

  constructor(scope: Construct, id: string, props: SchedulerGroupProps) {
    super(scope, id);
    for (const [k, v] of Object.entries(props.tags ?? {})) Tags.of(this).add(k, v);
    this.group = new scheduler.ScheduleGroup(this, 'Group', { scheduleGroupName: envPrefix(props.config) });
  }
}
