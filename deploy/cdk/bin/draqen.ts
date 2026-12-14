#!/usr/bin/env node
import * as path from 'path';
import { App } from 'aws-cdk-lib';
import { buildStacks } from '../lib/app';
import { ConfigError } from '../lib/config/schema';
import { cliOverrides, loadConfigs } from '../lib/config/load';

const app = new App();
try {
  const configs = loadConfigs({
    root: path.join(__dirname, '..'),
    cli: cliOverrides((k) => app.node.tryGetContext(k)),
    env: process.env,
  });
  const allowPlaceholderAsset = String(app.node.tryGetContext('allowPlaceholderAsset')) === 'true';
  configs.forEach((c) => buildStacks(app, c, { allowPlaceholderAsset }));
} catch (e) {
  if (e instanceof ConfigError) {
    console.error(e.message);
    process.exit(1);
  }
  throw e;
}
