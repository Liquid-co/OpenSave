import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { parse, walk } from 'svelte/compiler';

// Content given to a slot that a component does not have is dropped without a
// word: no error, no warning, only a line missing from the page. That is how
// the version went missing from Settings, About.

const root = resolve(dirname(new URL(import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, '$1')), '..');
const files = readdirSync(root, { recursive: true, encoding: 'utf8' })
  .filter((f) => f.endsWith('.svelte'))
  .map((f) => resolve(root, f));
const source = (file) => readFileSync(file, 'utf8');

/** The named slots a component has. */
const slotsOf = (file) => new Set([...source(file).matchAll(/<slot\s[^>]*?name="([\w-]+)"/g)].map((m) => m[1]));

/** Every [component file, slot name] that a component's markup fills. */
function filled(file) {
  const ast = parse(source(file));
  const imports = {};
  for (const node of ast.instance?.content.body ?? []) {
    if (node.type === 'ImportDeclaration' && /^\..*\.svelte$/.test(node.source.value)) for (const s of node.specifiers) imports[s.local.name] = resolve(dirname(file), node.source.value);
  }
  const out = [];
  walk(ast.html, {
    enter(node) {
      if (node.type !== 'InlineComponent' || !imports[node.name]) return;
      for (const child of node.children ?? []) {
        const slot = child.attributes?.find((a) => a.type === 'Attribute' && a.name === 'slot')?.value?.[0]?.data;
        if (slot) out.push([imports[node.name], slot]);
      }
    }
  });
  return out;
}

describe('slots', () => {
  it('are only filled where the component has them', () => {
    const lost = [];
    let seen = 0;
    for (const file of files) {
      for (const [component, slot] of filled(file)) {
        seen++;
        if (!slotsOf(component).has(slot)) lost.push(`${file.slice(root.length + 1)}: slot "${slot}" of ${component.slice(root.length + 1)}`);
      }
    }
    expect(seen).toBeGreaterThan(20);
    expect(lost).toEqual([]);
  });
});
