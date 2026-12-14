import { App } from 'aws-cdk-lib';
import { Match, Template } from 'aws-cdk-lib/assertions';
import { buildStacks } from '../lib/app';
import { parseConfig } from '../lib/config/schema';
import { stackNames } from '../lib/shared/naming';
import { NetworkStack } from '../lib/stacks/network-stack';

const FAKE = '000000000000';
const base = { name: 'dev', stage: 'dev', primaryRegion: 'us-west-2', accountId: FAKE, dbAccess: 'rds', tags: { owner: 'draqen' } };
const cfg = (extra: Record<string, unknown> = {}) => parseConfig({ ...base, ...extra }, 't');
const build = (extra: Record<string, unknown> = {}) =>
  Template.fromStack(new NetworkStack(new App(), 'dq-dev-network', { config: cfg(extra), env: { account: FAKE, region: 'us-west-2' } }));

type Res = [string, any];
const res = (t: Template, type: string): Res[] => Object.entries(t.findResources(type));
const ref = (v: any): string => v.Ref;
const tierOf = (r: any): string => r.Properties.Tags.find((x: any) => x.Key === 'aws-cdk:subnet-name').Value;
const flat = (v: unknown): string => JSON.stringify(v);

// Route table ids (logical) per tier, from the subnet associations.
function tables(t: Template): Record<string, string[]> {
  const subnetTier: Record<string, string> = Object.fromEntries(res(t, 'AWS::EC2::Subnet').map(([id, r]) => [id, tierOf(r)]));
  const out: Record<string, string[]> = { public: [], 'private-egress': [], isolated: [] };
  for (const [, a] of res(t, 'AWS::EC2::SubnetRouteTableAssociation')) out[subnetTier[ref(a.Properties.SubnetId)]].push(ref(a.Properties.RouteTableId));
  return out;
}

describe('VPC and subnet tiers', () => {
  const t = build();

  it('one VPC with the /20 default, DNS on, two AZ and two subnets per tier', () => {
    t.hasResourceProperties('AWS::EC2::VPC', { CidrBlock: '10.0.0.0/20', EnableDnsHostnames: true, EnableDnsSupport: true });
    const subnets = res(t, 'AWS::EC2::Subnet');
    expect(subnets).toHaveLength(6);
    expect(new Set(subnets.map(([, s]) => flat(s.Properties.AvailabilityZone))).size).toBe(2);
    const tiers = subnets.map(([, s]) => tierOf(s));
    for (const tier of ['public', 'private-egress', 'isolated']) expect(tiers.filter((x) => x === tier)).toHaveLength(2);
    expect(new Set(tiers).size).toBe(3);
  });

  it('only the public tier has a default route, and it goes to the internet gateway', () => {
    const tb = tables(t);
    const routes = res(t, 'AWS::EC2::Route');
    expect(routes).toHaveLength(2);
    for (const [, r] of routes) {
      expect(r.Properties.DestinationCidrBlock).toBe('0.0.0.0/0');
      expect(r.Properties.GatewayId).toBeDefined();
      expect(tb.public).toContain(ref(r.Properties.RouteTableId));
    }
    for (const id of [...tb['private-egress'], ...tb.isolated]) {
      expect(res(t, 'AWS::EC2::Route').some(([, r]) => ref(r.Properties.RouteTableId) === id)).toBe(false);
    }
    expect(res(t, 'AWS::EC2::NatGateway')).toHaveLength(0);
    t.resourceCountIs('AWS::EC2::NatGateway', 0);
  });

  it('public subnets do not auto-assign public addresses', () => {
    for (const [, s] of res(t, 'AWS::EC2::Subnet')) {
      if (tierOf(s) === 'public') expect(s.Properties.MapPublicIpOnLaunch).toBe(false);
    }
  });

  it('honours vpcCidr', () => {
    build({ vpcCidr: '172.20.0.0/20' }).hasResourceProperties('AWS::EC2::VPC', { CidrBlock: '172.20.0.0/20' });
  });
});

describe('S3 gateway endpoint', () => {
  it('is a free gateway endpoint on the route tables of private-egress and isolated, not public', () => {
    const t = build();
    const eps = res(t, 'AWS::EC2::VPCEndpoint');
    expect(eps).toHaveLength(1);
    const ep = eps[0][1].Properties;
    expect(ep.VpcEndpointType).toBe('Gateway');
    expect(flat(ep.ServiceName)).toContain('.s3');
    const tb = tables(t);
    expect(ep.RouteTableIds.map(ref).sort()).toEqual([...tb['private-egress'], ...tb.isolated].sort());
  });
});

describe('NAT instance', () => {
  const t = build();
  const lt = () => res(t, 'AWS::EC2::LaunchTemplate')[0][1].Properties.LaunchTemplateData;
  const userData = () => flat(lt().UserData);

  it('is one ASG instance: min = max = desired = 1, EC2 health check, in the public subnets', () => {
    const [[, g]] = res(t, 'AWS::AutoScaling::AutoScalingGroup');
    expect(g.Properties).toMatchObject({ MinSize: '1', MaxSize: '1', DesiredCapacity: '1', HealthCheckType: 'EC2', AutoScalingGroupName: 'dq-dev-nat' });
    const tb = tables(t);
    const subnetTier: Record<string, string> = Object.fromEntries(res(t, 'AWS::EC2::Subnet').map(([id, r]) => [id, tierOf(r)]));
    expect(g.Properties.VPCZoneIdentifier.map((s: any) => subnetTier[ref(s)])).toEqual(['public', 'public']);
    expect(tb.public).toHaveLength(2);
  });

  it('launch template: arm64 t4g.nano, IMDSv2 required, encrypted gp3, role attached', () => {
    expect(lt().InstanceType).toBe('t4g.nano');
    expect(lt().MetadataOptions.HttpTokens).toBe('required');
    expect(flat(lt().ImageId)).toContain('arm64');
    expect(lt().BlockDeviceMappings[0].Ebs).toMatchObject({ Encrypted: true, VolumeType: 'gp3' });
    expect(lt().IamInstanceProfile).toBeDefined();
  });

  it('turns source/dest check off, masquerades and forwards, using IMDSv2 only', () => {
    const ud = userData();
    expect(ud).toContain('modify-instance-attribute');
    expect(ud).toContain('--no-source-dest-check');
    expect(ud).toContain('MASQUERADE');
    expect(ud).toContain('ip_forward = 1');
    expect(ud).toContain('X-aws-ec2-metadata-token');
  });

  it('self-heals: a new instance takes the address and the default route of the private-egress tables only', () => {
    const tb = tables(t);
    const ud = userData();
    expect(ud).toContain('associate-address');
    expect(ud).toContain('replace-route');
    for (const id of tb['private-egress']) expect(ud).toContain(id);
    for (const id of [...tb.isolated, ...tb.public]) expect(ud).not.toContain(id);
  });

  it('instance role is least privilege: the route statement names exactly the private-egress tables', () => {
    const tb = tables(t);
    const [[, p]] = res(t, 'AWS::IAM::Policy');
    const stmts: any[] = [].concat(p.Properties.PolicyDocument.Statement);
    const route = stmts.find((s) => s.Sid === 'RouteTableDefaultRoute');
    expect([].concat(route.Action).sort()).toEqual(['ec2:CreateRoute', 'ec2:ReplaceRoute']);
    const arns = flat(route.Resource);
    for (const id of tb['private-egress']) expect(arns).toContain(id);
    for (const id of [...tb.isolated, ...tb.public]) expect(arns).not.toContain(id);
    for (const s of stmts) {
      expect(s.Effect).toBe('Allow');
      expect(flat(s.Resource)).not.toBe('"*"');
      for (const a of [].concat(s.Action)) expect(a).not.toMatch(/\*/);
      // Where instance/* is unavoidable (the id is unknown at deploy time) a tag condition must limit it.
      if (flat(s.Resource).includes('instance/*')) expect(s.Condition).toBeDefined();
    }
    expect(stmts.map((s) => s.Sid).sort()).toEqual(['OwnAddress', 'OwnInstanceAssociate', 'OwnSourceDestCheck', 'RouteTableDefaultRoute']);
  });

  it('has an Elastic IP and exports it as an output', () => {
    t.resourceCountIs('AWS::EC2::EIP', 1);
    expect(Object.keys(t.findOutputs('*'))).toEqual(expect.arrayContaining(['VpcId', 'NatEgressIp']));
  });
});

describe('security groups', () => {
  const t = build();
  const groups = () => res(t, 'AWS::EC2::SecurityGroup');
  const rules = (g: any, key: string): any[] => g.Properties[key] ?? [];

  it('three groups with dq-dev names, no 0.0.0.0/0 ingress anywhere', () => {
    expect(groups().map(([, g]) => g.Properties.GroupName).sort()).toEqual(['dq-dev-app-sg', 'dq-dev-db-sg', 'dq-dev-nat-sg']);
    for (const [, g] of groups()) for (const r of rules(g, 'SecurityGroupIngress')) expect(r.CidrIp).not.toBe('0.0.0.0/0');
    for (const [, r] of res(t, 'AWS::EC2::SecurityGroupIngress')) expect(r.Properties.CidrIp).not.toBe('0.0.0.0/0');
  });

  it('nat accepts traffic only from the two private-egress subnet CIDRs', () => {
    const nat = groups().find(([, g]) => g.Properties.GroupName === 'dq-dev-nat-sg')![1];
    const ing = rules(nat, 'SecurityGroupIngress');
    expect(ing).toHaveLength(2);
    for (const r of ing) expect(r.CidrIp).toMatch(/^10\.0\.\d+\.0\/23$/);
  });

  it('app: no all-traffic egress, only 443, 465, 587 and 993 to the internet plus PostgreSQL to db', () => {
    const app = groups().find(([, g]) => g.Properties.GroupName === 'dq-dev-app-sg')![1];
    const eg = rules(app, 'SecurityGroupEgress');
    expect(eg.filter((r) => r.CidrIp === '0.0.0.0/0').map((r) => r.FromPort).sort()).toEqual([443, 465, 587, 993]);
    expect(eg.some((r) => r.IpProtocol === '-1')).toBe(false);
    const pg = res(t, 'AWS::EC2::SecurityGroupEgress').filter(([, r]) => r.Properties.FromPort === 5432);
    expect(pg).toHaveLength(1);
  });

  it('db: no inbound except PostgreSQL from app, no outbound', () => {
    const db = groups().find(([, g]) => g.Properties.GroupName === 'dq-dev-db-sg')![1];
    expect(rules(db, 'SecurityGroupIngress')).toEqual([]);
    const ing = res(t, 'AWS::EC2::SecurityGroupIngress');
    expect(ing).toHaveLength(1);
    expect(ing[0][1].Properties).toMatchObject({ IpProtocol: 'tcp', FromPort: 5432, ToPort: 5432 });
    expect(rules(db, 'SecurityGroupEgress')[0]).toMatchObject({ CidrIp: '255.255.255.255/32', IpProtocol: 'icmp' });
  });

  it('with neon plus forceVpc there is no db group', () => {
    const n = build({ dbAccess: 'neon', forceVpc: true, networkMode: 'vpc-nat-instance' });
    expect(res(n, 'AWS::EC2::SecurityGroup').map(([, g]) => g.Properties.GroupName).sort()).toEqual(['dq-dev-app-sg', 'dq-dev-nat-sg']);
  });
});

describe('tags and names', () => {
  it('standard tags on the VPC and the instances, resource names carry the environment', () => {
    const t = build();
    for (const tag of [{ Key: 'dq:env', Value: 'dev' }, { Key: 'owner', Value: 'draqen' }, { Key: 'Name', Value: 'dq-dev-vpc' }]) {
      t.hasResourceProperties('AWS::EC2::VPC', { Tags: Match.arrayWith([tag]) });
    }
    const [[, g]] = res(t, 'AWS::AutoScaling::AutoScalingGroup');
    expect(g.Properties.Tags).toEqual(expect.arrayContaining([expect.objectContaining({ Key: 'dq:stage', Value: 'dev', PropagateAtLaunch: true })]));
    t.hasResourceProperties('AWS::IAM::Role', { RoleName: 'dq-dev-nat-role' });
    expect(flat(t.toJSON())).not.toContain('\u2014');
  });
});

describe('skipped without a VPC (dbAccess neon)', () => {
  const neon = cfg({ dbAccess: 'neon' });

  it('the default config has networkMode none and no network stack', () => {
    expect(neon.networkMode).toBe('none');
    expect(stackNames(neon).some((n) => n.endsWith('-network'))).toBe(false);
    expect(stackNames(cfg({ dbAccess: 'neon', stackLayout: 'single' }))).toEqual(['dq-dev-all']);
  });

  it('synthesizes no EC2 resource at all, in either layout', () => {
    for (const stackLayout of ['split', 'single']) {
      const app = new App();
      const stacks = buildStacks(app, parseConfig({ ...base, dbAccess: 'neon', stackLayout }, 't'));
      const asm = app.synth();
      expect(stacks.length).toBeGreaterThan(0);
      for (const s of asm.stacks) {
        const types = Object.values(s.template.Resources ?? {}).map((r: any) => r.Type);
        expect(types.filter((x: string) => /^AWS::(EC2|AutoScaling)::/.test(x))).toEqual([]);
      }
    }
  });

  it('a VPC environment gets a network stack (split) or the network inside -all (single)', () => {
    const rds = cfg();
    expect(stackNames(rds)).toContain('dq-dev-network');
    const app = new App();
    buildStacks(app, rds, { allowPlaceholderAsset: true });
    const net = app.synth().getStackByName('dq-dev-network');
    expect(Object.values(net.template.Resources).filter((r: any) => r.Type === 'AWS::EC2::VPC')).toHaveLength(1);
    const single = new App();
    buildStacks(single, cfg({ stackLayout: 'single' }), { allowPlaceholderAsset: true });
    const all = Object.values(single.synth().getStackByName('dq-dev-all').template.Resources).map((r: any) => r.Type);
    expect(all.filter((x) => x === 'AWS::EC2::VPC')).toHaveLength(1);
    expect(all.filter((x) => x === 'AWS::AutoScaling::AutoScalingGroup')).toHaveLength(1);
  });
});

describe('private-egress network ACL (F27 10.4)', () => {
  const t = build();
  const entries = () => res(t, 'AWS::EC2::NetworkAclEntry').map(([, e]) => e.Properties);
  const row = (egress: boolean, n: number) => entries().find((e) => e.Egress === egress && e.RuleNumber === n);

  it('is associated with the two private-egress subnets only', () => {
    t.resourceCountIs('AWS::EC2::NetworkAcl', 1);
    const assoc = res(t, 'AWS::EC2::SubnetNetworkAclAssociation');
    expect(assoc).toHaveLength(2);
    const tiers = assoc.map(([, a]) => tierOf(res(t, 'AWS::EC2::Subnet').find(([id]) => id === ref(a.Properties.SubnetId))![1]));
    expect(tiers).toEqual(['private-egress', 'private-egress']);
    t.hasResourceProperties('AWS::EC2::NetworkAcl', { Tags: Match.arrayWith([{ Key: 'Name', Value: 'dq-dev-app-acl' }]) });
  });

  it('has exactly these entries, with rule number, cidr, action, protocol and ports', () => {
    const dataCidrs = res(t, 'AWS::EC2::Subnet').filter(([, s]) => tierOf(s) === 'isolated').map(([, s]) => s.Properties.CidrBlock).sort();
    expect(dataCidrs).toHaveLength(2);
    const shape = entries().map((e) => [e.Egress ? 'out' : 'in', e.RuleNumber, e.CidrBlock, e.RuleAction, e.Protocol, e.PortRange?.From ?? null, e.PortRange?.To ?? null]);
    const exp: any[] = [];
    [0, 1].forEach((i) => {
      exp.push(['out', 100 + i, dataCidrs[i], 'allow', 6, 5432, 5432]);
      exp.push(['out', 110 + i, dataCidrs[i], 'deny', -1, null, null]);
    });
    exp.push(['out', 120, '169.254.0.0/16', 'deny', -1, null, null]);
    [443, 465, 587, 993].forEach((p, i) => {
      exp.push(['out', 130 + i, '10.0.0.0/20', 'allow', 6, p, p]);
      exp.push(['out', 200 + i, '0.0.0.0/0', 'allow', 6, p, p]);
    });
    ['10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16'].forEach((c, i) => {
      exp.push(['out', 140 + i, c, 'deny', -1, null, null]);
      exp.push(['in', 110 + i, c, 'deny', -1, null, null]);
    });
    exp.push(['in', 100, '10.0.0.0/20', 'allow', 6, 1024, 65535]);
    exp.push(['in', 200, '0.0.0.0/0', 'allow', 6, 1024, 65535]);
    const key = (a: any[]) => JSON.stringify(a);
    expect(shape.map(key).sort()).toEqual(exp.map(key).sort());
  });

  it('PostgreSQL is allowed to the isolated subnets only on 5432, and everything else to them is denied first', () => {
    for (const i of [0, 1]) {
      expect(row(true, 100 + i)).toMatchObject({ RuleAction: 'allow', PortRange: { From: 5432, To: 5432 } });
      expect(row(true, 110 + i)).toMatchObject({ RuleAction: 'deny', Protocol: -1 });
    }
  });

  it('every RFC 1918 range and link-local is denied outbound, and RFC 1918 inbound', () => {
    for (const c of ['10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16']) {
      expect(entries().filter((e) => e.CidrBlock === c && e.RuleAction === 'deny').map((e) => e.Egress).sort()).toEqual([false, true]);
    }
    expect(entries().some((e) => e.CidrBlock === '169.254.0.0/16' && e.Egress && e.RuleAction === 'deny')).toBe(true);
  });

  it('no allow rule reaches RFC 1918 outside the VPC or link-local, and every deny precedes the internet allows', () => {
    const inVpc = (c: string) => c === '10.0.0.0/20' || /^10\.0\.\d+\.0\/2\d$/.test(c);
    for (const e of entries().filter((x) => x.RuleAction === 'allow')) {
      expect(e.CidrBlock).not.toMatch(/^(169\.254|172\.|192\.168)/);
      if (e.CidrBlock.startsWith('10.')) expect(inVpc(e.CidrBlock)).toBe(true);
    }
    const out = entries().filter((e) => e.Egress);
    const firstInternet = Math.min(...out.filter((e) => e.CidrBlock === '0.0.0.0/0').map((e) => e.RuleNumber));
    for (const e of out.filter((x) => x.RuleAction === 'deny')) expect(e.RuleNumber).toBeLessThan(firstInternet);
  });
});

describe('NAT AMI pin and bootstrap', () => {
  it('default resolves the AL2023 arm64 SSM parameter; natAmi pins the image and removes the lookup', () => {
    const def = build().toJSON();
    expect(Object.keys(def.Parameters ?? {}).join()).toContain('SsmParameterValue');
    const pinned = build({ natAmi: 'ami-0123456789abcdef0' });
    expect(Object.keys(pinned.toJSON().Parameters ?? {}).filter((k) => k.includes('SsmParameterValue'))).toEqual([]);
    expect(Object.values(pinned.findResources('AWS::EC2::LaunchTemplate'))[0].Properties.LaunchTemplateData.ImageId).toBe('ami-0123456789abcdef0');
  });

  it('user data installs the nft-backed iptables and the persistence service on AL2023', () => {
    const ud = flat(Object.values(build().findResources('AWS::EC2::LaunchTemplate'))[0].Properties.LaunchTemplateData.UserData);
    expect(ud).toContain('dnf install -y iptables-nft iptables-services');
  });
});
