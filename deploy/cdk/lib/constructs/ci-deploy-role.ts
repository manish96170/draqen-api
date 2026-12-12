import { Duration, Stack, Tags } from 'aws-cdk-lib';
import * as iam from 'aws-cdk-lib/aws-iam';
import { Construct } from 'constructs';
import { DraqenConfig } from '../config/schema';
import { resourceName } from '../shared/naming';

export const GITHUB_OIDC_HOST = 'token.actions.githubusercontent.com';

export interface CiDeployRoleProps {
  readonly config: Pick<DraqenConfig, 'name' | 'stage' | 'ciRepository' | 'ciOidcProviderArn'>;
  readonly boundary: iam.IManagedPolicy;
  readonly tags?: Record<string, string>;
}

// The `sub` values the role trusts, exact strings and never a wildcard. dev deploys from main (or the dev environment), staging from the
// staging environment, prod only from the protected environment `production` (F27 section 9: assumable only from the approved release job).
export function ciSubjects(repo: string, stage: DraqenConfig['stage'], envName: string): string[] {
  const r = `repo:${repo}`;
  if (stage === 'prod') return [`${r}:environment:production`];
  if (stage === 'staging') return [`${r}:environment:staging`];
  return [`${r}:ref:refs/heads/main`, `${r}:environment:${envName}`];
}

// GitHub Actions OIDC deploy role `dq-<env>-ci-deploy` (F27 section 9.4 names it draqen-ci-deploy-<stack>; dq-<env> is the project naming rule).
// It can only assume the CDK bootstrap roles (qualifier dq), invoke the migrate function and call lambda:UpdateAlias, all through the ci boundary.
export class CiDeployRole extends Construct {
  public readonly role: iam.Role;
  public readonly provider?: iam.OidcProviderNative;

  constructor(scope: Construct, id: string, props: CiDeployRoleProps) {
    super(scope, id);
    const { config } = props;
    if (!config.ciRepository) throw new Error('ciRepository is required to create the CI deploy role');
    for (const [k, v] of Object.entries(props.tags ?? {})) Tags.of(this).add(k, v);
    const stack = Stack.of(this);

    let providerArn = config.ciOidcProviderArn;
    if (!providerArn) {
      this.provider = new iam.OidcProviderNative(this, 'Provider', { url: `https://${GITHUB_OIDC_HOST}`, clientIds: ['sts.amazonaws.com'] });
      providerArn = this.provider.oidcProviderArn;
    }

    this.role = new iam.Role(this, 'Role', {
      roleName: resourceName(config, 'ci-deploy'),
      description: `GitHub Actions deploy role for dq ${config.name}`,
      maxSessionDuration: Duration.hours(1),
      permissionsBoundary: props.boundary,
      assumedBy: new iam.WebIdentityPrincipal(providerArn, {
        StringEquals: {
          [`${GITHUB_OIDC_HOST}:aud`]: 'sts.amazonaws.com',
          [`${GITHUB_OIDC_HOST}:sub`]: ciSubjects(config.ciRepository, config.stage, config.name),
        },
      }),
    });

    this.role.addToPolicy(
      new iam.PolicyStatement({
        sid: 'AssumeBootstrapRoles',
        actions: ['sts:AssumeRole'],
        resources: [`arn:${stack.partition}:iam::${stack.account}:role/cdk-dq-*-${stack.account}-*`],
      }),
    );
    this.role.addToPolicy(
      new iam.PolicyStatement({
        sid: 'InvokeMigrateAndRollback',
        actions: ['lambda:InvokeFunction', 'lambda:UpdateAlias'],
        resources: [`arn:${stack.partition}:lambda:${stack.region}:${stack.account}:function:${resourceName(config, '')}*`],
      }),
    );
  }
}
