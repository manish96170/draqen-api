import { App, Stack } from 'aws-cdk-lib';
import { DraqenConfig } from './config/schema';
import { resourceName, stackNames } from './shared/naming';
import { standardTags } from './shared/tags';
import { Messaging, MessagingStack } from './stacks/messaging-stack';
import { PlaceholderStack } from './stacks/placeholder-stack';

// With no accountId the stacks are environment-agnostic: synth works offline and deploy is refused until one is set.
export function buildStacks(app: App, c: DraqenConfig): Stack[] {
  const env = { account: c.accountId, region: c.primaryRegion };
  const tags = standardTags(c);
  return stackNames(c).map((name) => {
    if (name === resourceName(c, 'messaging')) return new MessagingStack(app, name, { stackName: name, env, tags, config: c });
    const stack = new PlaceholderStack(app, name, { stackName: name, env, tags });
    // The single layout has one stack, which holds the messaging resources too.
    if (name === resourceName(c, 'all')) new Messaging(stack, 'Messaging', { config: c });
    return stack;
  });
}
