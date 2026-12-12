import { Duration, Tags } from 'aws-cdk-lib';
import * as autoscaling from 'aws-cdk-lib/aws-autoscaling';
import * as ec2 from 'aws-cdk-lib/aws-ec2';
import * as iam from 'aws-cdk-lib/aws-iam';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';

export interface NatInstanceProps {
  readonly config: Pick<DraqenConfig, 'name' | 'primaryRegion'> & { readonly natAmi?: string };
  readonly vpc: ec2.IVpc;
  readonly securityGroup: ec2.ISecurityGroup;
  readonly publicSubnets: ec2.SubnetSelection;
  // The route tables whose default route is the NAT: the private-egress tier only.
  readonly routeTables: ec2.IRouteTable[];
  readonly tags?: Record<string, string>;
}

// F27 10.1: NAT instance (fck-nat style) on t4g.nano in an ASG with min = max = 1. The ASG replaces a failed instance (EC2 health check). Every
// new instance repairs itself at boot: it turns off the source/destination check, takes over the Elastic IP and points the default route of the
// private-egress route tables at itself. CloudFormation cannot hold that route, because the instance id does not exist before the ASG launches it.
export class NatInstance extends Construct {
  public readonly group: autoscaling.AutoScalingGroup;
  public readonly role: iam.Role;
  public readonly eip: ec2.CfnEIP;

  constructor(scope: Construct, id: string, props: NatInstanceProps) {
    super(scope, id);
    const { config, vpc } = props;
    const tags = props.tags ?? {};
    for (const [k, v] of Object.entries(tags)) Tags.of(this).add(k, v);

    this.eip = new ec2.CfnEIP(this, 'Eip', { domain: 'vpc' });
    Tags.of(this.eip).add('Name', resourceName(config, 'nat-eip'));

    this.role = new iam.Role(this, 'Role', {
      roleName: resourceName(config, 'nat-role'),
      assumedBy: new iam.ServicePrincipal('ec2.amazonaws.com'),
      description: `dq ${config.name} NAT instance: repairs its own route, address and source/dest check`,
    });
    this.grantSelfRepair(props);

    const lt = new ec2.LaunchTemplate(this, 'Template', {
      launchTemplateName: resourceName(config, 'nat'),
      // Pinned (natAmi) or the SSM parameter, which CloudFormation resolves on every deploy: an unpinned stack can replace the NAT with a newer AMI.
      machineImage: config.natAmi
        ? ec2.MachineImage.genericLinux({ [config.primaryRegion]: config.natAmi })
        : ec2.MachineImage.latestAmazonLinux2023({ cpuType: ec2.AmazonLinuxCpuType.ARM_64 }),
      instanceType: ec2.InstanceType.of(ec2.InstanceClass.T4G, ec2.InstanceSize.NANO),
      requireImdsv2: true,
      securityGroup: props.securityGroup,
      associatePublicIpAddress: true,
      role: this.role,
      userData: this.userData(props),
      blockDevices: [{ deviceName: '/dev/xvda', volume: ec2.BlockDeviceVolume.ebs(8, { volumeType: ec2.EbsDeviceVolumeType.GP3, encrypted: true, deleteOnTermination: true }) }],
    });

    this.group = new autoscaling.AutoScalingGroup(this, 'Group', {
      autoScalingGroupName: resourceName(config, 'nat'),
      vpc,
      vpcSubnets: props.publicSubnets,
      launchTemplate: lt,
      minCapacity: 1,
      maxCapacity: 1,
      desiredCapacity: 1,
      healthChecks: autoscaling.HealthChecks.ec2({ gracePeriod: Duration.minutes(5) }),
      // One instance only: a change of the template replaces it (short outage), never runs two NATs side by side.
      updatePolicy: autoscaling.UpdatePolicy.rollingUpdate({ maxBatchSize: 1, minInstancesInService: 0 }),
      groupMetrics: [new autoscaling.GroupMetrics(autoscaling.GroupMetric.IN_SERVICE_INSTANCES)],
    });
    // Tags of the instance (and its volume) are what the instance role is scoped on.
    for (const [k, v] of Object.entries({ ...tags, Name: resourceName(config, 'nat') })) Tags.of(this.group).add(k, v, { applyToLaunchedInstances: true });
  }

  private grantSelfRepair(props: NatInstanceProps): void {
    const stack = this.role.stack;
    const arn = (resource: string, id: string) => stack.formatArn({ service: 'ec2', resource, resourceName: id });
    // The instance id is unknown at deploy time, so instance statements use instance/* limited by the env tag, which only this ASG's instances carry.
    const ownInstance = { StringEquals: { 'aws:ResourceTag/dq:env': props.config.name, 'aws:ResourceTag/Name': resourceName(props.config, 'nat') } };
    this.role.addToPolicy(
      new iam.PolicyStatement({
        sid: 'RouteTableDefaultRoute',
        actions: ['ec2:CreateRoute', 'ec2:ReplaceRoute'],
        resources: props.routeTables.map((rt) => arn('route-table', rt.routeTableId)),
      }),
    );
    this.role.addToPolicy(
      new iam.PolicyStatement({ sid: 'OwnAddress', actions: ['ec2:AssociateAddress'], resources: [arn('elastic-ip', this.eip.attrAllocationId)] }),
    );
    this.role.addToPolicy(
      new iam.PolicyStatement({ sid: 'OwnInstanceAssociate', actions: ['ec2:AssociateAddress'], resources: [arn('instance', '*')], conditions: ownInstance }),
    );
    this.role.addToPolicy(
      new iam.PolicyStatement({
        sid: 'OwnSourceDestCheck',
        actions: ['ec2:ModifyInstanceAttribute'],
        resources: [arn('instance', '*')],
        conditions: ownInstance,
      }),
    );
  }

  private userData(props: NatInstanceProps): ec2.UserData {
    const ud = ec2.UserData.forLinux();
    const tables = props.routeTables.map((rt) => rt.routeTableId).join(' ');
    ud.addCommands(
      'set -euo pipefail',
      // AL2023 uses the nftables backend: iptables-nft provides the iptables command, iptables-services the save and boot restore.
      'dnf install -y iptables-nft iptables-services',
      "echo 'net.ipv4.ip_forward = 1' > /etc/sysctl.d/90-nat.conf",
      'sysctl --system',
      // Masquerade on the primary interface; saved so a reboot of the same instance keeps it.
      'IFACE=$(ip -o -4 route show to default | awk \'{print $5}\' | head -n 1)',
      'iptables -t nat -A POSTROUTING -o "$IFACE" -j MASQUERADE',
      'iptables -F FORWARD',
      'iptables -A FORWARD -m state --state RELATED,ESTABLISHED -j ACCEPT',
      `iptables -A FORWARD -s ${props.vpc.vpcCidrBlock} -j ACCEPT`,
      'iptables -P FORWARD DROP',
      'service iptables save',
      'systemctl enable iptables',
      // IMDSv2 only.
      'TOKEN=$(curl -sS -X PUT http://169.254.169.254/latest/api/token -H "X-aws-ec2-metadata-token-ttl-seconds: 300")',
      'imds() { curl -sS -H "X-aws-ec2-metadata-token: $TOKEN" "http://169.254.169.254/latest/meta-data/$1"; }',
      'INSTANCE_ID=$(imds instance-id)',
      'export AWS_DEFAULT_REGION=$(imds placement/region)',
      'aws ec2 modify-instance-attribute --instance-id "$INSTANCE_ID" --no-source-dest-check',
      `aws ec2 associate-address --allocation-id ${this.eip.attrAllocationId} --instance-id "$INSTANCE_ID" --allow-reassociation`,
      `for RTB in ${tables}; do`,
      '  aws ec2 replace-route --route-table-id "$RTB" --destination-cidr-block 0.0.0.0/0 --instance-id "$INSTANCE_ID" \\',
      '    || aws ec2 create-route --route-table-id "$RTB" --destination-cidr-block 0.0.0.0/0 --instance-id "$INSTANCE_ID"',
      'done',
    );
    return ud;
  }
}
