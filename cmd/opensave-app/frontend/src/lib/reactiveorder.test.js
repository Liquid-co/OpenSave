import { describe, it, expect } from 'vitest';
import { readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';
import { parse } from 'svelte/compiler';

// In one update, the $: statements run once each, in the order they are
// written unless one names what another sets. A function called from one hides
// what it sets: `$: follow(game.x)` over a function that sets `saved` ran after
// `$: dirty = cfg !== saved`, which was not worked out again. The bar for
// unsaved changes stayed up with everything saved.
//
// The cure is to write the call first. This finds the ones that are not.

const ROOTS = [join(__dirname, '..'), join(__dirname, '../../classic/src')];
const files = [];
function walk(dir) {
  for (const f of readdirSync(dir, { withFileTypes: true })) {
    if (f.isDirectory()) walk(join(dir, f.name));
    else if (f.name.endsWith('.svelte')) files.push(join(dir, f.name));
  }
}
ROOTS.forEach(walk);

const isFunction = (n) => /Function/.test(n?.type ?? '');

/** Visits a tree; without the functions in it, which run later, if asked to. */
function each(node, visit, inside = false) {
  if (!node || typeof node !== 'object') return;
  if (Array.isArray(node)) return node.forEach((n) => (inside || !isFunction(n)) && each(n, visit, inside));
  if (node.type) visit(node);
  for (const k in node) if (k !== 'loc' && (inside || !isFunction(node[k]))) each(node[k], visit, inside);
}

const root = (n) => (n.type === 'MemberExpression' ? root(n.object) : n.type === 'Identifier' ? n.name : null);

/** What a function sets before anything it waits for, itself or by a call. */
function sets(name, functions, seen = new Set()) {
  const out = new Set();
  if (seen.has(name) || !functions.has(name)) return out;
  seen.add(name);
  let waits = Infinity;
  const { body } = functions.get(name);
  each(body, (n) => n.type === 'AwaitExpression' && (waits = Math.min(waits, n.start)));
  each(body, (n) => {
    if (n.start > waits) return;
    if (n.type === 'AssignmentExpression' && root(n.left)) out.add(root(n.left));
    if (n.type === 'UpdateExpression' && root(n.argument)) out.add(root(n.argument));
    if (n.type === 'CallExpression' && n.callee.type === 'Identifier') sets(n.callee.name, functions, seen).forEach((x) => out.add(x));
  });
  return out;
}

function tooEarly(source) {
  const body = parse(source).instance?.content?.body ?? [];
  const functions = new Map();
  const state = new Set();
  for (const st of body) {
    const d = st.type === 'ExportNamedDeclaration' ? st.declaration : st;
    if (d?.type === 'FunctionDeclaration') functions.set(d.id.name, d);
    if (d?.type === 'VariableDeclaration')
      for (const v of d.declarations) {
        if (isFunction(v.init)) functions.set(v.id.name, v.init);
        else if (d.kind === 'let') state.add(v.id.name);
      }
  }
  const before = [];
  const bad = [];
  for (const st of body.filter((s) => s.type === 'LabeledStatement' && s.label.name === '$')) {
    const calls = new Set();
    const reads = new Set();
    each(st.body, (n) => {
      if (n.type === 'CallExpression' && n.callee.type === 'Identifier') calls.add(n.callee.name);
    });
    // $: badgeFor = (x) => …saved… is set again for what it reads inside.
    // Setting one (x = …) is not reading it.
    const target = new Set();
    each(st.body, (n) => n.type === 'AssignmentExpression' && n.operator === '=' && target.add(n.left), true);
    each(st.body, (n) => n.type === 'Identifier' && !target.has(n) && reads.add(n.name), true);
    for (const call of calls)
      for (const name of sets(call, functions))
        if (state.has(name)) for (const line of before) if (line.reads.has(name)) bad.push(`${call}() sets ${name}, read above it in: ${line.text}`);
    before.push({ reads, text: source.slice(st.start, st.end).split('\n')[0].slice(0, 90) });
  }
  return bad;
}

describe('what is worked out from other values', () => {
  it('the check finds one written before the call that sets them', () => {
    const script = (a, b) => `<script>export let game; let saved = ''; function follow(x) { saved = x; }\n${a}\n${b}</script>`;
    expect(tooEarly(script('$: dirty = saved !== 1;', '$: follow(game.x);'))).toHaveLength(1);
    expect(tooEarly(script('$: follow(game.x);', '$: dirty = saved !== 1;'))).toEqual([]);
  });

  it('comes after the calls that set those values', () => {
    const found = files.flatMap((f) => tooEarly(readFileSync(f, 'utf8')).map((x) => `${relative(ROOTS[0], f)}: ${x}`));
    expect(found).toEqual([]);
  });
});
