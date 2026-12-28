import { z } from 'zod';

// F27 section 6.11: both flags default off, so the shipped stack has no WebSocket API, collab, push or stream resource.
export const COLLAB_TRANSPORTS = ['off', 'apigw', 'container'] as const;
export const PUSH_TRANSPORTS = ['off', 'ws', 'sse'] as const;

export type CollabTransport = (typeof COLLAB_TRANSPORTS)[number];
export type PushTransport = (typeof PUSH_TRANSPORTS)[number];

export interface Features {
  readonly collab: CollabTransport;
  readonly push: PushTransport;
}

export const featuresInput = {
  features: z.strictObject({ collab: z.enum(COLLAB_TRANSPORTS).optional(), push: z.enum(PUSH_TRANSPORTS).optional() }).optional(),
  // Deprecated alias of features.push (ws or sse), read for one release when features.push is absent.
  pushTransport: z.enum(['ws', 'sse']).optional(),
};

interface FeatureInput {
  features?: { collab?: CollabTransport; push?: PushTransport };
  pushTransport?: 'ws' | 'sse';
}

export function featuresProblems(c: FeatureInput): { path: (string | number)[]; message: string }[] {
  const f = c.features?.push;
  if (c.pushTransport !== undefined && f !== undefined && f !== c.pushTransport) {
    return [{ path: ['pushTransport'], message: `conflicts with features.push ${f}: remove the deprecated pushTransport` }];
  }
  return [];
}

export function resolveFeatures(c: FeatureInput): Features {
  return { collab: c.features?.collab ?? 'off', push: c.features?.push ?? c.pushTransport ?? 'off' };
}
