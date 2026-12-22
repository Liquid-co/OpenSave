import { describe, expect, it } from 'vitest';
import {
  arrivalMessage,
  canDismiss,
  clearAllHappened,
  dismissOne,
  happened,
  incompleteSnapshotsMessage,
  loadCleared,
  loadSeenAt,
  notCleared,
  saveCleared,
  saveSeenAt,
  updateNews,
  waitingOnYou,
  ARRIVAL_QUIET_MS
} from './notifications.js';
import { translate } from './i18n.js';
import en from '../locales/en.json';
import zhHans from '../locales/zh-Hans.json';
import zhHant from '../locales/zh-Hant.json';

const say = (key, params) => translate(en, key, params, new Intl.PluralRules('en'));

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
    const now = Date.UTC(2026, 8, 25, 12);
    const items = [
      { kind: 'received', gameId: 'hades', device: 'Steam Deck', files: 2, atMs: now - 60_000 },
      { kind: 'sent', gameId: 'hades', device: 'Steam Deck', files: 2, atMs: now - 50_000 },
      { kind: 'cloud-pulled', gameId: 'celeste', device: 'Laptop', atMs: now - 3_600_000 },
      { kind: 'received', gameId: 'gone', device: 'X', files: 1, atMs: now - 1000 },
      { kind: 'received', gameId: 'hades', device: 'Deck', files: 1, atMs: now - 30 * 86_400_000 }
    ];
    const ev = happened(items, games, now - 600_000, now);
    expect(ev.map((e) => e.title)).toEqual(['Hades: got 2 files from Steam Deck', "Celeste: brought Laptop's newer save from the cloud"]);
    expect(ev.map((e) => e.unread)).toEqual([true, false]);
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
      '"Hades": automatic snapshots keep missing save.lock, which the game holds open. Until those can be read, usually once the game is closed, its changes are not backed up or synced.'
    );
  });

  it('says how many more there are than it names', () => {
    const one = incompleteSnapshotsMessage({ gameName: 'Hades', files: ['a', 'b', 'c'], count: 4 }, t);
    expect(one).toContain('missing a, b, c and one more file, which');
    const more = incompleteSnapshotsMessage({ gameName: 'Hades', files: ['a', 'b', 'c'], count: 9 }, t);
    expect(more).toContain('missing a, b, c and 6 more files, which');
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
