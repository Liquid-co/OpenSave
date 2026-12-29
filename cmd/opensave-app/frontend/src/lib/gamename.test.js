import { describe, it, expect } from 'vitest';
import { shownName, shownNames, withShownNames } from './gamename.js';

// Made-up account numbers.
const A = '76561198000000001';
const B = '76561198000000002';

describe('shownName', () => {
  it("leaves out a Steam account's number", () => {
    expect(shownName(`Schedule I (${A})`)).toBe('Schedule I');
  });
  it('leaves every other name alone', () => {
    for (const n of ['Hades', 'Prey (2017)', 'DOOM (Classic)', 'Halo (Saves)', 'Portal (123456789)', `${A}`, `Game ${A}`, `(${A})`]) {
      expect(shownName(n)).toBe(n);
    }
  });
  it('is nothing for nothing', () => {
    expect(shownName(undefined)).toBe('');
    expect(shownName('')).toBe('');
  });
});

describe('shownNames', () => {
  it('leaves the number out where one folder of a game is listed', () => {
    expect(shownNames(['Hades', `Schedule I (${A})`])).toEqual(['Hades', 'Schedule I']);
  });
  it('keeps the numbers of two folders of one game, and no others', () => {
    expect(shownNames([`Schedule I (${A})`, `Subnautica (${A})`, `Schedule I (${B})`])).toEqual([`Schedule I (${A})`, 'Subnautica', `Schedule I (${B})`]);
  });
  it('takes a missing name as none', () => {
    expect(shownNames([undefined, null])).toEqual(['', '']);
  });
});

describe('withShownNames', () => {
  it('renames only what changes', () => {
    const hades = { id: 'hades', name: 'Hades' };
    const games = { hades, 'schedule-i': { id: 'schedule-i', name: `Schedule I (${A})`, savePath: 'x' } };
    const out = withShownNames(games);
    expect(out.hades).toBe(hades);
    expect(out['schedule-i']).toEqual({ id: 'schedule-i', name: 'Schedule I', savePath: 'x' });
    // What the daemon sent is not touched.
    expect(games['schedule-i'].name).toBe(`Schedule I (${A})`);
  });
  it('keeps the numbers that tell two games apart', () => {
    const games = { a: { name: `Schedule I (${A})` }, b: { name: `Schedule I (${B})` } };
    expect(withShownNames(games)).toEqual(games);
    // Nor does one become the twin of a game already called that.
    const twin = { a: { name: `Schedule I (${A})` }, b: { name: 'Schedule I' } };
    expect(withShownNames(twin)).toEqual(twin);
  });
  it('takes nothing for no games', () => {
    expect(withShownNames(undefined)).toEqual({});
  });
});
