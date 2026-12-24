import { describe, expect, it } from 'vitest';
import { get } from 'svelte/store';
import { withLastSynced } from './lastsynced.js';
import { applyMessage, games, peers } from './stores.js';

const at = (min) => `2026-12-24T18:${String(min).padStart(2, '0')}:00.000Z`;

describe('withLastSynced', () => {
  const two = { a: { id: 'a', lastSynced: at(20) }, b: { id: 'b', lastSynced: null } };
  it('takes the latest time any game has with the device', () => {
    const out = withLastSynced(two, { g: { lastSyncedWith: { a: at(28), b: at(5) } }, h: { lastSyncedWith: { a: at(25), gone: at(30) } }, i: {} });
    expect([out.a.lastSynced, out.b.lastSynced]).toEqual([at(28), at(5)]);
    expect(Object.keys(out)).toEqual(['a', 'b']);
    expect(two.a.lastSynced).toBe(at(20)); // left as it was
  });
  it('is the same list when no game knows a later time', () => {
    expect(withLastSynced(two, { g: { lastSyncedWith: { a: at(20) } } })).toBe(two);
    expect(withLastSynced(two, undefined)).toBe(two);
  });
});

describe('the devices in the window', () => {
  it('are as fresh as the games', () => {
    applyMessage({ type: 'peers-update', data: { peers: { a: { id: 'a', name: 'Laptop', lastSynced: at(20) } } } });
    applyMessage({ type: 'games-update', data: { g: { id: 'g', name: 'G', lastSyncedWith: { a: at(28) } } } });
    expect(get(peers).a.lastSynced).toBe(at(28));
    applyMessage({ type: 'peers-update', data: { peers: { a: { id: 'a', name: 'Laptop', lastSynced: at(21) } } } });
    expect(get(peers).a.lastSynced).toBe(at(28));
    games.set({});
  });
});
