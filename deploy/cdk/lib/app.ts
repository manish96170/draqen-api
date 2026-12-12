import { App, Stack } from 'aws-cdk-lib';
import { DraqenConfig } from './config/schema';
import { resourceName, stackNames } from './shared/naming';
import { standardTags } from './shared/tags';
import { Messaging, MessagingStack } from './stacks/messaging-stack';
import { PlaceholderStack } from './stacks/placeholder-stack';
import { SecurityStack } from './stacks/security-stack';

// With no accountId the stacks are environment-agnostic: synth works offline and deploy is refused until one is set.
export function buildStacks(app: App, c: DraqenConfig): Stack[] {
  const env = { account: c.accountId, region: c.primaryRegion };
  const tags = standardTags(c);
  return stackNames(c).map((name) => {
    const props = { stackName: name, env, tags };
    if (name === resourceName(c, 'messaging')) return new MessagingStack(app, name, { ...props, config: c });
    const isAll = name === resourceName(c, 'all');
    if (isAll || name === resourceName(c, 'security')) {
      const stack = new SecurityStack(app, name, { ...props, config: c, standardTags: tags });
      // The single layout has one stack, which holds the messaging resources too.
      if (isAll) new Messaging(stack, 'Messaging', { config: c });
      return stack;
    }
    return new PlaceholderStack(app, name, props);
  });
}
