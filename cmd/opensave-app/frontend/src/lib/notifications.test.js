import { describe, expect, it } from 'vitest';
import {
  arrivalMessage,
  autoSyncNote,
  canDismiss,
  clearAllHappened,
  dismissOne,
  exampleEvent,
  happened,
  incompleteSnapshotsMessage,
  loadCleared,
  loadSeenAt,
  newsLines,
  notCleared,
  saveCleared,
  saveSeenAt,
  stillAsked,
  updateNews,
  waitingOnYou,
  ARRIVAL_QUIET_MS,
  NOTIFY_KINDS,
  SWITCH_NOTE_MS
} from './notifications.js';
import { translate } from './i18n.js';
import en from '../locales/en.json';
import zhHans from '../locales/zh-Hans.json';
import zhHant from '../locales/zh-Hant.json';

const say = (key, params) => translate(en, key, params, new Intl.PluralRules('en'));
const now = Date.UTC(2026, 8, 25, 12);
const ago = (ms) => `${Math.round((now - ms) / 60_000)} min ago`;

const games = {
  hades: { id: 'hades', name: 'Hades', branches: { main: { snapshots: [{ id: 's1', problem: 'damaged' }] } } },
  celeste: { id: 'celeste', name: 'Celeste', emptied: { state: 'held' }, branches: {} },
  tunic: { id: 'tunic', name: 'Tunic', savePathMissing: true, branches: {} }
};

describe('notifications', () => {
  it('lists what is waiting on you, most pressing first', () => {
    const w = waitingOnYou({
      games,
      conflicts: { hades: {} },
      pairingRequests: [{ peerId: 'p', deviceName: 'Steam Deck' }],
      newGames: [{ name: 'Balatro' }]
    }, say);
    expect(w.map((x) => x.kind)).toEqual(['conflict', 'emptied', 'pair', 'missing', 'damaged', 'new']);
    expect(w.map((x) => x.id.split(':')[0])).toEqual(w.map((x) => x.kind));
    // Review opens the conflict itself, over whatever page is showing.
    expect(w[0]).toMatchObject({ title: 'Hades: choose a save', go: { view: 'conflict', params: { gameId: 'hades' } } });
    expect(w.find((x) => x.kind === 'damaged').title).toBe("Hades: 1 snapshot can't be restored");
  });

  it('names the device the other save is on', () => {
    const [c, l] = waitingOnYou({
      games,
      conflicts: { hades: { peer: { name: 'Steam Deck' } } },
      locationConflicts: [{ gameId: 'hades', root: 'config', peer: { name: 'Laptop' } }]
    }, say);
    expect(c.detail).toBe('Different here and on Steam Deck');
    expect(c.line).toBe('Its saves here and on Steam Deck are different. Neither one is deleted.');
    expect(l.detail).toBe('“config” is different here and on Laptop');
  });

  it('says where a choice made here is still asked', () => {
    const deck = { id: 'd', name: 'Steam Deck' };
    const [w, l] = waitingOnYou({ games, waitingThere: [{ gameId: 'hades', root: '', peer: deck }, { gameId: 'hades', root: 'config', peer: deck }] }, say);
    expect(w).toMatchObject({
      kind: 'there',
      tone: 'warn',
      gameId: 'hades',
      title: 'Hades: choose on Steam Deck too',
      detail: 'It still has its own save',
      line: "You kept this PC's save. Steam Deck still has its own and is waiting for your answer there.",
      go: { view: 'game', params: { gameId: 'hades' } }
    });
    expect(l.title).toBe(w.title);
    expect(l.detail).toBe('It still has its own “config”');
    expect(l.id).not.toBe(w.id);
    expect(canDismiss(w)).toBe(false);
  });

  it('is one line however many devices still have their own', () => {
    const there = (...names) => names.map((name, i) => ({ gameId: 'hades', root: '', peer: { id: `p${i}`, name } }));
    const list = waitingOnYou({ games, waitingThere: there('Steam Deck', 'Laptop', 'Office PC', 'Old laptop') }, say);
    expect(list.filter((x) => x.kind === 'there')).toHaveLength(1);
    expect(list[0]).toMatchObject({
      title: 'Hades: choose on 4 other devices too',
      detail: 'Steam Deck, Laptop and 2 more',
      line: "You kept this PC's save. Steam Deck, Laptop and 2 more still have their own and are waiting for your answer there."
    });
  });

  it('lists new games as one thing, by name', () => {
    const one = waitingOnYou({ newGames: [{ name: 'Balatro' }] }, say);
    expect(one[0]).toMatchObject({ title: '1 new game found', detail: 'Balatro' });
    expect(one[0].line).toBe("Balatro has saves OpenSave isn't keeping yet. Nothing is tracked until you choose.");
    const many = waitingOnYou({ newGames: ['A', 'B', 'C', 'D', 'E'].map((name) => ({ name })) }, say);
    expect(many).toHaveLength(1);
    expect(many[0]).toMatchObject({ title: '5 new games found', detail: 'A, B, C and 2 more' });
  });

  it('warns that a save on offer would replace what was played here', () => {
    const offer = { gameId: 'celeste', snapshotId: 's9', gameName: 'Celeste', deviceName: 'Laptop', savedAt: '2026-12-01T10:00:00Z', provider: 'dropbox' };
    const said = (o) => waitingOnYou({ games, cloudOffers: [o] }, say, () => '2 days ago').find((x) => x.kind === 'offer');
    expect(said(offer)).toMatchObject({ tone: 'info', title: 'Celeste: newer save from Laptop', line: 'Saved 2 days ago, in Dropbox' });
    expect(said({ ...offer, provider: 'local' }).line).toBe('Saved 2 days ago, in your backup folder');
    expect(said({ ...offer, provider: 'webhook' }).line).toBe('Saved 2 days ago, in your cloud backup');
    expect(said({ ...offer, diverged: true })).toMatchObject({ tone: 'warn', line: say('cloudOffer.diverged', { device: 'Laptop' }) });
  });

  it('counts no update: nothing waits on one', () => {
    expect(updateNews({ latest: '2.5.0', current: '2.4.0' }, say)).toMatchObject({ id: 'update:2.5.0', title: 'OpenSave 2.5.0 is available', detail: "You're on 2.4.0" });
    expect(updateNews(null, say)).toBeNull();
    expect(updateNews({ current: '2.4.0' }, say)).toBeNull();
  });

  it('does not ask about a game whose drive this device does not have', () => {
    const w = waitingOnYou({ games: { ark: { id: 'ark', name: 'ARK', savePathMissing: true, saveDriveMissing: true, branches: {} } } }, say);
    expect(w).toEqual([]);
  });

  it('turns activity into events, unread since the bell was last opened', () => {
    const items = [
      { kind: 'received', gameId: 'hades', device: 'Steam Deck', files: 2, atMs: now - 60_000 },
      { kind: 'sent', gameId: 'hades', device: 'Steam Deck', files: 2, atMs: now - 50_000 },
      { kind: 'cloud-pulled', gameId: 'celeste', device: 'Laptop', atMs: now - 3_600_000 },
      { kind: 'received', gameId: 'gone', device: 'X', files: 1, atMs: now - 1000 },
      { kind: 'received', gameId: 'hades', device: 'Deck', files: 1, atMs: now - 30 * 86_400_000 }
    ];
    const ev = happened(items, games, now - 600_000, now);
    expect(ev.map((e) => e.id)).toEqual([`received:hades:${now - 60_000}`, `cloud-pulled:celeste:${now - 3_600_000}`]);
    expect(ev.map((e) => e.unread)).toEqual([true, false]);
    expect(newsLines(ev, say, ago, now).map((l) => [l.title, l.detail])).toEqual([
      ['Hades got 2 files from Steam Deck', '1 min ago'],
      ['Celeste came over from Laptop', 'From the cloud, 60 min ago']
    ]);
  });

  it('says the same thing happening again once, the latest', () => {
    const at = (min, more) => ({ kind: 'conflict', gameId: 'hades', device: 'Steam Deck', atMs: now - min * 60_000, ...more });
    const lines = (items, seenAt = 0) => newsLines(happened(items, games, seenAt, now), say, ago, now);
    // Whichever device it was about, and with other things in between.
    const [hades, celeste, ...rest] = lines([at(1), at(5, { gameId: 'celeste' }), at(20, { device: 'Laptop' }), at(90)], now - 10 * 60_000);
    expect(rest).toEqual([]);
    expect(hades).toMatchObject({ title: 'Hades needed a decision', detail: '1 min ago', unread: true });
    expect(hades.ids).toEqual([`conflict:hades:${now - 60_000}`, `conflict:hades:${now - 20 * 60_000}`, `conflict:hades:${now - 90 * 60_000}`]);
    expect(celeste).toMatchObject({ title: 'Celeste needed a decision', detail: '5 min ago', unread: true });
    // Read once all of it is.
    expect(lines([at(1), at(20)], now).map((l) => l.unread)).toEqual([false]);
  });

  it('does not say again under Earlier what is still asked at the top', () => {
    const [clash, emptied, got] = happened([{ kind: 'conflict', gameId: 'hades', atMs: now }, { kind: 'emptied', gameId: 'hades', atMs: now }, { kind: 'received', gameId: 'hades', atMs: now }], games, 0, now);
    expect([clash, emptied, got].map((e) => stillAsked(e, []))).toEqual([false, false, false]);
    expect([clash, emptied, got].map((e) => stillAsked(e, [{ kind: 'conflict', gameId: 'hades' }]))).toEqual([true, false, false]);
    // A save folder of its own that differs is the same question.
    expect(stillAsked(clash, [{ kind: 'location', gameId: 'hades' }])).toBe(true);
    expect(stillAsked(emptied, [{ kind: 'emptied', gameId: 'hades' }])).toBe(true);
    expect(stillAsked(clash, [{ kind: 'conflict', gameId: 'celeste' }])).toBe(false);
  });

  it('keeps apart what came from different devices, and counts files only when they agree', () => {
    const got = (device, files, more) => ({ kind: 'received', gameId: 'hades', device, files, bytes: 19_968, atMs: now - 60_000, ...more });
    const titles = (...items) => newsLines(happened(items, games, 0, now), say, ago, now).map((l) => l.title);
    expect(titles(got('Steam Deck', 1), got('Laptop', 1))).toEqual(['Hades got 1 file from Steam Deck', 'Hades got 1 file from Laptop']);
    expect(titles(got('Steam Deck', 2), got('Steam Deck', 2))).toEqual(['Hades got 2 files from Steam Deck']);
    expect(titles(got('Steam Deck', 2), got('Steam Deck', 5))).toEqual(['Hades got files from Steam Deck']);
    expect(titles(got('Steam Deck', 2, { detail: 'in its "config" location' }), got('Steam Deck', 2))).toEqual(['Hades (config) got 2 files from Steam Deck', 'Hades got 2 files from Steam Deck']);
    expect(newsLines(happened([got('Steam Deck', 1)], games, 0, now), say, ago, now)[0].detail).toBe('19.5 KB, 1 min ago');
  });

  it('says every kind of news in every language, with nothing left out', () => {
    const items = NOTIFY_KINDS.flatMap((kind) => [
      { kind, gameId: 'hades', device: 'Laptop', files: 2, bytes: 10, atMs: now - 1000, ...(kind === 'restored' ? { detail: 's1|2026-09-20T10:00:00Z' } : {}) },
      { kind, gameId: 'celeste', device: 'Laptop', atMs: now - 2000 }
    ]);
    for (const [lang, catalog] of [['en', en], ['zh-Hans', zhHans], ['zh-Hant', zhHant]]) {
      const tr = (key, params) => translate(catalog, key, params, new Intl.PluralRules(lang));
      // Each on its own: a switch turned off and on is one line together.
      const lines = [exampleEvent(now), ...happened(items, games, 0, now)].flatMap((e) => newsLines([e], tr, ago, now));
      expect(lines).toHaveLength(items.length + 1);
      for (const l of lines) {
        expect(l.title).toMatch(/Hades|Celeste/);
        expect(l.title + l.detail).not.toMatch(/[{}]|notifications\.|activity\.|undefined/);
      }
    }
  });

  it('remembers when the bell was opened', () => {
    const mem = new Map();
    const storage = { getItem: (k) => mem.get(k) ?? null, setItem: (k, v) => mem.set(k, v) };
    expect(loadSeenAt(storage)).toBe(0);
    saveSeenAt(1234, storage);
    expect(loadSeenAt(storage)).toBe(1234);
  });
});

describe('a save arriving', () => {
  it('is said once in a while for each game, not at every save the other device makes', () => {
    const shown = {};
    const t0 = 1_000_000;
    const ev = { kind: 'received', gameId: 'hades', device: 'Steam Deck', files: 2 };
    expect(arrivalMessage(ev, games, shown, say, t0)).toBe('Hades: got 2 files from Steam Deck');
    expect(arrivalMessage(ev, games, shown, say, t0 + 60_000)).toBeNull();
    expect(arrivalMessage({ ...ev, gameId: 'celeste' }, games, shown, say, t0 + 60_000)).toBe('Celeste: got 2 files from Steam Deck');
    expect(arrivalMessage(ev, games, shown, say, t0 + ARRIVAL_QUIET_MS + 1)).not.toBeNull();
    expect(arrivalMessage({ ...ev, kind: 'sent' }, games, {}, say, t0)).toBeNull();
  });
});

describe('automatic sync turned on another device', () => {
  const off = { kind: 'auto-sync-off', gameId: 'hades', device: 'Steam Deck', atMs: now - 60_000 };

  it('is said in the corner, with who did it', () => {
    const said = {};
    expect(autoSyncNote(off, games, said, say, now)).toMatchObject({
      title: 'Automatic sync is off for Hades',
      detail: 'Steam Deck turned it off for all your devices',
      game: 'hades'
    });
    expect(autoSyncNote({ ...off, kind: 'auto-sync-on' }, games, said, say, now)).toMatchObject({
      title: 'Automatic sync is back on for Hades',
      detail: 'Steam Deck turned it back on'
    });
  });

  it('is one note for several at once, counting the games', () => {
    const said = {};
    const first = autoSyncNote(off, games, said, say, now);
    const both = autoSyncNote({ ...off, gameId: 'celeste' }, games, said, say, now + 200);
    expect(both).toMatchObject({ key: first.key, title: 'Automatic sync is off for 2 games', game: null });
    // The same game again is not another one.
    expect(autoSyncNote(off, games, said, say, now + 400).title).toBe('Automatic sync is off for 2 games');
    // Another device's, and one much later, are notes of their own.
    expect(autoSyncNote({ ...off, device: 'Laptop' }, games, said, say, now + 400)).toMatchObject({ game: 'hades' });
    expect(autoSyncNote(off, games, said, say, now + 400 + SWITCH_NOTE_MS).title).toBe('Automatic sync is off for Hades');
  });

  it('is nothing to say on the device it was turned on, nor for a game not here', () => {
    expect(autoSyncNote({ ...off, device: undefined }, games, {}, say, now)).toBeNull();
    expect(autoSyncNote({ ...off, gameId: 'gone' }, games, {}, say, now)).toBeNull();
    expect(autoSyncNote({ ...off, kind: 'received' }, games, {}, say, now)).toBeNull();
    expect(happened([{ ...off, device: undefined }], games, 0, now)).toEqual([]);
  });

  it('is in the bell, and in the timeline under syncs', () => {
    const [line] = newsLines(happened([off], games, 0, now), say, ago, now);
    expect(line).toMatchObject({ title: 'Hades: automatic sync off', detail: 'Steam Deck turned it off, 1 min ago', unread: true });
    const [back] = newsLines(happened([{ ...off, kind: 'auto-sync-on' }], games, 0, now), say, ago, now);
    expect(back).toMatchObject({ title: 'Hades: automatic sync on', detail: 'Steam Deck turned it back on, 1 min ago' });
  });

  it('is one line in the bell for a game, the way the switch is now', () => {
    const turned = (kind, min, more) => ({ ...off, kind, atMs: now - min * 60_000, ...more });
    const items = [turned('auto-sync-on', 1), turned('auto-sync-off', 2, { gameId: 'celeste' }), turned('auto-sync-off', 5, { device: 'Laptop' }), turned('auto-sync-on', 9)];
    const lines = newsLines(happened(items, games, 0, now), say, ago, now);
    expect(lines.map((l) => [l.title, l.detail])).toEqual([
      ['Hades: automatic sync on', 'Steam Deck turned it back on, 1 min ago'],
      ['Celeste: automatic sync off', 'Steam Deck turned it off, 2 min ago']
    ]);
    // Put away, all of it goes.
    expect(lines[0].ids).toHaveLength(3);
  });
});

describe('a missing save folder found on another drive', () => {
  it('waits for a yes, whether or not the drive it was on exists', () => {
    const w = waitingOnYou({ games: { ark: { id: 'ark', name: 'ARK', savePathMissing: true, saveDriveMissing: true, relocateSuggestion: 'E:\SteamLibrary\ARK', branches: {} } } }, say);
    const r = w.find((x) => x.id.startsWith('relocate:'));
    expect(r?.title).toContain('E:\SteamLibrary\ARK');
    expect(r?.go).toEqual({ view: 'game', params: { gameId: 'ark' } });
  });
  it('is one thing to answer, not also a missing folder', () => {
    const w = waitingOnYou({ games: { ark: { id: 'ark', name: 'ARK', savePathMissing: true, relocateSuggestion: 'E:/SteamLibrary/ARK', branches: {} } } }, say);
    expect(w.map((x) => x.kind)).toEqual(['relocate']);
  });
});

describe('incompleteSnapshotsMessage', () => {
  const t = (key, params) => translate(en, key, params, new Intl.PluralRules('en'));

  it('names the game and the files it holds open', () => {
    expect(incompleteSnapshotsMessage({ gameName: 'Hades', files: ['save.lock'], count: 1 }, t)).toBe(
      'Not being backed up — Close Hades: it keeps save.lock open'
    );
  });

  it('says how many more there are than it names', () => {
    const one = incompleteSnapshotsMessage({ gameName: 'Hades', files: ['a', 'b', 'c'], count: 4 }, t);
    expect(one).toContain('keeps a, b, c and one more file open');
    const more = incompleteSnapshotsMessage({ gameName: 'Hades', files: ['a', 'b', 'c'], count: 9 }, t);
    expect(more).toContain('keeps a, b, c and 6 more files open');
  });
});

describe('clearing the bell', () => {
  const ev = (id, atMs) => ({ id, atMs });
  const store = () => {
    const m = new Map();
    return { getItem: (k) => (m.has(k) ? m.get(k) : null), setItem: (k, v) => m.set(k, v) };
  };

  it('dismisses news but never a problem', () => {
    for (const id of ['new:Hades', 'update:2.5.0', 'offer:hades:snap_1']) expect(canDismiss({ id }), id).toBe(true);
    for (const id of ['conflict:hades', 'location:hades:config', 'emptied:hades', 'missing:hades', 'damaged:hades', 'pair:node_1', 'relocate:hades:E:/Games/x'])
      expect(canDismiss({ id }), id).toBe(false);
  });

  it('hides a dismissed item, and everything up to a clear-all', () => {
    const list = [ev('received:a:100', 100), ev('received:a:200', 200), ev('received:a:300', 300), { id: 'update:2.5.0' }];
    let cleared = { before: 0, ids: [] };
    const listed = new Set(list.map((x) => x.id));
    cleared = dismissOne(cleared, 'received:a:300', listed);
    expect(notCleared(list, cleared).map((x) => x.id)).toEqual(['received:a:100', 'received:a:200', 'update:2.5.0']);
    cleared = clearAllHappened(cleared, 250, listed);
    // What happened after the clear still shows; what waits on you is not
    // passed by a clear of what happened.
    expect(notCleared([...list, ev('received:a:400', 400)], cleared).map((x) => x.id)).toEqual(['update:2.5.0', 'received:a:400']);
  });

  it('shows the next one of the same kind', () => {
    let cleared = dismissOne({ before: 0, ids: [] }, 'update:2.5.0', new Set(['update:2.5.0']));
    expect(notCleared([{ id: 'update:2.5.0' }], cleared)).toEqual([]);
    expect(notCleared([{ id: 'update:2.6.0' }], cleared)).toEqual([{ id: 'update:2.6.0' }]);
  });

  it('forgets ids of what is no longer listed', () => {
    let cleared = { before: 0, ids: ['update:2.4.0', 'new:Old'] };
    cleared = dismissOne(cleared, 'update:2.5.0', new Set(['update:2.5.0', 'new:Old']));
    expect(cleared.ids.sort()).toEqual(['new:Old', 'update:2.5.0']);
  });

  it('is kept across a restart, and survives storage that refuses', () => {
    const s = store();
    saveCleared({ before: 5, ids: ['new:Hades'] }, s);
    expect(loadCleared(s)).toEqual({ before: 5, ids: ['new:Hades'] });
    expect(loadCleared({ getItem: () => 'not json' })).toEqual({ before: 0, ids: [] });
    expect(loadCleared({ getItem: () => { throw new Error('no'); } })).toEqual({ before: 0, ids: [] });
    expect(() => saveCleared({ before: 1, ids: [] }, { setItem: () => { throw new Error('no'); } })).not.toThrow();
  });
});

describe('the words for what needs you', () => {
  // One of every case at once.
  const everything = {
    games: {
      hades: { id: 'hades', name: 'Hades', emptied: { state: 'held' }, branches: { main: { snapshots: [{ id: 's1', problem: 'damaged' }] } } },
      tunic: { id: 'tunic', name: 'Tunic', savePathMissing: true, saveDriveMissing: true, relocateSuggestion: 'E:/SteamLibrary/Tunic', branches: {} },
      celeste: { id: 'celeste', name: 'Celeste', savePathMissing: true, branches: {} }
    },
    conflicts: { hades: {} },
    locationConflicts: [{ gameId: 'hades', root: 'Saves' }],
    pairingRequests: [{ peerId: 'p', deviceName: 'Steam Deck', address: '10.0.0.2' }],
    cloudOffers: [{ gameId: 'celeste', snapshotId: 's9', gameName: 'Celeste', deviceName: 'Laptop', savedAt: '2026-12-01T10:00:00Z' }],
    newGames: [{ name: 'Balatro' }]
  };

  it.each([['en', en], ['zh-Hans', zhHans], ['zh-Hant', zhHant]])('are whole in %s: every title, short line and full line', (lang, catalog) => {
    const t = (key, params) => translate(catalog, key, params, new Intl.PluralRules(lang));
    const listed = waitingOnYou(everything, t, () => 'then');
    expect(listed.map((x) => x.kind)).toEqual(['conflict', 'location', 'emptied', 'pair', 'offer', 'relocate', 'missing', 'damaged', 'new']);
    for (const item of listed) {
      for (const text of [item.title, item.detail, item.line]) {
        expect(text, `${item.kind} says "${text}"`).toBeTruthy();
        // A key the catalog lacks comes back as itself; a value nobody gave stays in braces.
        expect(text, item.kind).not.toMatch(/^[a-zA-Z]+\.[a-zA-Z.]+$|[{}]|undefined/);
      }
    }
  });

  it('are none when nothing waits', () => {
    expect(waitingOnYou({}, say)).toEqual([]);
    expect(waitingOnYou(undefined, say)).toEqual([]);
  });
});
