import { CfnOutput, Stack, StackProps, Tags } from 'aws-cdk-lib';
import * as ec2 from 'aws-cdk-lib/aws-ec2';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { NatInstance } from '../constructs/nat-instance';
import { PrivateEgressAcl, SecurityGroups } from '../constructs/security-groups';
import { VpcEndpoints } from '../constructs/vpc-endpoints';
import { resourceName } from '../shared/naming';
import { standardTags } from '../shared/tags';

export const TIER_PUBLIC = 'public';
export const TIER_APP = 'private-egress';
export const TIER_DATA = 'isolated';

export interface NetworkProps {
  readonly config: DraqenConfig;
}

// F27 6.1 and 10.1: VPC in 2 AZ with three subnet tiers: public (the NAT only), private-egress (Lambda, default route to the NAT instance) and
// isolated (RDS, no route out), the S3 gateway endpoint and one security group per tier. Only for networkMode other than none: dbAccess neon
// (the default) has no VPC, so nothing here exists then.
export class Network extends Construct {
  public readonly vpc: ec2.Vpc;
  public readonly securityGroups: SecurityGroups;
  public readonly endpoints: VpcEndpoints;
  public readonly nat: NatInstance;
  public readonly appAcl: PrivateEgressAcl;

  constructor(scope: Construct, id: string, props: NetworkProps) {
    super(scope, id);
    const { config } = props;
    const tags = standardTags(config);
    for (const [k, v] of Object.entries(tags)) Tags.of(this).add(k, v);

    this.vpc = new ec2.Vpc(this, 'Vpc', {
      vpcName: resourceName(config, 'vpc'),
      ipAddresses: ec2.IpAddresses.cidr(config.vpcCidr),
      maxAzs: 2,
      // The NAT instance replaces the NAT gateways; with none, CDK adds no private route, the instance adds it itself (see NatInstance).
      natGateways: 0,
      subnetConfiguration: [
        { name: TIER_PUBLIC, subnetType: ec2.SubnetType.PUBLIC, cidrMask: 28, mapPublicIpOnLaunch: false },
        { name: TIER_APP, subnetType: ec2.SubnetType.PRIVATE_ISOLATED, cidrMask: 23 },
        { name: TIER_DATA, subnetType: ec2.SubnetType.PRIVATE_ISOLATED, cidrMask: 24 },
      ],
    });

    this.endpoints = new VpcEndpoints(this, 'Endpoints', { vpc: this.vpc, subnetGroupNames: [TIER_APP, TIER_DATA] });
    this.securityGroups = new SecurityGroups(this, 'SecurityGroups', { config, vpc: this.vpc, appSubnets: { subnetGroupName: TIER_APP }, tags });
    this.appAcl = new PrivateEgressAcl(this, 'AppAcl', { config, vpc: this.vpc, appSubnets: { subnetGroupName: TIER_APP }, dataSubnets: { subnetGroupName: TIER_DATA }, tags });
    this.nat = new NatInstance(this, 'Nat', {
      config,
      vpc: this.vpc,
      securityGroup: this.securityGroups.nat,
      publicSubnets: { subnetGroupName: TIER_PUBLIC },
      routeTables: this.vpc.selectSubnets({ subnetGroupName: TIER_APP }).subnets.map((s) => s.routeTable),
      tags,
    });

    const stack = Stack.of(this);
    new CfnOutput(stack, 'VpcId', { value: this.vpc.vpcId });
    new CfnOutput(stack, 'NatEgressIp', { value: this.nat.eip.ref, description: 'Elastic IP of the NAT instance: the fixed egress address for allow-lists' });
  }
}

export class NetworkStack extends Stack {
  public readonly network: Network;

  constructor(scope: Construct, id: string, props: StackProps & NetworkProps) {
    const { config, ...stackProps } = props;
    super(scope, id, stackProps);
    this.network = new Network(this, 'Network', { config });
  }
}
