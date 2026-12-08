import { DraqenConfig } from '../config/schema';

// dq: and aws: keys are reserved (the schema rejects them in config), so teardown tooling can trust dq:stage.
export function standardTags(c: DraqenConfig): Record<string, string> {
  return { ...c.tags, 'dq:app': 'draqen', 'dq:env': c.name, 'dq:stage': c.stage, 'dq:layout': c.stackLayout };
}
