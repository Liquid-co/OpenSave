import { describe, it, expect } from 'vitest';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { compile, parse } from 'svelte/compiler';

// Markup that calls a function runs it again when something the CALL names
// changes — not when something the function reads inside does. So
// {badgeFor(page)} over a function that reads $conflicts was worked out once
// and never again: the sidebar never showed that a save needed a decision, and
// "a minute ago" stayed a minute ago for as long as the page was open.
//
// The cure is a function set again when what it reads changes
// ($: badgeFor = (page) => …), or the value itself ($: badges = …). This finds
// the ones that are not.

const SRC = join(__dirname, '..');
const files = [];
(function walk(dir) {
  for (const f of readdirSync(dir, { withFileTypes: true })) {
    if (f.isDirectory()) walk(join(dir, f.name));
    else if (f.name.endsWith('.svelte')) files.push(join(dir, f.name));
  }
})(SRC);

const SKIP = ['loc', 'start', 'end', 'type'];
const isFunction = (n) => /Function/.test(n?.type ?? '');

function each(node, visit) {
  if (!node || typeof node !== 'object') return;
  if (Array.isArray(node)) return node.forEach((n) => each(n, visit));
  if (node.type && visit(node) === false) return;
  for (const k in node) if (!SKIP.includes(k)) each(node[k], visit);
}

/** The variables an expression reads. Not what a menu item does when it is
 *  chosen ({label, run: () => …}): that runs then, with what is true then. */
function names(node) {
  const found = new Set();
  (function go(n, parent, key) {
    if (!n || typeof n !== 'object') return;
    if (Array.isArray(n)) return n.forEach((x) => go(x, parent, key));
    if (parent?.type === 'Property' && key === 'value' && parent.key?.name === 'run' && isFunction(n)) return;
    if (n.type === 'Identifier') {
      if (parent?.type === 'MemberExpression' && key === 'property' && !parent.computed) return;
      if (parent?.type === 'Property' && key === 'key' && !parent.computed && !parent.shorthand) return;
      found.add(n.name);
    }
    for (const k in n) if (!SKIP.includes(k)) go(n[k], n, k);
  })(node, null, null);
  return found;
}

function staleIn(source) {
  const ast = parse(source);
  const body = ast.instance?.content?.body ?? [];
  const functions = new Map();
  const lets = new Set();
  const set = new Set(); // assigned somewhere, or a prop
  const reactive = new Set();
  for (const st of body) {
    const d = st.type === 'ExportNamedDeclaration' ? st.declaration : st;
    if (d?.type === 'FunctionDeclaration') functions.set(d.id.name, d);
    if (d?.type === 'VariableDeclaration') {
      for (const v of d.declarations) {
        if (d.kind === 'const' && isFunction(v.init)) functions.set(v.id.name, v.init);
        else if (d.kind === 'let') names(v.id).forEach((n) => (lets.add(n), st !== d && set.add(n)));
      }
    }
    const e = st.type === 'LabeledStatement' && st.body.type === 'ExpressionStatement' ? st.body.expression : null;
    if (e?.type === 'AssignmentExpression') names(e.left).forEach((n) => reactive.add(n));
  }
  each(body, (n) => {
    if (n.type === 'AssignmentExpression' && n.left.type === 'Identifier') set.add(n.left.name);
    if (n.type === 'UpdateExpression' && n.argument.type === 'Identifier') set.add(n.argument.name);
  });

  const reads = (name, seen = new Set()) => {
    const out = new Set();
    if (seen.has(name)) return out;
    seen.add(name);
    const fn = functions.get(name);
    const own = new Set(fn.params.flatMap((p) => [...names(p)]));
    each(fn.body, (n) => {
      if (n.type === 'VariableDeclarator') names(n.id).forEach((x) => own.add(x));
    });
    for (const n of names(fn.body)) {
      if (own.has(n)) continue;
      if (/^\$[a-zA-Z]/.test(n) || reactive.has(n) || (lets.has(n) && set.has(n))) out.add(n);
      else if (functions.has(n)) reads(n, seen).forEach((x) => out.add(x));
    }
    return out;
  };

  const stale = [];
  const check = (expression, at) => {
    const here = names(expression);
    each(expression, (n) => {
      if (isFunction(n)) return false;
      if (n.type !== 'CallExpression' || n.callee.type !== 'Identifier' || !functions.has(n.callee.name)) return;
      const missing = [...reads(n.callee.name)].filter((r) => !here.has(r));
      if (missing.length) stale.push(`line ${source.slice(0, at).split('\n').length}: ${n.callee.name}() reads ${missing.join(', ')}`);
    });
  };
  (function markup(n) {
    if (!n || typeof n !== 'object') return;
    if (Array.isArray(n)) return n.forEach(markup);
    if (n.type === 'EventHandler' || n.type === 'Action') return; // run when it happens
    if (['MustacheTag', 'RawMustacheTag', 'IfBlock', 'EachBlock', 'KeyBlock', 'Class'].includes(n.type)) check(n.expression, n.start);
    if (n.type === 'ConstTag') check(n.expression.right, n.start);
    for (const k of ['children', 'attributes', 'else', 'value', 'pending', 'then', 'catch']) markup(n[k]);
  })(ast.html);
  for (const st of body) {
    const e = st.type === 'LabeledStatement' && st.body.type === 'ExpressionStatement' ? st.body.expression : null;
    if (e?.type === 'AssignmentExpression' && !isFunction(e.right)) check(e.right, st.start);
  }
  return stale;
}

describe('markup follows what it shows', () => {
  it('finds a function that reads a store its call does not name', () => {
    const page = (script) => `<script>import { n } from './x.js'; ${script}</script>{#if badge(1)}<b>{badge(1)}</b>{/if}`;
    expect(staleIn(page('const badge = (x) => $n + x;'))).toHaveLength(2);
    expect(staleIn(page('function deep(x) { return $n + x; } const badge = (x) => deep(x);'))).toHaveLength(2);
    expect(staleIn(page('let now = 0; setInterval(() => (now = 1), 9); const badge = (x) => now + x;'))).toHaveLength(2);
    expect(staleIn(page('$: badge = (x) => $n + x;'))).toEqual([]);
    expect(staleIn(page('const badge = (x) => x * 2;'))).toEqual([]);
  });

  it('has none in the app', () => {
    const found = files.flatMap((f) => staleIn(readFileSync(f, 'utf8')).map((s) => `${f.replaceAll('\\', '/').split('/src/')[1]} ${s}`));
    expect(found).toEqual([]);
  });
});

// A name used and never declared compiles, builds and passes every other test;
// it fails when the page is opened, and takes the page with it.
describe('every component declares what it uses', () => {
  it('has no undeclared name', () => {
    const found = files.flatMap((f) => {
      const { warnings } = compile(readFileSync(f, 'utf8'), { filename: f, generate: false });
      return warnings.filter((w) => w.code === 'missing-declaration').map((w) => `${f.replaceAll('\\', '/').split('/src/')[1]}: ${w.message}`);
    });
    expect(found).toEqual([]);
  });
});
