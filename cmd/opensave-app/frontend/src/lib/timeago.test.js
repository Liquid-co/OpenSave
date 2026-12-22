import { describe, it, expect } from 'vitest';
import { timeAgo, timeAgoParts, shortDate, latestOf } from './timeago.js';

const now = Date.UTC(2026, 8, 21, 12, 0, 0);
const ago = (ms) => new Date(now - ms).toISOString();
const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

describe('timeAgo', () => {
  it.each([
    [ago(0), 'just now'],
    [ago(30_000), 'just now'],
    // A peer's clock a few seconds ahead of ours must not print a negative age.
    [ago(-5_000), 'just now'],
    [ago(60_000), 'a minute ago'],
    [ago(4 * MIN), '4 min ago'],
    [ago(59 * MIN), '59 min ago'],
    [ago(70 * MIN), 'an hour ago'],
    [ago(5 * HOUR), '5 hours ago'],
    [ago(26 * HOUR), 'yesterday'],
    [ago(3 * DAY), '3 days ago'],
  ])('%s → %s', (iso, want) => {
    expect(timeAgo(iso, now)).toBe(want);
  });

  it('reads the daemon\'s millisecond form and the import\'s plain RFC 3339 alike', () => {
    expect(timeAgo('2026-09-21T11:50:00.000Z', now)).toBe('10 min ago');
    expect(timeAgo('2026-09-21T11:50:00Z', now)).toBe('10 min ago');
  });

  it('gives a date beyond a week, naming the year only when it is another one', () => {
    const thisYear = timeAgo(ago(30 * DAY), now);
    expect(thisYear).toMatch(/22/);
    expect(thisYear).not.toMatch(/2026|^on /);
    expect(timeAgo(ago(400 * DAY), now)).toMatch(/2025/);
    // The views say the same date in their own language.
    expect(timeAgoParts(ago(30 * DAY), now)).toEqual({ kind: 'onDate', date: thisYear });
    expect(timeAgoParts(ago(400 * DAY), now).date).toMatch(/2025/);
  });

  it('knows the year by the calendar, not by how long ago it was', () => {
    // The third of January, looking back at Christmas: ten days, another year.
    const jan = new Date(2027, 0, 3, 12).getTime();
    expect(shortDate(new Date(2026, 11, 25, 12).getTime(), jan)).toMatch(/2026/);
    expect(shortDate(new Date(2027, 0, 1, 12).getTime(), jan)).not.toMatch(/2027/);
  });

  it('says never for nothing, and shows garbage rather than hiding it', () => {
    expect(timeAgo('', now)).toBe('never');
    expect(timeAgo(undefined, now)).toBe('never');
    expect(timeAgo('not a time', now)).toBe('not a time');
  });
});

describe('latestOf', () => {
  it('picks the newest stamp across devices', () => {
    expect(latestOf({ deck: ago(HOUR), laptop: ago(MIN) })).toBe(ago(MIN));
  });
  it('is null with no devices synced', () => {
    expect(latestOf({})).toBeNull();
    expect(latestOf(undefined)).toBeNull();
  });
});
