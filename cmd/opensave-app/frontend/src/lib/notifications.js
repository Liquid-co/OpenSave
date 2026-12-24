// The notification hub (components/NotificationHub.svelte): everything worth
// telling you, in one place behind the bell.
//
// Two sorts. Things waiting on you — a conflict, an emptied save, a device
// asking to pair, a newer save offered from the cloud, games found, a
// folder gone, a snapshot that cannot be restored — come from the app's state
// and stay until they are dealt with; there is nothing to mark read about a
// question still open. They are one list, wherever it shows (lib/needsyou.js),
// and its length is the number on the bell. Things that happened — a save arriving
// from another device, one brought from the cloud, a deletion made
// elsewhere, a restore — come from the activity history (lib/timeline.js)
// and are unread until the bell has been opened since.
import { writable } from 'svelte/store';
import { emptiedName } from './emptied.js';
import { whenLabel } from './snapshots.js';
import { fmtSize } from './format.js';

/** Activity kinds worth a notification; the rest stay on the timeline. */
export const NOTIFY_KINDS = ['received', 'cloud-pulled', 'deleted', 'restored', 'emptied', 'conflict', 'auto-sync-off', 'auto-sync-on'];

/** A game's "Sync automatically" switch turned on another device. Turned
 *  here, it is no news. */
const turnedElsewhere = (ev) => (ev?.kind === 'auto-sync-off' || ev?.kind === 'auto-sync-on') && !!ev.device;

/** How far back "Earlier" reaches. */
export const NOTIFY_DAYS = 14;

/** Asks the bell to open its panel: the Library's "Review" does this. */
export const openBell = writable(false);

/** Names as a list: "Hades, Celeste and Tunic", or "… and 4 more". */
export function nameList(names, t, most = 3) {
  const all = names.length > most ? [...names.slice(0, most), t('newGames.more', { n: names.length - most })] : names;
  if (all.length < 2) return all[0] ?? '';
  return all.slice(0, -1).join(t('newGames.listSep')) + t('newGames.listAnd') + all[all.length - 1];
}

/** The same for devices, which are fewer: up to three, or two and how many
 *  more. */
export const deviceList = (names, t) => nameList(names, t, names.length > 3 ? 2 : 3);

/** What waitingThere lists, one entry for each save however many devices still
 *  have their own version of it: [{gameId, root, devices: [name]}]. */
export function groupThere(waitingThere = [], unnamed = '') {
  const by = new Map();
  for (const w of waitingThere) {
    const key = `${w.gameId}:${w.root ?? ''}`;
    if (!by.has(key)) by.set(key, { gameId: w.gameId, root: w.root ?? '', devices: [] });
    by.get(key).devices.push(w.peer?.name || unnamed);
  }
  return [...by.values()];
}

/** The devices that still ask about a game answered here, by name. */
export const stillAsking = (waitingThere, gameId, t) => [
  ...new Set(waitingThere.filter((w) => w.gameId === gameId).map((w) => w.peer?.name || t('notifications.waiting.anotherDevice')))
];

/** Where a save on offer is kept: "Dropbox", "your backup folder". */
export const offerPlace = (provider, t) =>
  provider === 'local' || provider === 'webdav'
    ? t('cloudOffer.where.' + provider)
    : ['google_drive', 'onedrive', 'dropbox'].includes(provider)
      ? t('cloud.provider.' + provider)
      : t('cloudOffer.where.cloud');

/**
 * The things waiting on you, most pressing first, in the reader's words (`t`
 * is the translate function). `detail` is a few words, for a list with one
 * line each; `line` says the same in full, for the card on the Library.
 * @returns {{id: string, kind: string, tone: 'warn'|'info', title: string, detail: string, line: string, go: {view: string, params?: object}, gameId?: string}[]}
 */
export function waitingOnYou({ games = {}, conflicts = {}, locationConflicts = [], waitingThere = [], pairingRequests = [], cloudOffers = [], newGames = [] } = {}, t, ago = () => '') {
  const out = [];
  const add = (kind, key, item) => out.push({ id: `${kind}:${key}`, kind, tone: 'warn', ...item });
  const name = (id) => games[id]?.name ?? t('notifications.waiting.aGame');
  const elsewhere = (device) => device || t('notifications.waiting.anotherDevice');
  const page = (id) => ({ view: 'game', params: { gameId: id } });
  for (const [id, c] of Object.entries(conflicts)) {
    const device = elsewhere(c?.peer?.name);
    add('conflict', id, {
      gameId: id,
      title: t('notifications.waiting.conflict', { game: name(id) }),
      detail: t('notifications.waiting.conflictDetail', { device }),
      line: t('home.needs.line.conflict', { device }),
      go: { view: 'conflict', params: { gameId: id } }
    });
  }
  for (const c of locationConflicts) {
    const device = elsewhere(c.peer?.name);
    add('location', `${c.gameId}:${c.root}`, {
      gameId: c.gameId,
      title: t('notifications.waiting.conflict', { game: name(c.gameId) }),
      detail: t('notifications.waiting.locationDetail', { root: c.root, device }),
      line: t('home.needs.line.location', { root: c.root, device }),
      go: { view: 'conflict', params: { gameId: c.gameId, root: c.root } }
    });
  }
  // Answered here, and still asked there. Nothing to press: it goes by itself.
  for (const w of groupThere(waitingThere, elsewhere())) {
    const n = w.devices.length;
    const device = deviceList(w.devices, t);
    add('there', `${w.gameId}:${w.root}`, {
      gameId: w.gameId,
      title: n > 1 ? t('notifications.waiting.thereMany', { game: name(w.gameId), n }) : t('notifications.waiting.there', { game: name(w.gameId), device }),
      detail:
        n > 1
          ? device
          : w.root
            ? t('notifications.waiting.thereLocationDetail', { root: w.root })
            : t('notifications.waiting.thereDetail'),
      line: t(`home.needs.line.there${w.root ? 'Location' : ''}${n > 1 ? 'Many' : ''}`, { root: w.root, device }),
      go: page(w.gameId)
    });
  }
  for (const g of Object.values(games)) {
    if (g.emptied?.state !== 'held') continue;
    add('emptied', g.id, {
      gameId: g.id,
      title: t('notifications.waiting.emptied', { game: emptiedName(g) }),
      detail: t('notifications.waiting.emptiedDetail'),
      line: t('game.header.emptiedBody'),
      go: page(g.id)
    });
  }
  for (const r of pairingRequests) {
    const device = r.deviceName || t('notifications.waiting.aDevice');
    add('pair', r.peerId, {
      tone: 'info',
      device: r.deviceType ?? '',
      title: t('notifications.waiting.pair', { device }),
      detail: t('notifications.waiting.pairDetail'),
      line: r.checkCode ? t('pairing.checkMatch', { device }) : r.isWan ? t('pairing.subInternet') : t('pairing.subFrom', { address: r.address ?? '' }),
      go: { view: 'devices' }
    });
  }
  for (const o of cloudOffers) {
    const device = elsewhere(o.deviceName);
    add('offer', `${o.gameId}:${o.snapshotId}`, {
      // Taking one that moved apart from the save here replaces what was
      // played on this device.
      tone: o.diverged ? 'warn' : 'info',
      gameId: o.gameId,
      offer: o,
      title: t('notifications.waiting.offer', { device, game: o.gameName || name(o.gameId) }),
      detail: t('notifications.waiting.offerDetail', { when: ago(o.savedAt) }),
      line: o.diverged ? t('cloudOffer.diverged', { device }) : t('cloudOffer.sub', { when: ago(o.savedAt), place: offerPlace(o.provider, t) }),
      go: { view: 'home' }
    });
  }
  for (const g of Object.values(games)) {
    // The same folder found on another drive here: offered, waiting for a yes.
    if (!g.savePathMissing || !g.relocateSuggestion) continue;
    add('relocate', `${g.id}:${g.relocateSuggestion}`, {
      gameId: g.id,
      title: t('notifications.waiting.relocate', { game: g.name, path: g.relocateSuggestion }),
      detail: t('notifications.waiting.relocateDetail'),
      line: t('game.header.relocateBody'),
      go: page(g.id)
    });
  }
  for (const g of Object.values(games)) {
    // A drive this device doesn't have is not waiting on anyone, and a folder
    // found elsewhere is asked about above: one thing, listed once.
    if (!g.savePathMissing || g.saveDriveMissing || g.relocateSuggestion) continue;
    add('missing', g.id, {
      gameId: g.id,
      title: t('notifications.waiting.missing', { game: g.name }),
      detail: t('notifications.waiting.missingDetail'),
      line: t('home.needs.line.missing'),
      go: page(g.id)
    });
  }
  for (const g of Object.values(games)) {
    const damaged = Object.values(g.branches ?? {}).flatMap((b) => (b.snapshots ?? []).filter((s) => s.problem)).length;
    if (!damaged) continue;
    add('damaged', g.id, {
      gameId: g.id,
      title: t('notifications.waiting.damaged', { n: damaged, game: g.name }),
      detail: t('notifications.waiting.damagedDetail'),
      line: t('home.needs.line.damaged', { n: damaged }),
      go: page(g.id)
    });
  }
  if (newGames.length) {
    const names = newGames.map((g) => g.name);
    add('new', names.join(','), {
      tone: 'info',
      title: t('notifications.waiting.new', { n: names.length }),
      detail: nameList(names, t),
      line: t('home.needs.line.new', { n: names.length, names: nameList(names, t) }),
      go: { view: 'home', params: { scan: true } }
    });
  }
  return out;
}

/** A newer OpenSave, as the bell says it, or null. News, not something that
 *  needs you: nothing waits on it, so it is in no count. */
export function updateNews(update, t) {
  if (!update?.latest) return null;
  return {
    id: `update:${update.latest}`,
    kind: 'update',
    tone: 'info',
    title: t('notifications.waiting.update', { version: update.latest }),
    detail: t('notifications.waiting.updateDetail', { current: update.current || t('notifications.waiting.anOlderVersion') }),
    go: { view: 'changelog' }
  };
}

/**
 * The things that happened, newest first, from the activity history: each
 * its own, to be put into words by newsLines.
 * @param {object[]} items GET /api/activity items
 * @param {Record<string, object>} games
 * @param {number} seenAt when the bell was last opened (ms)
 */
export function happened(items, games = {}, seenAt = 0, now = Date.now()) {
  const since = now - NOTIFY_DAYS * 86_400_000;
  return items
    .filter((it) => NOTIFY_KINDS.includes(it.kind) && it.atMs >= since && games[it.gameId] && (!it.kind.startsWith('auto-sync') || turnedElsewhere(it)))
    .map((it) => ({
      ...it,
      id: `${it.kind}:${it.gameId}:${it.atMs}`,
      game: games[it.gameId].name,
      unread: it.atMs > seenAt,
      go: { view: 'game', params: { gameId: it.gameId } }
    }));
}

/** Whether something that happened is still being asked about, at the top of
 *  the bell: a save to choose, an emptied save. Said there, it is not said
 *  again under "Earlier" until it is answered. */
export function stillAsked(e, waiting) {
  const asks = { conflict: ['conflict', 'location'], emptied: ['emptied'] }[e.kind];
  return !!asks && waiting.some((w) => w.gameId === e.gameId && asks.includes(w.kind));
}

/**
 * What happened as the bell lists it, in the reader's words. The same thing
 * happening to a game again is one line, the latest: a game played on the
 * other device saves every few minutes, and would otherwise push out
 * everything else. A switch turned off and on again is one line too, the way
 * it is now. Take out what was cleared first (notCleared), or a line may be
 * of something put away.
 * @param {(ms: number) => string} ago how long ago, in words
 * @returns {{id: string, ids: string[], title: string, detail: string, unread: boolean, atMs: number, gameId?: string, go: object|null}[]}
 */
export function newsLines(events, t, ago, now = Date.now()) {
  const same = new Map();
  for (const e of events) {
    // Which device it was about does not matter once it was decided, nor for
    // a switch, which all of them share.
    const key = e.example ? 'example' : turnedElsewhere(e) ? `switch|${e.gameId}` : [e.kind, e.gameId, ...(e.kind === 'conflict' ? [] : [e.device, e.detail])].join('|');
    same.set(key, [...(same.get(key) ?? []), e]);
  }
  return [...same.values()].map((all) => {
    const [e] = all;
    return {
      ...e,
      ids: all.map((x) => x.id),
      title: newsTitle(e, all.every((x) => x.files === e.files) ? e.files : 0, t, now),
      detail: e.example ? t('notifications.example.detail') : [newsDetail(e, t), ago(e.atMs)].filter(Boolean).join(', '),
      unread: all.some((x) => x.unread)
    };
  });
}

function newsTitle(e, files, t, now) {
  // One of the game's other save folders (internal/p2p/syncengine
  // locationDetail) is named after the game: "Hades (config)".
  const root = /^in its "(.+)" location$/.exec(e.detail ?? '')?.[1];
  const params = { game: root ? `${e.game} (${root})` : e.game, device: e.device ?? t('notifications.waiting.anotherDevice'), n: files };
  switch (e.kind) {
    case 'received':
      return t(files ? 'notifications.event.received' : 'notifications.event.receivedAny', params);
    case 'deleted':
      return t(files ? 'notifications.event.deleted' : 'notifications.event.deletedAny', params);
    case 'cloud-pulled':
      return t('notifications.event.cloudPulled', params);
    case 'emptied':
      return t('notifications.waiting.emptied', params);
    case 'restored': {
      // Its detail is the snapshot: its id, and when it was taken.
      const at = (e.detail ?? '').split('|')[1];
      return at ? t('notifications.event.restoredWhen', { ...params, when: whenLabel(at, new Date(now)) }) : t('notifications.event.restored', params);
    }
    case 'auto-sync-off':
      return t('notifications.event.autoSyncOff', params);
    case 'auto-sync-on':
      return t('notifications.event.autoSyncOn', params);
    default:
      return t('notifications.event.conflict', params);
  }
}

function newsDetail(e, t) {
  if (e.kind === 'received') return e.bytes ? fmtSize(e.bytes) : '';
  if (e.kind === 'cloud-pulled') return t('notifications.event.fromCloud');
  if (e.kind === 'auto-sync-off') return t('notifications.event.turnedOffBy', { device: e.device });
  if (e.kind === 'auto-sync-on') return t('notifications.event.turnedOnBy', { device: e.device });
  return e.kind === 'emptied' && e.files ? t('notifications.event.keptElsewhere') : '';
}

const SEEN_KEY = 'opensave.notificationsSeenAt';

export function loadSeenAt(storage = globalThis.localStorage) {
  try {
    return Number(storage?.getItem(SEEN_KEY)) || 0;
  } catch {
    return 0;
  }
}

export function saveSeenAt(ms, storage = globalThis.localStorage) {
  try {
    storage?.setItem(SEEN_KEY, String(ms));
  } catch {
    // Storage refused: everything reads as unread again after a restart.
  }
}

// Clearing the bell. What happened can be dismissed one by one or all at
// once, and of what waits on you, only what is news rather than a problem:
// games found, an update, a newer save offered from the cloud. A conflict, an
// emptied or missing save folder, a damaged snapshot or a device asking to pair
// stays until it is dealt with — hiding one would hide a game that is not
// syncing. Clearing only takes things out of the bell: Activity still has
// them. Kept per device, like what has been read.

const CLEARED_KEY = 'opensave.notificationsCleared';

/** What was cleared from the bell here: everything that happened up to
 *  `before` (ms), and single items by id. */
export function loadCleared(storage = globalThis.localStorage) {
  try {
    const v = JSON.parse(storage?.getItem(CLEARED_KEY) ?? 'null');
    return {
      before: Number(v?.before) || 0,
      ids: Array.isArray(v?.ids) ? v.ids.filter((id) => typeof id === 'string') : []
    };
  } catch {
    return { before: 0, ids: [] };
  }
}

export function saveCleared(cleared, storage = globalThis.localStorage) {
  try {
    storage?.setItem(CLEARED_KEY, JSON.stringify(cleared));
  } catch {
    // Storage refused: cleared items come back after a restart.
  }
}

/** Whether an item without a time can be dismissed: news, not a problem. */
export const canDismiss = (item) => /^(new|update|offer):/.test(item?.id ?? '');

/** The items still to show: those not cleared. An item waiting on you has no
 *  time, so only "Clear all" of what happened passes it by. */
export function notCleared(list, cleared) {
  const ids = new Set(cleared.ids);
  return list.filter((it) => !ids.has(it.id) && !(typeof it.atMs === 'number' && it.atMs <= cleared.before));
}

/** cleared with one more item dismissed. Ids of items no longer listed
 *  anywhere (`listed`) are dropped, so the list does not grow for ever: the
 *  ids of what waits on you name what it is about, so the next "new games",
 *  update or offer is a new id and shows. */
export function dismissOne(cleared, id, listed) {
  return { before: cleared.before, ids: [...new Set([...cleared.ids.filter((i) => listed.has(i)), id])] };
}

/** cleared with everything that happened up to now cleared. */
export function clearAllHappened(cleared, now, listed) {
  return { before: now, ids: cleared.ids.filter((i) => listed.has(i)) };
}

// A save arriving from another device is said in the corner too — at most
// once in a while for each game, since a game played on the other device
// saves every few minutes, and each of those arrives here.
export const ARRIVAL_QUIET_MS = 5 * 60_000;

/** The message for an activity event of a save arriving, or null when it is
 *  not one or one was shown for that game lately. lastShown is updated. */
export function arrivalMessage(ev, games, lastShown, t, now = Date.now()) {
  if (ev?.kind !== 'received' || !games?.[ev.gameId]) return null;
  if (now - (lastShown[ev.gameId] ?? 0) < ARRIVAL_QUIET_MS) return null;
  lastShown[ev.gameId] = now;
  return t('arrival.message', { name: games[ev.gameId].name, files: t('arrival.files', { n: ev.files || 1 }), device: ev.device });
}

/** An arrival as the desktop shows it: the game's name over what came, with
 *  its cover. Asked only once arrivalMessage has said to. */
export function arrivalNote(ev, games, t) {
  const game = games?.[ev.gameId];
  if (!game) return null;
  return { title: game.name, body: t('arrival.note', { files: t('arrival.files', { n: ev.files || 1 }), device: ev.device }), game };
}

// A switch that moves by itself is said in the corner. Several within this
// long are one note, counting: two devices that meet again can have a list of
// them for each other.
export const SWITCH_NOTE_MS = 8000;

/** The note for a "Sync automatically" switch turned on another device, as
 *  toast() takes it, or null when the event is something else. `said` keeps
 *  what is on show, and is updated. */
export function autoSyncNote(ev, games, said, t, now = Date.now()) {
  if (!turnedElsewhere(ev) || !games?.[ev.gameId]) return null;
  const off = ev.kind === 'auto-sync-off';
  const key = `${ev.kind}:${ev.device}`;
  const ids = new Set(now - (said[key]?.at ?? 0) < SWITCH_NOTE_MS ? said[key].ids : []).add(ev.gameId);
  said[key] = { at: now, ids };
  const n = ids.size;
  const { name } = games[ev.gameId];
  return {
    key,
    ttl: SWITCH_NOTE_MS,
    game: n > 1 ? null : ev.gameId,
    title:
      n > 1
        ? off
          ? t('toast.autoSyncOffMany', { n })
          : t('toast.autoSyncOnMany', { n })
        : off
          ? t('toast.autoSyncOff', { name })
          : t('toast.autoSyncOn', { name }),
    detail: off ? t('toast.autoSyncOffBy', { device: ev.device }) : t('toast.autoSyncOnBy', { device: ev.device })
  };
}

/** A game whose automatic snapshots keep missing files it holds open
 *  (daemon/autosnapshot.go), in the words of the catalog: `t` is the
 *  translate function, `$t` in a component. */
export function incompleteSnapshotsMessage(data, t) {
  const names = data?.files ?? [];
  const more = Math.max((data?.count ?? names.length) - names.length, 0);
  const files = names.join(', ') + (more ? t('snapshots.incomplete.more', { n: more }) : '');
  return t('snapshots.incomplete', { name: data?.gameName ?? '', files });
}

/** New games found, as the desktop shows them. */
export function newGamesNote(found, t) {
  if (!found?.length) return null;
  const names = found.map((g) => g.name);
  const body = names.length <= 3 ? names.join(', ') : t('newGames.noteMore', { names: names.slice(0, 2).join(', '), n: names.length - 2 });
  return {
    title: t('newGames.noteTitle', { n: names.length }),
    body: t('newGames.noteBody', { names: body, n: names.length }),
    open: { view: 'home', params: {} }
  };
}

// Examples, from "Show me" in Settings → Notifications: a line in the bell
// that looks like the real thing, gone once the bell has been looked at.
export const exampleEvents = writable([]);

export function exampleEvent(now = Date.now()) {
  return { id: `example:${now}`, example: true, kind: 'received', game: 'Hades', device: 'Steam Deck', files: 3, atMs: now, unread: true, go: null };
}
