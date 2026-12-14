import { describe, it, expect } from 'vitest';
import { conflictTags, clockNote, playStrip, fileSides, choiceOutcome, MORE_PLAY_MS } from './conflictview.js';

const min = 60_000;
const side = (playedMs, lastPlayedMs, extra = {}) => ({ recorded: true, playedMs, lastPlayedMs, sessions: [], ...extra });

describe('the tags on each save', () => {
  it('gives Most play time only for five minutes more, and Played most recently by the later end', () => {
    const tags = conflictTags({ here: side(75 * min, 1000), peer: side(25 * min, 5000), clockKnown: true, clockSkewMs: 0 });
    expect(tags).toEqual({ local: ['most'], remote: ['recent'] });
    const close = conflictTags({ here: side(30 * min, 1000), peer: side(30 * min - MORE_PLAY_MS + 1, 900) });
    expect(close.local).toEqual(['recent']);
    expect(close.remote).toEqual([]);
  });

  it('says nothing when either side has no recorded play', () => {
    expect(conflictTags({ here: side(90 * min, 5000), peer: { recorded: false, playedMs: 0 } })).toEqual({ local: [], remote: [] });
    expect(conflictTags(null)).toEqual({ local: [], remote: [] });
  });

  it('does not call a side more recent by less than the clocks are apart', () => {
    const t = conflictTags({ here: side(10 * min, 100_000), peer: side(10 * min, 160_000), clockKnown: true, clockSkewMs: 5 * min });
    expect(t.remote).toEqual([]);
    expect(t.local).toEqual([]);
  });

  it('a game being played here is the most recent', () => {
    const t = conflictTags({ here: side(1 * min, 0, { playingNow: true }), peer: side(1 * min, 9e12) });
    expect(t.local).toEqual(['recent']);
  });
});

describe("the other device's clock", () => {
  it('is mentioned only past two minutes', () => {
    expect(clockNote({ clockKnown: true, clockSkewMs: 90_000 })).toBeNull();
    expect(clockNote({ clockKnown: true, clockSkewMs: -7 * min })).toEqual({ ahead: false, minutes: 7 });
    expect(clockNote({ clockKnown: false, clockSkewMs: 60 * min })).toBeNull();
  });
});

describe('the strip since the last sync', () => {
  it('places sessions between the mark and now', () => {
    const s = playStrip({ lastSyncedMs: 1000, here: { sessions: [[1500, 2000]] }, peer: { sessions: [[2500, 3000]] } }, 3000);
    expect(s.from).toBe(1000);
    expect(s.local[0]).toEqual({ left: 0.25, width: 0.25 });
    expect(s.remote[0]).toEqual({ left: 0.75, width: 0.25 });
  });
  it('is empty with no mark and no sessions', () => {
    expect(playStrip({ lastSyncedMs: 0, here: { sessions: [] }, peer: { sessions: [] } })).toBeNull();
  });
});

describe('each differing file, per side', () => {
  const shared = new Set(['old.sav']);
  it('tells new from removed only when the last sync is on record', () => {
    expect(fileSides({ path: 'slot2.sav', status: 'only-local' }, shared, true)).toEqual({ local: 'new', remote: 'absent' });
    expect(fileSides({ path: 'old.sav', status: 'only-local' }, shared, true)).toEqual({ local: 'kept', remote: 'removed' });
    expect(fileSides({ path: 'old.sav', status: 'only-remote' }, shared, true)).toEqual({ local: 'removed', remote: 'kept' });
    expect(fileSides({ path: 'old.sav', status: 'only-local' }, shared, false)).toEqual({ local: 'has', remote: 'absent' });
    expect(fileSides({ path: 'a', status: 'changed' }, shared, true)).toEqual({ local: 'differs', remote: 'differs' });
  });
});

describe('what a choice does', () => {
  it('counts what taking the other save removes, from the uncapped total', () => {
    expect(choiceOutcome('remote', { onlyLocalTotal: 250, diffFiles: [] })).toEqual({ resolution: 'keep-remote', removes: 250, many: true });
    expect(choiceOutcome('remote', { diffFiles: [{ status: 'only-local' }, { status: 'changed' }] }).removes).toBe(1);
    expect(choiceOutcome('local', {}).resolution).toBe('keep-local');
    expect(choiceOutcome('both', {}).resolution).toBe('merge-branch');
    expect(choiceOutcome(null, {})).toBeNull();
  });
});
