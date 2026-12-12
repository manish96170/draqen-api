import { Tags } from 'aws-cdk-lib';
import * as ec2 from 'aws-cdk-lib/aws-ec2';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';

export const PG_PORT = 5432;
// Outbound ports of the app tier through the NAT: HTTPS (webhooks, JWKS, Slack, Git, AWS APIs), SMTPS, submission and IMAPS (F27 10.1).
export const EGRESS_PORTS = [443, 465, 587, 993] as const;

export const RFC1918 = ['10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16'] as const;
export const LINK_LOCAL = '169.254.0.0/16';
export const EPHEMERAL = [1024, 65535] as const;

export interface SecurityGroupsProps {
  readonly config: Pick<DraqenConfig, 'name' | 'dbAccess'>;
  readonly vpc: ec2.IVpc;
  // Subnet group of the app tier: the NAT accepts traffic only from these subnets.
  readonly appSubnets: ec2.SubnetSelection;
  readonly tags?: Record<string, string>;
}

// F27 10.1: one security group per tier. nat takes traffic from the private-egress subnet CIDRs only, app (Lambda, private-egress) may
// leave on the listed ports and reach the database, db (isolated, only with dbAccess rds or rds-proxy) takes PostgreSQL from app and sends nothing.
export class SecurityGroups extends Construct {
  public readonly nat: ec2.SecurityGroup;
  public readonly app: ec2.SecurityGroup;
  public readonly db?: ec2.SecurityGroup;

  constructor(scope: Construct, id: string, props: SecurityGroupsProps) {
    super(scope, id);
    const { config, vpc } = props;
    for (const [k, v] of Object.entries(props.tags ?? {})) Tags.of(this).add(k, v);
    const make = (purpose: string, description: string, allowAllOutbound: boolean): ec2.SecurityGroup =>
      new ec2.SecurityGroup(this, purpose, { vpc, securityGroupName: resourceName(config, `${purpose}-sg`), description, allowAllOutbound });

    this.nat = make('nat', `dq ${config.name} NAT instance: forwards traffic of the private-egress subnets`, true);
    for (const subnet of vpc.selectSubnets(props.appSubnets).subnets) {
      this.nat.addIngressRule(ec2.Peer.ipv4(subnet.ipv4CidrBlock), ec2.Port.allTraffic(), `from private-egress subnet ${subnet.availabilityZone}`);
    }

    this.app = make('app', `dq ${config.name} app tier: Lambda in the private-egress subnets`, false);
    for (const port of EGRESS_PORTS) this.app.addEgressRule(ec2.Peer.anyIpv4(), ec2.Port.tcp(port), `tcp ${port} through the NAT`);

    if (config.dbAccess !== 'neon') {
      this.db = make('db', `dq ${config.name} database tier: isolated subnets, no outbound`, false);
      this.app.connections.allowTo(this.db, ec2.Port.tcp(PG_PORT), 'PostgreSQL');
    }
  }
}

export interface PrivateEgressAclProps {
  readonly config: Pick<DraqenConfig, 'name' | 'vpcCidr'>;
  readonly vpc: ec2.IVpc;
  readonly appSubnets: ec2.SubnetSelection;
  readonly dataSubnets: ec2.SubnetSelection;
  readonly tags?: Record<string, string>;
}

// F27 10.4: the network ACL of the private-egress subnets. Security groups cannot deny, so the denies live here.
// Outbound, in rule order: PostgreSQL to the isolated subnets (100s), every other protocol to them denied (110s), link-local denied (120),
// the documented ports inside the VPC (130s, e.g. endpoints), RFC 1918 outside what was allowed denied (140s), the documented ports to the internet (200s).
// Inbound: return traffic on the ephemeral ports from the VPC (100), RFC 1918 denied (110s), return traffic from the internet (200).
// The isolated tier keeps the default ACL: the F27 text names no rule for it (open item).
export class PrivateEgressAcl extends Construct {
  public readonly acl: ec2.NetworkAcl;

  constructor(scope: Construct, id: string, props: PrivateEgressAclProps) {
    super(scope, id);
    const { vpc } = props;
    for (const [k, v] of Object.entries(props.tags ?? {})) Tags.of(this).add(k, v);
    this.acl = new ec2.NetworkAcl(this, 'Acl', { vpc, networkAclName: resourceName(props.config, 'app-acl'), subnetSelection: props.appSubnets });
    const add = (name: string, ruleNumber: number, direction: ec2.TrafficDirection, cidr: string, traffic: ec2.AclTraffic, deny = false) =>
      this.acl.addEntry(name, {
        ruleNumber,
        direction,
        cidr: ec2.AclCidr.ipv4(cidr),
        traffic,
        ruleAction: deny ? ec2.Action.DENY : ec2.Action.ALLOW,
      });
    const out = ec2.TrafficDirection.EGRESS;
    const inn = ec2.TrafficDirection.INGRESS;
    const dataCidrs = vpc.selectSubnets(props.dataSubnets).subnets.map((s) => s.ipv4CidrBlock);
    dataCidrs.forEach((c, i) => {
      add(`OutPostgres${i}`, 100 + i, out, c, ec2.AclTraffic.tcpPort(PG_PORT));
      add(`OutDenyData${i}`, 110 + i, out, c, ec2.AclTraffic.allTraffic(), true);
    });
    add('OutDenyLinkLocal', 120, out, LINK_LOCAL, ec2.AclTraffic.allTraffic(), true);
    EGRESS_PORTS.forEach((p, i) => add(`OutVpc${p}`, 130 + i, out, props.config.vpcCidr, ec2.AclTraffic.tcpPort(p)));
    RFC1918.forEach((c, i) => add(`OutDenyPrivate${i}`, 140 + i, out, c, ec2.AclTraffic.allTraffic(), true));
    EGRESS_PORTS.forEach((p, i) => add(`OutInternet${p}`, 200 + i, out, '0.0.0.0/0', ec2.AclTraffic.tcpPort(p)));

    add('InVpcReturn', 100, inn, props.config.vpcCidr, ec2.AclTraffic.tcpPortRange(EPHEMERAL[0], EPHEMERAL[1]));
    RFC1918.forEach((c, i) => add(`InDenyPrivate${i}`, 110 + i, inn, c, ec2.AclTraffic.allTraffic(), true));
    add('InInternetReturn', 200, inn, '0.0.0.0/0', ec2.AclTraffic.tcpPortRange(EPHEMERAL[0], EPHEMERAL[1]));
  }
}
