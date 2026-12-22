import { describe, expect, it, vi } from 'vitest';
import { get } from 'svelte/store';
import { applyMessage, gameList, stateLoaded, toasts } from './stores.js';

describe('stateLoaded', () => {
  it('stays false until the first full state, so an empty list is not yet "no games"', () => {
    expect(get(stateLoaded)).toBe(false);
    applyMessage({ type: 'games-update', data: {} });
    expect(get(stateLoaded)).toBe(false);

    applyMessage({ type: 'init', data: { games: {} } });
    expect(get(stateLoaded)).toBe(true);
    expect(get(gameList)).toEqual([]);
  });
});

describe('auto-sync turned on another device', () => {
  it('is one toast, however many games it was turned for', () => {
    vi.useFakeTimers();
    try {
      applyMessage({ type: 'games-update', data: { hades: { id: 'hades', name: 'Hades' }, tunic: { id: 'tunic', name: 'Tunic' } } });
      applyMessage({ type: 'activity', data: { kind: 'auto-sync-off', gameId: 'hades' } }); // turned here
      applyMessage({ type: 'activity', data: { kind: 'auto-sync-off', gameId: 'hades', device: 'Steam Deck' } });
      applyMessage({ type: 'activity', data: { kind: 'auto-sync-off', gameId: 'tunic', device: 'Steam Deck' } });
      vi.advanceTimersByTime(600);
      expect(get(toasts).map((x) => x.message)).toEqual(['Automatic sync is off for 2 games — Steam Deck turned it off for all your devices']);
    } finally {
      vi.useRealTimers();
    }
  });
});
