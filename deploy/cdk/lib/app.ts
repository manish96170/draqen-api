import { App, Stack } from 'aws-cdk-lib';
import { DraqenConfig } from './config/schema';
import { resourceName, stackNames } from './shared/naming';
import { standardTags } from './shared/tags';
import { PlaceholderStack } from './stacks/placeholder-stack';
import { SecurityStack } from './stacks/security-stack';

// With no accountId the stacks are environment-agnostic: synth works offline and deploy is refused until one is set.
export function buildStacks(app: App, c: DraqenConfig): Stack[] {
  const env = { account: c.accountId, region: c.primaryRegion };
  return stackNames(c).map((name) => {
    const props = { stackName: name, env, tags: standardTags(c) };
    const isSecurity = name === resourceName(c, 'security') || name === resourceName(c, 'all');
    return isSecurity ? new SecurityStack(app, name, { ...props, config: c, standardTags: standardTags(c) }) : new PlaceholderStack(app, name, props);
  });
}
