import { describe, expect, it } from 'vitest';
import { loadChoice, saveChoice, showsTimeline } from './timelineshown.js';

const storage = () => {
  const m = new Map();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v), removeItem: (k) => m.delete(k) };
};

describe('the save timeline on a game page', () => {
  it('is put away by itself past three devices', () => {
    expect([1, 2, 3, 4, 20].map((n) => showsTimeline(null, n))).toEqual([true, true, true, false, false]);
  });

  it('goes by the choice once there is one, however many devices', () => {
    expect(showsTimeline(true, 20)).toBe(true);
    expect(showsTimeline(false, 1)).toBe(false);
  });

  it('is remembered, and is nobody’s choice to begin with', () => {
    const s = storage();
    expect(loadChoice(s)).toBe(null);
    for (const v of [true, false, null]) {
      saveChoice(v, s);
      expect(loadChoice(s)).toBe(v);
    }
    s.setItem('opensave.saveTimeline', 'nonsense');
    expect(loadChoice(s)).toBe(null);
  });
});
