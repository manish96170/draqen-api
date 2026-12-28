import { CollabTransport, Features, PushTransport } from '../config/features';
import { DraqenConfig } from '../config/schema';

// The only reader of features.*: stacks and constructs ask this object, they never look at config.features.
export class FeatureGates {
  readonly collabTransport: CollabTransport;
  readonly pushTransport: PushTransport;

  constructor(config: Pick<DraqenConfig, 'features'>) {
    const f: Features = config.features;
    this.collabTransport = f.collab;
    this.pushTransport = f.push;
  }

  get collabEnabled(): boolean {
    return this.collabTransport !== 'off';
  }

  get pushEnabled(): boolean {
    return this.pushTransport !== 'off';
  }

  // Environment of the api and the workers (F27 section 3.2). REALTIME_MODE is poll whenever push is off.
  env(): Record<string, string> {
    return {
      DRAQEN_FEATURES_COLLAB: this.collabTransport,
      DRAQEN_FEATURES_PUSH: this.pushTransport,
      REALTIME_MODE: this.pushEnabled ? this.pushTransport : 'poll',
    };
  }
}
