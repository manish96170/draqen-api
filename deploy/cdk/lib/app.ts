import { App } from 'aws-cdk-lib';
import { DraqenConfig } from './config/schema';
import { stackNames } from './shared/naming';
import { standardTags } from './shared/tags';
import { PlaceholderStack } from './stacks/placeholder-stack';

// With no accountId the stacks are environment-agnostic: synth works offline and deploy is refused until one is set.
export function buildStacks(app: App, c: DraqenConfig): PlaceholderStack[] {
  const env = { account: c.accountId, region: c.primaryRegion };
  return stackNames(c).map(
    (name) => new PlaceholderStack(app, name, { stackName: name, env, tags: standardTags(c) }),
  );
}
