import { describe, expect, it } from 'vitest';
import { MILESTONES, loadAsked, saveAsked, hoursPlayed, timeToAsk, supportLine } from './support.js';

const HOUR = 3_600_000;
const DAY = 24 * HOUR;
const t = (key, p) => (p ? `${key}|${p.n}|${p.hours}` : key);
const kept = (start = {}) => {
  const m = { ...start };
  return { getItem: (k) => m[k] ?? null, setItem: (k, v) => (m[k] = v) };
};
const refuses = { getItem: () => { throw new Error('no'); }, setItem: () => { throw new Error('no'); } };

describe('asking for support', () => {
  it('counts what was played on every device, and a game Activity says nothing of by itself', () => {
    const games = { a: { id: 'a', playtimeMs: 5 * HOUR }, b: { id: 'b', playtimeMs: 2.5 * HOUR }, c: { id: 'c' } };
    const report = [{ gameId: 'a', devices: [{ playtimeMs: 5 * HOUR }, { playtimeMs: 40.6 * HOUR }] }, { gameId: 'gone', devices: [{ playtimeMs: 900 * HOUR }] }];
    expect(hoursPlayed(games, report)).toBe(48);
    expect(hoursPlayed(undefined)).toBe(0);
  });

  it('asks once at each milestone, and not while something needs you', () => {
    expect(MILESTONES).toEqual([100, 250, 500, 750, 1000]);
    const asked = (step) => ({ at: step ? 1 : 0, step });
    const when = (hours, before, needsYou = 0) => timeToAsk(hours, asked(before), needsYou);
    expect([when(99, 0), when(100, 0), when(100, 100), when(249, 100), when(250, 100)]).toEqual([0, 100, 0, 0, 250]);
    expect([when(500, 250), when(750, 500), when(1000, 750), when(90_000, 1000)]).toEqual([500, 750, 1000, 0]);
    expect(when(100, 0, 1)).toBe(0);
  });

  it('asks once for many hours at once, not once for each milestone among them', () => {
    expect(timeToAsk(640, { at: 0, step: 0 }, 0)).toBe(500);
    expect(timeToAsk(640, { at: 1, step: 500 }, 0)).toBe(0);
  });

  it('does not ask again when hours went away with a game and came back', () => {
    expect(timeToAsk(120, { at: 1, step: 250 }, 0)).toBe(0);
    expect(timeToAsk(260, { at: 1, step: 250 }, 0)).toBe(0);
  });

  it('remembers that it asked, and does not ask where it cannot remember', () => {
    const s = kept();
    expect(loadAsked(s)).toEqual({ at: 0, step: 0 });
    expect(saveAsked({ at: 1234, step: 250 }, s)).toEqual({ at: 1234, step: 250 });
    expect(loadAsked(s)).toEqual({ at: 1234, step: 250 });
    expect(timeToAsk(5000, loadAsked(refuses), 0)).toBe(0);
    expect(timeToAsk(5000, saveAsked({ at: 1234, step: 100 }, refuses), 0)).toBe(0);
    expect(supportLine({ hours: 5000, asked: loadAsked(refuses), seenAt: -1, now: 0 }, t)).toEqual([]);
    expect(loadAsked(kept({ 'opensave.supportAsked': '"x"' }))).toEqual({ at: 0, step: 0 });
  });

  it('stays until the bell was opened, then two weeks', () => {
    const at = 1_800_000_000_000;
    const there = (seenAt, now, hours = 120) => supportLine({ hours, asked: { at, step: 100 }, seenAt, now }, t).length;
    expect(there(0, at + 60 * DAY)).toBe(1);
    expect(there(at + HOUR, at + 13 * DAY)).toBe(1);
    expect(there(at + HOUR, at + 14 * DAY)).toBe(0);
    expect(there(at + HOUR, at + DAY, 99)).toBe(0);
  });

  it('says the hours, is unread until the bell was opened, and leads where it is told', () => {
    const go = { view: 'settings' };
    const line = (seenAt, step = 1000) => supportLine({ hours: 1214, asked: { at: 500, step }, seenAt, now: 600 }, t, go)[0];
    expect(line(400)).toMatchObject({ kind: 'support', unread: true, atMs: 500, go, detail: 'notifications.support.detail' });
    expect(line(400).title).toMatch(/^notifications\.support\.title\|1214\|1.?214$/);
    expect(line(501).unread).toBe(false);
    // Put away at one milestone, it still comes at the next.
    expect(line(400, 250).id).not.toBe(line(400, 500).id);
  });
});
