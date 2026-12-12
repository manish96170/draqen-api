import { Tags } from 'aws-cdk-lib';
import * as ec2 from 'aws-cdk-lib/aws-ec2';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';

export const PG_PORT = 5432;
// Outbound ports of the app tier through the NAT: HTTPS (webhooks, JWKS, Slack, Git, AWS APIs), SMTPS, submission and IMAPS (F27 10.1).
export const EGRESS_PORTS = [443, 465, 587, 993] as const;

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
