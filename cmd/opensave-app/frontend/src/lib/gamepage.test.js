import { describe, it, expect } from 'vitest';
import {
  timelineWindow,
  dayOf,
  playByDay,
  laneMarks,
  dotsOf,
  snapshotsByDay,
  branchOrigin,
  branchMarks,
  devicesOn,
  heroStatus,
  heroStatusText,
  playedTotal,
  latestOf
} from './gamepage.js';
import source from './gamepage.js?raw';
import statusIcon from '../components/StatusIcon.svelte?raw';

const H = 3600e3;
const NOW = new Date(2026, 10, 20, 15, 0).getTime(); // Nov 20, 3 PM local
const win = timelineWindow(NOW, 14);
const iso = (ms) => new Date(ms).toISOString();

describe('timelineWindow', () => {
  it('runs fourteen local days, ending at tonight’s midnight', () => {
    expect(win.dayStarts.length).toBe(14);
    expect(new Date(win.dayStarts[0]).getDate()).toBe(7);
    expect(new Date(win.end).getDate()).toBe(21);
  });
  it('says which day a moment falls on, and none outside the window', () => {
    expect(dayOf(win, NOW)).toBe(13);
    expect(dayOf(win, win.start)).toBe(0);
    expect(dayOf(win, win.dayStarts[5] - 1)).toBe(4);
    expect(dayOf(win, win.start - 1)).toBe(-1);
    expect(dayOf(win, win.end)).toBe(-1);
  });
});

describe('playByDay', () => {
  const items = [
    { kind: 'played', gameId: 'elden', atMs: NOW - 2 * H, durationMs: 3 * H },
    { kind: 'played', gameId: 'elden', atMs: NOW - 30 * H, durationMs: H, device: 'Steam Deck' },
    { kind: 'played', gameId: 'hades', atMs: NOW - 5 * H, durationMs: H },
    { kind: 'played', gameId: 'elden', atMs: NOW - 40 * 24 * H, durationMs: H }, // before the window
    { kind: 'snapshot', gameId: 'elden', atMs: NOW - H }
  ];
  it('gives this device a lane first, then each device that played it', () => {
    const { lanes } = playByDay(items, 'elden', 'Gaming PC', win);
    expect(lanes.map((l) => [l.device, l.here, l.days.reduce((n, d) => n + d.sessions, 0)])).toEqual([
      ['Gaming PC', true, 1],
      ['Steam Deck', false, 1]
    ]);
  });
  it('counts the time on the day it was played, and the longest day', () => {
    const { lanes, most } = playByDay(items, 'elden', 'Gaming PC', win);
    expect(lanes[0].days[13]).toMatchObject({ ms: 3 * H, sessions: 1, playedAt: NOW - 2 * H, arrived: 0, came: 0 });
    expect(lanes[1].days[12]).toMatchObject({ ms: H, sessions: 1, playedAt: NOW - 30 * H, arrived: 0, came: 0 });
    expect(most).toBe(3 * H);
  });
  it('splits a session that ran past midnight between the two days', () => {
    const midnight = win.dayStarts[13];
    const { lanes } = playByDay([{ kind: 'played', gameId: 'elden', atMs: midnight + H, durationMs: 3 * H }], 'elden', 'Gaming PC', win);
    expect(lanes[0].days[12]).toMatchObject({ ms: 2 * H, sessions: 1, playedAt: midnight });
    expect(lanes[0].days[13]).toMatchObject({ ms: H, sessions: 1, playedAt: midnight + H });
  });
  it('marks the day a newer save came from a device that told no session', () => {
    const { lanes, most } = playByDay([{ kind: 'received', gameId: 'elden', atMs: NOW - 2 * H, device: 'Steam Deck' }], 'elden', 'Gaming PC', win);
    expect(lanes.map((l) => l.device)).toEqual(['Gaming PC', 'Steam Deck']);
    expect(lanes[1].days[13]).toMatchObject({ ms: 0, sessions: 0, arrived: 1, came: 0 });
    expect(most).toBe(0);
  });
  it('says when the save came over, and to which device', () => {
    const at = (h, kind, device) => ({ kind, gameId: 'elden', atMs: NOW - h * H, device });
    const { lanes } = playByDay([at(1, 'received', 'Steam Deck'), at(2, 'sent', 'Laptop'), at(3, 'received', 'Laptop'), at(4, 'received', 'Steam Deck')], 'elden', 'Gaming PC', win);
    expect(lanes.map((l) => [l.device, l.days[13].came, l.days[13].from, l.days[13].cameAt])).toEqual([
      ['Gaming PC', 3, ['Steam Deck', 'Laptop'], NOW - H],
      ['Steam Deck', 0, [], 0],
      ['Laptop', 1, ['Gaming PC'], NOW - 2 * H]
    ]);
  });
  it('keeps this device’s lane when it never played the game', () => {
    const { lanes, most } = playByDay([], 'elden', 'Gaming PC', win);
    expect(lanes.map((l) => l.device)).toEqual(['Gaming PC']);
    expect(lanes[0].days.every((d) => d.ms === 0 && d.sessions === 0)).toBe(true);
    expect(most).toBe(0);
  });
});

describe('laneMarks', () => {
  const marks = (items) => laneMarks(playByDay(items.map((i) => ({ gameId: 'elden', ...i })), 'elden', 'Gaming PC', win));
  it('spreads a day evenly, in the order things happened on whichever device', () => {
    // Played on the Deck, the save came here, played here, the Deck took it.
    const [pc, deck] = marks([
      { kind: 'sent', device: 'Steam Deck', atMs: NOW - H },
      { kind: 'played', atMs: NOW - 1.1 * H, durationMs: H },
      { kind: 'received', device: 'Steam Deck', atMs: NOW - 3 * H },
      { kind: 'played', device: 'Steam Deck', atMs: NOW - 3.1 * H, durationMs: 2 * H }
    ]);
    const at = (part) => (13 + part) / 14;
    expect(deck.marks.map((m) => [m.kind, m.x])).toEqual([['play', at(1 / 8)], ['came', at(7 / 8)]]);
    expect(pc.marks.map((m) => [m.kind, m.x])).toEqual([['came', at(3 / 8)], ['play', at(5 / 8)]]);
    expect(deck.marks[0].share).toBe(1);
    expect(pc.marks[1].share).toBe(0.5);
  });
  it('puts the only thing of a day in the middle of it', () => {
    const [pc] = marks([{ kind: 'played', atMs: win.dayStarts[4] + H, durationMs: H }]);
    expect(pc.marks).toEqual([expect.objectContaining({ kind: 'play', day: 4, x: 4.5 / 14, n: 1 })]);
  });
  it('shows play nobody timed as just that, before the save that tells of it', () => {
    const [pc, deck] = marks([{ kind: 'received', device: 'Steam Deck', atMs: NOW - H }, { kind: 'received', device: 'Steam Deck', atMs: NOW - 2 * H }]);
    expect(deck.marks.map((m) => [m.kind, m.n])).toEqual([['guess', 2]]);
    expect(pc.marks.map((m) => [m.kind, m.n, m.from])).toEqual([['came', 2, ['Steam Deck']]]);
    expect(deck.marks[0].x).toBeLessThan(pc.marks[0].x);
    // Once it is timed, it is not guessed at as well.
    expect(marks([{ kind: 'received', device: 'Steam Deck', atMs: NOW - H }, { kind: 'played', device: 'Steam Deck', atMs: NOW - 2 * H, durationMs: H }])[1].marks.map((m) => m.kind)).toEqual(['play']);
  });
});

describe('dotsOf', () => {
  const day = (...kinds) => kinds.map((kind, ms) => ({ snap: { kind }, ms }));
  const kindOf = (s) => s.kind;
  const seen = (list) => {
    const { dots, more } = dotsOf(list, kindOf);
    return [dots.map((m) => m.ms), more];
  };
  it('draws a few as they are', () => {
    expect(seen(day('auto', 'safety', 'auto', 'auto'))).toEqual([[0, 1, 2, 3], 0]);
    expect(seen([])).toEqual([[], 0]);
  });
  it('shows each sort a busy day has before a second of any, still in order', () => {
    expect(seen(day('safety', 'auto', 'auto', 'auto', 'auto', 'auto'))).toEqual([[0, 4, 5], 3]);
    expect(seen(day('manual', 'auto', 'session', 'auto', 'safety', 'auto'))).toEqual([[0, 2, 4], 3]);
    expect(seen(day('auto', 'auto', 'auto', 'auto', 'auto'))).toEqual([[2, 3, 4], 2]);
  });
});

const snap = (id, ms, comment = '', extra = {}) => ({ id, timestamp: iso(ms), comment, isSystemAuto: true, ...extra });

describe('branches', () => {
  it('reads where a branch came from in its first snapshot', () => {
    expect(branchOrigin({ name: 'main', snapshots: [snap('a', NOW - 10 * 24 * H)] })).toEqual({ kind: 'main', ms: NOW - 10 * 24 * H });
    expect(branchOrigin({ name: 'ng', snapshots: [snap('b', NOW - H), snap('a', NOW - 2 * H, 'Branch "ng" created from "main"')] })).toEqual({ kind: 'copied', from: 'main', ms: NOW - 2 * H });
    expect(branchOrigin({ name: 'conflict-steam-deck-1234', snapshots: [snap('c', NOW - 3 * H, 'Synced from peer: Steam Deck (Auto backup)')] })).toEqual({ kind: 'kept', peer: 'Steam Deck', ms: NOW - 3 * H });
    // One this device followed another onto began there, with a save of its own.
    expect(branchOrigin({ name: 'ng', snapshots: [snap('c', NOW - 3 * H, 'Synced from peer: Steam Deck (Auto backup)')] })).toEqual({ kind: 'made', ms: NOW - 3 * H });
    expect(branchOrigin({ name: 'ng', snapshots: [snap('c', NOW - 3 * H, 'Synced from peer: Steam Deck (docked) (Branch "ng" created from "main")')] })).toEqual({ kind: 'copied', from: 'main', ms: NOW - 3 * H });
    expect(branchOrigin({ name: 'other', snapshots: [snap('d', NOW - H, 'After playing for 40 min')] })).toEqual({ kind: 'made', ms: NOW - H });
    expect(branchOrigin({ name: 'fresh', snapshots: [] })).toEqual({ kind: 'empty', ms: 0 });
  });
  it('marks a branch on the timeline only when it began inside the window', () => {
    const game = {
      branches: {
        main: { name: 'main', snapshots: [snap('m', NOW - 3 * H)] },
        ng: { name: 'ng', snapshots: [snap('n', NOW - 2 * 24 * H, 'Branch "ng" created from "main"')] },
        old: { name: 'old', snapshots: [snap('o', NOW - 60 * 24 * H)] }
      }
    };
    expect(branchMarks(game, win).map((m) => [m.name, m.day])).toEqual([['ng', 11]]);
  });
  it('says who is on a branch: this device by its own choice, others as of their last sync', () => {
    const game = { activeBranch: 'main', peerBranches: { deck: { branch: 'main', seenMs: 5 }, laptop: { branch: 'ng', seenMs: 6 }, gone: { branch: 'main', seenMs: 7 } } };
    const peers = { deck: { name: 'Steam Deck' }, laptop: { name: 'Laptop' } };
    expect(devicesOn('main', game, peers, 'Gaming PC')).toEqual([
      { name: 'Gaming PC', here: true, seenMs: 0 },
      { name: 'Steam Deck', here: false, seenMs: 5 }
    ]);
    expect(devicesOn('ng', game, peers, 'Gaming PC').map((d) => d.name)).toEqual(['Laptop']);
  });
  it('finds a branch’s newest snapshot', () => {
    expect(latestOf({ snapshots: [snap('a', NOW - 2 * H), snap('b', NOW - H)] }).id).toBe('b');
    expect(latestOf({ snapshots: [] })).toBeNull();
  });
});

describe('snapshotsByDay', () => {
  it('puts each snapshot inside the window on its day, oldest first, from every branch', () => {
    const game = { branches: { main: { name: 'main', snapshots: [snap('b', NOW - H), snap('a', NOW - 3 * H), snap('y', NOW - 26 * H), snap('x', NOW - 90 * 24 * H)] }, ng: { name: 'ng', snapshots: [snap('c', NOW - 2 * H)] } } };
    const days = snapshotsByDay(game, win);
    expect(days.length).toBe(14);
    expect(days[13].map((m) => [m.snap.id, m.snap.branch])).toEqual([
      ['a', 'main'],
      ['c', 'ng'],
      ['b', 'main']
    ]);
    expect(days[12].map((m) => m.snap.id)).toEqual(['y']);
    expect(days.flat().length).toBe(4);
  });
});

describe('heroStatus', () => {
  const peers = { deck: { id: 'deck', name: 'Steam Deck' }, laptop: { id: 'laptop', name: 'Laptop' } };
  const synced = { lastSyncedWith: { deck: iso(NOW - H) } };
  it('puts playing, then syncing, then a choice waiting first', () => {
    expect(heroStatus({ game: { playingSince: iso(NOW) }, peers, activity: { state: 'running' } }).kind).toBe('playing');
    expect(heroStatus({ game: {}, peers, activity: { state: 'running', percentage: 40 }, conflict: true })).toEqual({ kind: 'syncing', percentage: 40 });
    expect(heroStatus({ game: {}, peers, conflict: true }).kind).toBe('conflict');
    // Asked here comes before asked there, and either before what is quieter.
    expect(heroStatus({ game: {}, peers, conflict: true, there: ['Steam Deck'] }).kind).toBe('conflict');
    expect(heroStatus({ game: { playingSince: iso(NOW) }, peers, there: ['Steam Deck'] })).toEqual({ kind: 'there', devices: ['Steam Deck'] });
    expect(heroStatus({ game: {}, peers, activity: { state: 'running', percentage: 40 }, there: ['Steam Deck'] }).kind).toBe('syncing');
  });
  it('asks for the choice while the game is played: nothing is sent on until it is made', () => {
    expect(heroStatus({ game: { playingSince: iso(NOW) }, peers, conflict: true }).kind).toBe('conflict');
  });
  it('says the save is sent on after playing only when it is', () => {
    const game = { playingSince: iso(NOW) };
    expect(heroStatus({ game, peers }).syncs).toBe(true);
    expect(heroStatus({ game: { ...game, autoSync: false }, peers }).syncs).toBe(false);
    expect(heroStatus({ game, peers: {} }).syncs).toBe(false);
  });
  it('is not synced while its folder is gone or its files were deleted, and says when it last was', () => {
    const stopped = { kind: 'stopped', device: 'Steam Deck', ms: NOW - H };
    expect(heroStatus({ game: { ...synced, savePathMissing: true }, peers })).toEqual(stopped);
    expect(heroStatus({ game: { ...synced, savePathMissing: true, saveDriveMissing: true }, peers })).toEqual(stopped);
    expect(heroStatus({ game: { ...synced, emptied: { state: 'held' } }, peers, conflict: true })).toEqual(stopped);
    expect(heroStatus({ game: { savePathMissing: true }, peers })).toEqual({ kind: 'stopped' });
    expect(heroStatus({ game: { ...synced, emptied: { state: 'fetching' } }, peers }).kind).toBe('restoring');
    expect(heroStatus({ game: { savePathMissing: true }, peers: {} }).kind).toBe('alone');
  });
  it('says that the last sync failed, and that a game is set not to sync by itself', () => {
    expect(heroStatus({ game: synced, peers, activity: { state: 'error' } }).kind).toBe('failed');
    expect(heroStatus({ game: synced, peers, activity: { state: 'error', reason: 'shape' } }).kind).toBe('refused');
    expect(heroStatus({ game: { ...synced, autoSync: false }, peers })).toEqual({ kind: 'off', device: 'Steam Deck', ms: NOW - H });
    expect(heroStatus({ game: { autoSync: false }, peers })).toEqual({ kind: 'off' });
  });
  it('names the device last synced with, and counts the rest', () => {
    const game = { lastSyncedWith: { deck: iso(NOW - H), laptop: iso(NOW - 2 * H) } };
    expect(heroStatus({ game, peers })).toEqual({ kind: 'synced', device: 'Steam Deck', ms: NOW - H, others: 1 });
  });
  it('tells never synced from no devices at all', () => {
    expect(heroStatus({ game: {}, peers }).kind).toBe('never');
    expect(heroStatus({ game: {}, peers: {} }).kind).toBe('alone');
  });
});

describe('the mark beside the status line', () => {
  it('is there for every kind of it', () => {
    const icons = statusIcon.match(/const ICONS = \{([^}]*)\}/)[1];
    const body = source.slice(source.indexOf('export function heroStatus('), source.indexOf('/** heroStatus in words'));
    const kinds = [...body.matchAll(/kind: ([^,}]+)/g)].flatMap((m) => [...m[1].matchAll(/(?<!=== )'([a-z]+)'/g)].map((k) => k[1]));
    expect(kinds).toEqual(expect.arrayContaining(['refused', 'failed', 'synced', 'alone']));
    expect(kinds).not.toContain('shape');
    for (const kind of kinds) expect(icons, kind).toMatch(new RegExp(`\\b${kind}:`));
  });
});

describe('heroStatusText', () => {
  const t = (key, args) => (args ? `${key} ${JSON.stringify(args)}` : key);
  const say = (status) => heroStatusText(status, t, (ms) => `at ${ms}`);
  it('names the device last synced with where there is one', () => {
    for (const kind of ['stopped', 'off']) {
      expect(say({ kind })).toBe(`game.hero.${kind}`);
      expect(say({ kind, device: 'Deck', ms: 5 })).toBe(`game.hero.${kind}Since {"device":"Deck","when":"at 5"}`);
    }
    expect(say({ kind: 'synced', device: 'Deck', ms: 5, others: 0 })).toBe('game.hero.synced {"device":"Deck","when":"at 5"}');
    expect(say({ kind: 'synced', device: 'Deck', ms: 5, others: 2 })).toBe('game.hero.syncedMore {"device":"Deck","when":"at 5","n":2}');
  });
  it('promises a sync after playing only when there is one', () => {
    expect(say({ kind: 'playing', syncs: true })).toBe('game.hero.playing');
    expect(say({ kind: 'playing', syncs: false })).toBe('game.hero.playingKept');
  });
});

describe('playedTotal', () => {
  it('adds every device’s time, falling back to this device’s', () => {
    expect(playedTotal({ devices: [{ playtimeMs: 2 * H }, { playtimeMs: H }] }, { playtimeMs: 5 })).toBe(3 * H);
    expect(playedTotal(null, { playtimeMs: 5 })).toBe(5);
  });
});
