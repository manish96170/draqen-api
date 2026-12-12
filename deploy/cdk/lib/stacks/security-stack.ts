import { CfnOutput, Stack, StackProps } from 'aws-cdk-lib';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { AlarmTopic } from '../constructs/alarm-topic';
import { CiDeployRole } from '../constructs/ci-deploy-role';
import { KmsKeys } from '../constructs/kms-keys';
import { PermissionBoundary } from '../constructs/permission-boundary';

export interface SecurityStackProps extends StackProps {
  readonly config: DraqenConfig;
  readonly standardTags: Record<string, string>;
}

// F27-I03: KMS keys, permission boundary, alarm topic, CI deploy role. The SSM parameter tree comes with the units that own its values.
export class SecurityStack extends Stack {
  public readonly keys: KmsKeys;
  public readonly boundary: PermissionBoundary;
  public readonly alarmTopic: AlarmTopic;
  public readonly ciDeployRole?: CiDeployRole;

  constructor(scope: Construct, id: string, props: SecurityStackProps) {
    const { config, standardTags, ...stackProps } = props;
    super(scope, id, stackProps);
    this.keys = new KmsKeys(this, 'Keys', { config, tags: standardTags });
    this.boundary = new PermissionBoundary(this, 'Boundary', { config, tags: standardTags });
    this.alarmTopic = new AlarmTopic(this, 'AlarmTopic', { config, appKey: this.keys.app, tags: standardTags });
    if (config.ciRepository) {
      this.ciDeployRole = new CiDeployRole(this, 'CiDeployRole', { config, boundary: this.boundary.ciBoundary, tags: standardTags });
    }
    new CfnOutput(this, 'AlarmTopicArn', { value: this.alarmTopic.topic.topicArn });
  }
}
