import * as fs from 'fs';
import { ConfigError } from './schema';

export type Raw = Record<string, unknown>;
export const isObject = (v: unknown): v is Raw => typeof v === 'object' && v !== null && !Array.isArray(v);

// JSON.parse keeps the last of two equal keys silently, so a duplicated environment name would vanish. Input is valid JSON.
export function duplicateKeys(text: string): string[] {
  const stack: (Set<string> | null)[] = [];
  const dups: string[] = [];
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (ch === '{') stack.push(new Set());
    else if (ch === '[') stack.push(null);
    else if (ch === '}' || ch === ']') stack.pop();
    else if (ch === '"') {
      let j = i + 1;
      while (text[j] !== '"') j += text[j] === '\\' ? 2 : 1;
      const key = JSON.parse(text.slice(i, j + 1)) as string;
      let k = j + 1;
      while (/\s/.test(text[k] ?? '')) k++;
      const top = stack[stack.length - 1];
      if (text[k] === ':' && top) {
        if (top.has(key)) dups.push(key);
        top.add(key);
      }
      i = j;
    }
  }
  return dups;
}

// Errors name the file and the parser position only, never the content.
export function readJson(file: string): Raw {
  let text: string;
  try {
    text = fs.readFileSync(file, 'utf8');
  } catch {
    throw new ConfigError(file, ['cannot read the file']);
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch (e) {
    const pos = /position (\d+)/.exec((e as Error).message);
    throw new ConfigError(file, [pos ? `invalid JSON at position ${pos[1]}` : 'invalid JSON']);
  }
  if (!isObject(parsed)) throw new ConfigError(file, ['top level must be an object']);
  const dups = duplicateKeys(text);
  if (dups.length) throw new ConfigError(file, dups.map((k) => `duplicate key "${k}"`));
  return parsed;
}
