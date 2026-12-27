import { App, Stack } from 'aws-cdk-lib';
import { DraqenConfig } from './config/schema';
import { dbAccessPlan } from './constructs/db-access';
import { MIGRATE_PART, NETWORK_PART, resourceName, stackNames } from './shared/naming';
import { standardTags } from './shared/tags';
import { Data, DataStack } from './stacks/data-stack';
import { Migrate, MigrateStack } from './stacks/migrate-stack';
import { Messaging, MessagingStack } from './stacks/messaging-stack';
import { Network, NetworkStack } from './stacks/network-stack';
import { PlaceholderStack } from './stacks/placeholder-stack';
import { SecurityStack } from './stacks/security-stack';
import { Storage } from './constructs/storage';
import { StorageStack } from './stacks/storage-stack';

// With no accountId the stacks are environment-agnostic: synth works offline and deploy is refused until one is set.
// stackNames lists network and security before data, so the data stack finds both.
export interface BuildOptions {
  // Test-only (CDK context allowPlaceholderAsset=true): lets the migrate stack synthesize without a built function.
  readonly allowPlaceholderAsset?: boolean;
  readonly assetRoot?: string;
}

export function buildStacks(app: App, c: DraqenConfig, opts: BuildOptions = {}): Stack[] {
  const env = { account: c.accountId, region: c.primaryRegion };
  const tags = standardTags(c);
  let network: NetworkStack | undefined;
  let security: SecurityStack | undefined;
  let data: DataStack | undefined;
  return stackNames(c).map((name) => {
    const props = { stackName: name, env, tags };
    if (name === resourceName(c, 'storage') && security) return new StorageStack(app, name, { ...props, config: c, keys: security.keys });
    if (name === resourceName(c, 'messaging')) return new MessagingStack(app, name, { ...props, config: c });
    if (name === resourceName(c, NETWORK_PART)) return (network = new NetworkStack(app, name, { ...props, config: c }));
    const isAll = name === resourceName(c, 'all');
    if (isAll || name === resourceName(c, 'security')) {
      const stack = new SecurityStack(app, name, { ...props, config: c, standardTags: tags });
      // The single layout has one stack, which holds the messaging resources too.
      if (isAll) new Messaging(stack, 'Messaging', { config: c });
      if (isAll) new Storage(stack, 'Storage', { config: c, keys: stack.keys, tags });
      // No VPC at all with networkMode none (dbAccess neon).
      const net = isAll && c.networkMode !== 'none' ? new Network(stack, 'Network', { config: c }) : undefined;
      if (isAll && net && dbAccessPlan(c).createInstance) {
        const d = new Data(stack, 'Data', { config: c, network: net, keys: stack.keys, alarmTopic: stack.alarmTopic });
        new Migrate(stack, 'Migrate', { config: c, network: net, security: stack, db: d.db, ...opts });
      }
      if (!isAll) security = stack;
      return stack;
    }
    // dbAccess neon creates no database resources: the data stack stays empty.
    if (name === resourceName(c, 'data') && dbAccessPlan(c).createInstance && network && security) {
      return (data = new DataStack(app, name, { ...props, config: c, network: network.network, keys: security.keys, alarmTopic: security.alarmTopic }));
    }
    if (name === resourceName(c, MIGRATE_PART) && network && security && data) {
      return new MigrateStack(app, name, { ...props, config: c, network: network.network, security, db: data.data.db, ...opts });
    }
    return new PlaceholderStack(app, name, props);
  });
}
