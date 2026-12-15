import { describe, it, expect, afterEach, vi } from 'vitest';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { get } from 'svelte/store';
import { toPage, pageSize, pageZoom, pageWidth, hangs } from './pagesize.js';
import { appearance } from './appearance.js';

afterEach(() => appearance.update((a) => ({ ...a, scale: 1 })));

describe('measuring a zoomed page', () => {
  it('brings a measured box into the units a style is given in', () => {
    const r = { left: 1140, top: 260, width: 100, height: 45 };
    expect(toPage(r, 1)).toEqual({ left: 1140, top: 260, width: 100, height: 45, right: 1240, bottom: 305 });
    expect(toPage(r, 1.25)).toEqual({ left: 912, top: 208, width: 80, height: 36, right: 992, bottom: 244 });
  });

  it('knows how much room there is', () => {
    expect(pageSize({ innerWidth: 1000, innerHeight: 750 }, 1.25)).toEqual({ width: 800, height: 600 });
    expect(pageZoom({ documentElement: { style: { zoom: '1.1' } } })).toBe(1.1);
    expect(pageZoom({ documentElement: { style: { zoom: '' } } })).toBe(1);
  });

  it('counts less width the larger the page is drawn', () => {
    const at = (scale) => {
      appearance.update((a) => ({ ...a, scale }));
      return get(pageWidth);
    };
    const plain = at(1);
    expect(at(1.25)).toBeCloseTo(plain / 1.25);
    expect(at(0.9)).toBeCloseTo(plain / 0.9);
  });
});

describe('a panel hanging from a control', () => {
  it('opens down where it fits, and up only where there is more room', () => {
    expect(hangs({ above: 600, below: 300, wants: 260 })).toEqual({ up: false, room: 300 });
    expect(hangs({ above: 600, below: 40, wants: 260 })).toEqual({ up: true, room: 600 });
    expect(hangs({ above: 100, below: 200, wants: 260 })).toEqual({ up: false, room: 200 });
    expect(hangs({ above: 20, below: 10, wants: 260 }).room).toBe(120);
  });
});

// The mistakes this file is here for are easy to make again, and show only at
// a size nobody develops at: at 100% the two units are the same.
describe('nothing mixes window pixels with the page', () => {
  const files = [];
  const walk = (dir) => {
    for (const f of readdirSync(dir, { withFileTypes: true })) {
      const path = join(dir, f.name);
      if (f.isDirectory()) walk(path);
      else if (/\.(svelte|js|css)$/.test(f.name) && !/\.test\.js$/.test(f.name)) files.push(path.replaceAll('\\', '/'));
    }
  };
  walk(join(__dirname, '..'));
  const without = (text) =>
    text
      .replace(/\/\*[\s\S]*?\*\//g, '')
      .replace(/<!--[\s\S]*?-->/g, '')
      .replace(/(^|\s)\/\/.*$/gm, '');
  const using = (pattern, allowed = []) =>
    files.filter((f) => !allowed.some((a) => f.endsWith(a)) && pattern.test(without(readFileSync(f, 'utf8')))).map((f) => f.split('/src/')[1]);

  it('sizes by var(--vh) and var(--vw), not the plain window units', () => {
    expect(using(/(?<![\w.#-])\d+(\.\d+)?[dsl]?v(h|w|min|max)\b/, ['src/app.css'])).toEqual([]);
  });
  it('lays out by @container app, not @media, for the window width', () => {
    expect(using(/@media[^{]*(width|height)/)).toEqual([]);
  });
  it('measures through pagesize.js', () => {
    // Only comparing boxes with each other, or a pointer with a box: the same
    // unit on both sides, and nothing placed from it.
    const compared = ['lib/pagesize.js', 'lib/spatial.js', 'lib/focusring.js', 'lib/contextmenu.js', 'game/GameHero.svelte', 'home/LibraryBackdrop.svelte', 'settings/AccentWheel.svelte'];
    expect(using(/getBoundingClientRect|\binnerWidth\b|\binnerHeight\b/, compared)).toEqual([]);
  });
});
