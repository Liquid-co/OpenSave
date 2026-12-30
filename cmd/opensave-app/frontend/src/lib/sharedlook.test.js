import { describe, it, expect, beforeEach } from 'vitest';
import { get, writable } from 'svelte/store';
import { appearance, DEFAULT_APPEARANCE } from './appearance.js';
import { lookOf, withLook, parseLook, startSharedLook, LOOK_FIELDS } from './sharedlook.js';

const tick = (ms = 0) => new Promise((r) => setTimeout(r, ms));
function memoryStorage() {
  const m = new Map();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, String(v)) };
}

describe('what travels', () => {
  it('is the theme and colours, never size, motion or layout', () => {
    expect(LOOK_FIELDS).not.toContain('scale');
    expect(LOOK_FIELDS).not.toContain('motion');
    expect(LOOK_FIELDS).not.toContain('sameLook');
    const mine = { ...DEFAULT_APPEARANCE, scale: 1.25, motion: false, family: 'opensave' };
    const next = withLook(mine, { family: 'frost', scale: 0.9, motion: true, accent: 'teal' });
    expect(next.family).toBe('frost');
    expect(next.scale).toBe(1.25);
    expect(next.motion).toBe(false);
  });
  it('is checked like a file: nonsense falls back', () => {
    expect(parseLook('not json')).toBeNull();
    expect(parseLook('[1,2]')).toBeNull();
    expect(withLook(DEFAULT_APPEARANCE, { family: 'no-such-theme' }).family).toBe(DEFAULT_APPEARANCE.family);
  });
});

describe('keeping it in step', () => {
  let posts, events, stop;
  const fakeApi = (server) => ({
    get: async () => server,
    post: async (_path, body) => {
      posts.push(body);
      return { ...body };
    }
  });
  beforeEach(() => {
    posts = [];
    events = writable(null);
    appearance.set({ ...DEFAULT_APPEARANCE, sameLook: true });
  });

  it('takes a newer look from another device, and not an older one', async () => {
    const storage = memoryStorage();
    storage.setItem('opensave.lookChangedMs', '1000');
    stop = startSharedLook({ api: fakeApi({ shared: false }), events, storage, delay: 0 });
    await tick();
    events.set({ shared: true, look: JSON.stringify({ family: 'frost' }), changedMs: 500 });
    expect(get(appearance).family).toBe(DEFAULT_APPEARANCE.family);
    events.set({ shared: true, look: JSON.stringify({ family: 'frost', scale: 0.9 }), changedMs: 2000 });
    expect(get(appearance).family).toBe('frost');
    expect(get(appearance).scale).toBe(DEFAULT_APPEARANCE.scale);
    await tick(5);
    expect(posts.length).toBe(0); // taking one is not a change of this device's to send back
    stop();
  });

  it('sends a change made here, and nothing while the switch is off', async () => {
    const storage = memoryStorage();
    stop = startSharedLook({ api: fakeApi({ shared: false }), events, storage, now: () => 4242, delay: 0 });
    await tick();
    appearance.update((a) => ({ ...a, accent: 'teal' }));
    await tick(5);
    expect(posts.at(-1)).toMatchObject({ shared: true, changedMs: 4242 });
    expect(JSON.parse(posts.at(-1).look).accent).toBe('teal');
    const n = posts.length;
    appearance.update((a) => ({ ...a, sameLook: false }));
    await tick(5);
    expect(posts.at(-1)).toMatchObject({ shared: false }); // turning it off is said once
    appearance.update((a) => ({ ...a, accent: 'rose' }));
    await tick(5);
    expect(posts.length).toBe(n + 1);
    stop();
  });
});
