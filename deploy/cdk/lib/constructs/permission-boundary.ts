import { Stack, Tags } from 'aws-cdk-lib';
import * as iam from 'aws-cdk-lib/aws-iam';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';

// F27 section 10.2. Exact list; tests assert it.
export const DENIED_ACTIONS = [
  'iam:*',
  'organizations:*',
  'kms:ScheduleKeyDeletion',
  'kms:DisableKey',
  's3:DeleteBucket*',
  's3:PutBucketPolicy',
  's3:PutBucketObjectLockConfiguration',
  's3:BypassGovernanceRetention',
  'rds:Delete*',
  'rds:Modify*',
  'rds:Stop*',
] as const;

// "all ec2:* except ENI management". A Deny with NotAction would deny every other service too, so ec2 is bounded twice:
// the allow list names only the ENI actions, and the action families below are denied explicitly.
export const ENI_ACTIONS = [
  'ec2:CreateNetworkInterface',
  'ec2:DescribeNetworkInterfaces',
  'ec2:DescribeSubnets',
  'ec2:DeleteNetworkInterface',
  'ec2:AssignPrivateIpAddresses',
  'ec2:UnassignPrivateIpAddresses',
] as const;

export const DENIED_EC2_ACTIONS = [
  'ec2:Run*',
  'ec2:Start*',
  'ec2:Stop*',
  'ec2:Terminate*',
  'ec2:Reboot*',
  'ec2:Modify*',
  'ec2:Authorize*',
  'ec2:Revoke*',
  'ec2:CreateVpc*',
  'ec2:DeleteVpc*',
  'ec2:CreateSubnet',
  'ec2:DeleteSubnet',
  'ec2:CreateSecurityGroup',
  'ec2:DeleteSecurityGroup',
  'ec2:CreateRoute*',
  'ec2:DeleteRoute*',
  'ec2:CreateInternetGateway',
  'ec2:DeleteInternetGateway',
  'ec2:CreateNatGateway',
  'ec2:DeleteNatGateway',
] as const;

export interface PermissionBoundaryProps {
  readonly config: Pick<DraqenConfig, 'name' | 'stage'>;
  readonly tags?: Record<string, string>;
}

// Two managed policies with the same Deny block: dq-<env>-lambda-boundary (function roles, used by later units) and
// dq-<env>-ci-boundary (the CI deploy role). Allow statements bound the maximum, they grant nothing alone, and none is allow-all.
export class PermissionBoundary extends Construct {
  public readonly lambdaBoundary: iam.ManagedPolicy;
  public readonly ciBoundary: iam.ManagedPolicy;

  constructor(scope: Construct, id: string, props: PermissionBoundaryProps) {
    super(scope, id);
    const { config } = props;
    for (const [k, v] of Object.entries(props.tags ?? {})) Tags.of(this).add(k, v);
    const stack = Stack.of(this);
    const prefix = resourceName(config, '');
    const arn = (service: string, resource: string) => `arn:${stack.partition}:${service}:${stack.region}:${stack.account}:${resource}`;

    const denies = (): iam.PolicyStatement[] => [
      new iam.PolicyStatement({ sid: 'DenyListedActions', effect: iam.Effect.DENY, actions: [...DENIED_ACTIONS], resources: ['*'] }),
      new iam.PolicyStatement({ sid: 'DenyEc2OutsideEni', effect: iam.Effect.DENY, actions: [...DENIED_EC2_ACTIONS], resources: ['*'] }),
    ];

    this.lambdaBoundary = new iam.ManagedPolicy(this, 'LambdaBoundary', {
      managedPolicyName: resourceName(config, 'lambda-boundary'),
      description: `dq ${config.name} permissions boundary for Lambda execution roles`,
      statements: [
        new iam.PolicyStatement({
          sid: 'AllowLogsOwnGroups',
          actions: ['logs:CreateLogStream', 'logs:PutLogEvents', 'logs:CreateLogGroup'],
          resources: [arn('logs', `log-group:/aws/lambda/${prefix}*`), arn('logs', `log-group:/aws/lambda/${prefix}*:*`)],
        }),
        new iam.PolicyStatement({
          sid: 'AllowQueues',
          actions: ['sqs:SendMessage', 'sqs:ReceiveMessage', 'sqs:DeleteMessage', 'sqs:ChangeMessageVisibility', 'sqs:GetQueueAttributes', 'sqs:GetQueueUrl'],
          resources: [arn('sqs', `${prefix}*`)],
        }),
        new iam.PolicyStatement({
          sid: 'AllowBuckets',
          actions: ['s3:GetObject', 's3:PutObject', 's3:ListBucket', 's3:AbortMultipartUpload'],
          resources: [`arn:${stack.partition}:s3:::${prefix}*`],
        }),
        new iam.PolicyStatement({
          sid: 'AllowKeysByAlias',
          actions: ['kms:Decrypt', 'kms:Encrypt', 'kms:GenerateDataKey*', 'kms:DescribeKey'],
          resources: [arn('kms', 'key/*')],
          conditions: { 'ForAnyValue:StringLike': { 'kms:ResourceAliases': `alias/${prefix}*` } },
        }),
        new iam.PolicyStatement({
          sid: 'AllowParameters',
          actions: ['ssm:GetParameter', 'ssm:GetParameters', 'ssm:GetParametersByPath'],
          resources: [arn('ssm', `parameter/draqen/${config.stage}/*`)],
        }),
        new iam.PolicyStatement({
          sid: 'AllowDatabaseConnect',
          actions: ['rds-db:connect'],
          resources: [arn('rds-db', 'dbuser:*/draqen_*')],
        }),
        new iam.PolicyStatement({
          sid: 'AllowInvokeOwnFunctions',
          actions: ['lambda:InvokeFunction'],
          resources: [arn('lambda', `function:${prefix}*`)],
        }),
        new iam.PolicyStatement({
          sid: 'AllowEniManagement',
          actions: [...ENI_ACTIONS],
          resources: ['*'], // ENI actions have no resource-level permissions
        }),
        new iam.PolicyStatement({
          sid: 'AllowTracing',
          actions: ['xray:PutTraceSegments', 'xray:PutTelemetryRecords'],
          resources: ['*'], // X-Ray write actions have no resource-level permissions
        }),
        new iam.PolicyStatement({
          sid: 'AllowMetricsInOwnNamespace',
          actions: ['cloudwatch:PutMetricData'],
          resources: ['*'], // PutMetricData has no resource-level permissions; the exact namespace Draqen/<stage> (F27 section 12.3) bounds it
          conditions: { StringEquals: { 'cloudwatch:namespace': `Draqen/${config.stage}` } },
        }),
        ...denies(),
      ],
    });

    this.ciBoundary = new iam.ManagedPolicy(this, 'CiBoundary', {
      managedPolicyName: resourceName(config, 'ci-boundary'),
      description: `dq ${config.name} permissions boundary for the CI deploy role`,
      statements: [
        new iam.PolicyStatement({
          sid: 'AllowAssumeBootstrapRoles',
          actions: ['sts:AssumeRole'],
          resources: [`arn:${stack.partition}:iam::${stack.account}:role/cdk-dq-*-${stack.account}-*`],
        }),
        new iam.PolicyStatement({
          sid: 'AllowMigrateAndRollback',
          actions: ['lambda:InvokeFunction', 'lambda:UpdateAlias'],
          resources: [arn('lambda', `function:${prefix}*`)],
        }),
        ...denies(),
      ],
    });
  }
}
