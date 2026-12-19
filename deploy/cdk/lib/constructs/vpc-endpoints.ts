import * as ec2 from 'aws-cdk-lib/aws-ec2';
import { Construct } from 'constructs';

export interface VpcEndpointsProps {
  readonly vpc: ec2.Vpc;
  // The tiers whose route tables get the S3 prefix route: every tier with workloads (not the public tier, which holds only the NAT).
  readonly subnetGroupNames: string[];
}

// F27 10.1: the S3 gateway endpoint is always created (free), so file traffic never uses the NAT. Interface endpoints (SQS, KMS, SSM, SES, ...)
// are rejected as the default (about 7 USD per endpoint per AZ) and belong to the vpc-privatelink unit.
export class VpcEndpoints extends Construct {
  public readonly s3: ec2.GatewayVpcEndpoint;

  constructor(scope: Construct, id: string, props: VpcEndpointsProps) {
    super(scope, id);
    this.s3 = props.vpc.addGatewayEndpoint('S3', {
      service: ec2.GatewayVpcEndpointAwsService.S3,
      subnets: props.subnetGroupNames.map((subnetGroupName) => ({ subnetGroupName })),
    });
  }
}
