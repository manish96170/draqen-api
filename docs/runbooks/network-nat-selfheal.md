# Runbook: NAT instance self-healing test

**STATUS: NOT EXECUTED.** The staging terminate test requires an AWS staging environment; no result and no recovery time are recorded yet. F27-I04 acceptance item "NAT ASG self-heals (terminate test on staging)" stays OPEN until the table below is filled.

| Date | Operator | Instance id | Time to route restored | Outcome |
|---|---|---|---|---|
| (not run) | | `i-xxxxxxxxxxxxxxxxx` | | |

Pass criteria: the default route of the private-egress tables points at the new instance, the Elastic IP is associated with it and the probe has egress again, without a deploy or a manual step. The F27 doc gives no time limit, so the allowed recovery time is TO BE AGREED by the owner before the first run (do not treat the 3 to 5 minutes below as a requirement).

Applies to an environment with a VPC (`dbAccess` `rds` or `rds-proxy`, or `neon` with `forceVpc`). Source: F27 section 10.1, unit F27-I04.

This test is operational. The synth tests in `deploy/cdk/test/network.test.ts` only prove that the pieces exist (one-instance ASG with an EC2 health check, IMDSv2, source/dest check and route repair in user data, a scoped instance role). They cannot prove that a replacement instance really restores egress. Run this once on staging after the network stack is deployed, and again after any change to `nat-instance.ts`.

## How it works

The NAT is one instance in the Auto Scaling group `dq-<env>-nat` (min = max = 1, EC2 health check). When the instance dies, the group launches a new one. At boot the new instance (user data) turns off its source/destination check, takes over the Elastic IP `dq-<env>-nat-eip` and replaces the `0.0.0.0/0` route of the private-egress route tables with itself. The isolated tier never has a default route.

## Steps (staging)

1. Note the egress address and the current instance:
   - stack output `NatEgressIp` of `dq-<env>-network` (or `dq-<env>-all`);
   - `aws autoscaling describe-auto-scaling-groups --auto-scaling-group-names dq-<env>-nat --query 'AutoScalingGroups[0].Instances[].InstanceId'`.
2. Start a probe that needs egress from the private-egress tier (for example a Lambda in the VPC that calls a webhook echo URL every 10 seconds and logs the result), or watch an existing function that calls out.
3. Terminate the NAT instance: `aws ec2 terminate-instances --instance-ids <id>`.
4. Observe:
   - the group shows the instance terminating and a new one launching within about a minute (`describe-scaling-activities`);
   - outbound calls fail while there is no NAT, then recover without any deploy or manual step. Expect an outage of about 3 to 5 minutes;
   - `aws ec2 describe-route-tables` for the private-egress tables shows `0.0.0.0/0` with the new instance id (state `active`);
   - `NatEgressIp` is associated with the new instance, and the probe reports the same egress address as in step 1;
   - the isolated route tables still have no `0.0.0.0/0` route.
5. Record the measured recovery time here (PR or issue). Expected: under 5 minutes. If it is longer, check the instance console output for the user data log.

## If it does not recover

- Instance running but no egress: check that the route is `active` (a `blackhole` route means the instance id is stale) and that source/dest check is off (`describe-instance-attribute --attribute sourceDestCheck`).
- User data failed: read `/var/log/cloud-init-output.log` through the console output (`aws ec2 get-console-output`). The instance role needs `ec2:ReplaceRoute`, `ec2:CreateRoute`, `ec2:AssociateAddress` and `ec2:ModifyInstanceAttribute` only.
- Quick manual repair: replace the route and re-associate the address by hand with the same commands as in the user data.

## AMI drift

Unless `natAmi` is set, the launch template reads the latest Amazon Linux 2023 arm64 SSM parameter, and CloudFormation resolves it on every deploy. A stack update can therefore replace the NAT instance with a newer image, with a short NAT outage and a bootstrap that was not tested on that release. Staging and prod should pin `natAmi` after the user data was tested on that AL2023 release. The user data installs `iptables-nft` (AL2023 uses the nftables backend) and `iptables-services` (save and restore at boot); check on every new AMI that `iptables -t nat -L POSTROUTING` shows MASQUERADE after boot and after a reboot. This check is manual: it was not run.

## Limits

One NAT instance is a single point of failure by design (cost). A single AZ outage that takes the instance down is recovered by the group in the other AZ, with the same steps. The HA profile (one NAT per AZ) is not part of this unit.
