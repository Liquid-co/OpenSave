// The game page's facts: the timeline of where the save has been, where each
// branch came from and who is on it, and the line under the game's name.
//
// Only what the app knows. Play sessions are what each device recorded
// (Activity's own report); a branch's origin is read from its first snapshot,
// which says how it began; a paired device's branch is the one it answered
// the last sync with, and is never said to be more current than that.
import { MIRROR_PREFIX, newestSave } from './snapshots.js';
import { deviceList } from './notifications.js';

const DAY = 24 * 60 * 60 * 1000;

/**
 * The timeline's window: the last `days` days, today the last, starting at
 * local midnight.
 */
export function timelineWindow(now = Date.now(), days = 14) {
  const end = new Date(now);
  end.setHours(24, 0, 0, 0);
  const start = new Date(end);
  start.setDate(start.getDate() - days);
  const dayStarts = [];
  for (let i = 0; i < days; i++) {
    const d = new Date(start);
    d.setDate(d.getDate() + i);
    dayStarts.push(d.getTime());
  }
  return { start: start.getTime(), end: end.getTime(), now, dayStarts };
}

/** Which of the window's days a moment falls on, or -1 outside it. */
export function dayOf(win, ms) {
  if (!(ms >= win.start && ms < win.end)) return -1;
  let i = win.dayStarts.length - 1;
  while (i > 0 && ms < win.dayStarts[i]) i--;
  return i;
}

/**
 * Where the save was on each day of the window: one lane per device it was
 * on, this device first (kept when it never played, so the page always says
 * so), each with a day for every day of the window.
 *
 * Played there: `ms` in `sessions`, the last of them over at `playedAt`. A
 * session's `atMs` is when it ended; it began `durationMs` earlier. One that
 * ran past midnight counts on each day for the part played then. `most` is
 * the longest any device played on any one day.
 *
 * `arrived` counts the newer saves that came here from that device that day
 * (Activity's 'received'), the last at `arrivedAt`: it was played there, but
 * for how long only a session says, and a device on an older version tells
 * none. `came` counts the times the save came over to that device, `from`
 * which others, the last at `cameAt`: to this one those same 'received', to
 * another what it took from here ('sent').
 */
export function playByDay(items = [], gameId, here, win) {
  const n = win.dayStarts.length;
  const blank = () => Array.from({ length: n }, () => ({ ms: 0, sessions: 0, playedAt: 0, arrived: 0, arrivedAt: 0, came: 0, cameAt: 0, from: [] }));
  const lanes = new Map([[here, blank()]]);
  const laneOf = (device) => {
    if (!lanes.has(device)) lanes.set(device, blank());
    return lanes.get(device);
  };
  const cameTo = (day, from, at) => {
    day.came += 1;
    day.cameAt = Math.max(day.cameAt, at);
    if (!day.from.includes(from)) day.from.push(from);
  };
  for (const i of items) {
    if (i.gameId !== gameId) continue;
    if ((i.kind === 'received' || i.kind === 'sent') && i.device) {
      const d = dayOf(win, i.atMs);
      if (d < 0) continue;
      const there = laneOf(i.device)[d];
      if (i.kind === 'sent') cameTo(there, here, i.atMs);
      else {
        there.arrived += 1;
        there.arrivedAt = Math.max(there.arrivedAt, i.atMs);
        cameTo(laneOf(here)[d], i.device, i.atMs);
      }
      continue;
    }
    if (i.kind !== 'played') continue;
    const endMs = i.atMs;
    const startMs = endMs - (i.durationMs ?? 0);
    if (endMs < win.start || startMs >= win.end) continue;
    const days = laneOf(i.device || here);
    for (let d = 0; d < n; d++) {
      const from = win.dayStarts[d];
      const to = d + 1 < n ? win.dayStarts[d + 1] : win.end;
      const overlap = Math.min(endMs, to) - Math.max(startMs, from);
      // A session of no recorded length still happened: it counts on the
      // day it ended.
      if (overlap > 0 || (startMs === endMs && endMs >= from && endMs < to)) {
        days[d].ms += Math.max(0, overlap);
        days[d].sessions += 1;
        days[d].playedAt = Math.max(days[d].playedAt, Math.min(endMs, to));
      }
    }
  }
  const out = [...lanes].map(([device, days]) => ({ device, here: device === here, days }));
  const most = Math.max(0, ...out.flatMap((l) => l.days.map((d) => d.ms)));
  return { lanes: out, most };
}

/**
 * playByDay as marks along each device's lane. On a day a lane has at most
 * one of each:
 * - 'play': played there, `ms` in `n` sessions, `share` of the longest day;
 * - 'guess': played there, going by the save that came from it, but for how
 *   long nothing says;
 * - 'came': the save came over to it `n` times, `from` those devices.
 *
 * `x` is how far along the window a mark goes, 0 to 1. Every day is as wide
 * as the next, and what happened on one is spread evenly over it in the order
 * it happened, whichever lane it is on: drawn to the clock, an evening's play
 * and the save coming over after it were a sliver on top of each other.
 */
export function laneMarks({ lanes, most }) {
  const out = lanes.map((l) => ({ device: l.device, here: l.here, marks: [] }));
  const n = lanes[0]?.days.length ?? 0;
  for (let day = 0; day < n; day++) {
    const found = lanes.flatMap((l, lane) => {
      const d = l.days[day];
      const marks = [];
      if (d.sessions) marks.push({ lane, day, kind: 'play', at: d.playedAt, n: d.sessions, ms: d.ms, share: most ? d.ms / most : 0 });
      // Before the save that tells of it.
      else if (d.arrived) marks.push({ lane, day, kind: 'guess', at: d.arrivedAt - 1, n: d.arrived });
      if (d.came) marks.push({ lane, day, kind: 'came', at: d.cameAt, n: d.came, from: d.from });
      return marks;
    });
    found.sort((a, b) => a.at - b.at || a.lane - b.lane).forEach((m, i) => out[m.lane].marks.push({ ...m, x: (day + (i + 0.5) / found.length) / n }));
  }
  return out;
}

/** The dots a day of snapshots is drawn with: all of up to four, else three
 *  and a count of the rest. Each sort (`kindOf`) the day has comes before a
 *  second of any, so a safety copy never hides among a dozen automatic ones;
 *  then the newest. */
export function dotsOf(list, kindOf) {
  if (list.length <= 4) return { dots: list, more: 0 };
  const newest = [...list].reverse();
  const first = newest.filter((m, i) => newest.findIndex((o) => kindOf(o.snap) === kindOf(m.snap)) === i);
  const plain = (m) => kindOf(m.snap) === 'auto';
  const keep = new Set([...first.sort((a, b) => plain(a) - plain(b)), ...newest.filter((m) => !first.includes(m))].slice(0, 3));
  return { dots: list.filter((m) => keep.has(m)), more: list.length - 3 };
}

/** Every snapshot of the game, all branches, with its branch. */
export function allSnapshots(game) {
  return Object.values(game?.branches ?? {}).flatMap((b) => (b.snapshots ?? []).map((s) => ({ ...s, branch: b.name })));
}

/** The snapshots taken on each day of the window, oldest first, from every
 *  branch: one list per day. */
export function snapshotsByDay(game, win) {
  const days = win.dayStarts.map(() => []);
  for (const snap of allSnapshots(game)) {
    const ms = Date.parse(snap.timestamp);
    const d = dayOf(win, ms);
    if (d >= 0) days[d].push({ snap, ms });
  }
  for (const list of days) list.sort((a, b) => a.ms - b.ms);
  return days;
}

/**
 * Where a branch came from, read from its first snapshot:
 * - 'main': the save since tracking began;
 * - 'copied': made from another branch (`from`), here or on another device;
 * - 'kept': another device's save kept apart when both changed (`peer`), on a
 *   branch the sync engine named "conflict-…";
 * - 'made': began some other way, on `ms`;
 * - 'empty': no snapshot on it yet, so nothing says.
 */
export function branchOrigin(branch) {
  const snaps = [...(branch?.snapshots ?? [])].sort((a, b) => (a.timestamp < b.timestamp ? -1 : 1));
  const first = snaps[0];
  const ms = first ? Date.parse(first.timestamp) : 0;
  if (branch?.name === 'main') return { kind: 'main', ms };
  if (!first) return { kind: 'empty', ms: 0 };
  const copied = /(?:^|\()branch "(.+)" created from "(.+)"\)*$/i.exec(first.comment ?? '');
  if (copied) return { kind: 'copied', from: copied[2], ms };
  if (branch.name.startsWith('conflict-') && (first.comment ?? '').startsWith(MIRROR_PREFIX)) {
    const peer = (first.comment.slice(MIRROR_PREFIX.length).match(/^(.+?)(?: \(.*\))?$/) ?? [])[1] ?? '';
    return { kind: 'kept', peer, ms };
  }
  return { kind: 'made', ms };
}

/** The branch's newest snapshot, or null. */
export const latestOf = (branch) => newestSave(branch?.snapshots);

/**
 * The devices on a branch: this one when it is the branch being played, and
 * each paired device whose last sync of the game answered with it.
 * @returns {{name: string, here: boolean, seenMs: number}[]}
 */
export function devicesOn(branchName, game, peers = {}, here = '') {
  const out = [];
  if (game?.activeBranch === branchName) out.push({ name: here, here: true, seenMs: 0 });
  for (const [id, pb] of Object.entries(game?.peerBranches ?? {})) {
    const peer = peers[id];
    if (peer && pb.branch === branchName) out.push({ name: peer.name, here: false, seenMs: pb.seenMs });
  }
  return out;
}

/**
 * The branches when a new one began inside the window (not main), for the
 * timeline's markers.
 */
export function branchMarks(game, win) {
  return Object.values(game?.branches ?? {})
    .filter((b) => b.name !== 'main')
    .map((b) => ({ branch: b, origin: branchOrigin(b) }))
    .filter(({ origin }) => origin.ms >= win.start && origin.ms < win.end)
    .map(({ branch, origin }) => ({ name: branch.name, origin, day: dayOf(win, origin.ms) }));
}

/**
 * The line under the game's name, as a kind and its facts:
 * - 'restoring': its files being put back, after they were all deleted here;
 * - 'stopped': nothing syncs here, for a reason the page says below it: the
 *   save folder is not there, or every file in it was deleted;
 * - 'conflict': both sides changed it, waiting on you;
 * - 'there': kept here, and those devices still ask before they take this one;
 * - 'playing': being played here now; `syncs`: it is sent on afterwards;
 * - 'syncing': a sync running, with its percentage;
 * - 'failed': the last sync did not finish, and is tried again;
 * - 'refused': one file on one device, a folder on the other: left alone;
 * - 'off': set not to sync by itself;
 * - 'synced': last agreed with a device (the most recent), `others` more;
 * - 'never': paired devices, none synced with yet;
 * - 'alone': no paired device.
 * 'stopped' and 'off' name the device last agreed with too, when there is one.
 */
export function heroStatus({ game, peers = {}, activity = null, conflict = false, there = [] }) {
  const paired = Object.values(peers);
  const synced = paired
    .map((p) => ({ name: p.name, ms: Date.parse(game?.lastSyncedWith?.[p.id] ?? '') }))
    .filter((d) => Number.isFinite(d.ms))
    .sort((a, b) => b.ms - a.ms);
  const last = synced.length ? { device: synced[0].name, ms: synced[0].ms } : {};
  const running = activity?.state === 'running';

  if (paired.length && !game?.savePathMissing && game?.emptied?.state === 'fetching') return { kind: 'restoring' };
  if (paired.length && (game?.savePathMissing || game?.emptied)) return { kind: 'stopped', ...last };
  if (conflict && !running) return { kind: 'conflict' };
  if (there.length && !running) return { kind: 'there', devices: there };
  if (game?.playingSince) return { kind: 'playing', since: Date.parse(game.playingSince), syncs: paired.length > 0 && game.autoSync !== false };
  if (running) return { kind: 'syncing', percentage: activity.percentage ?? 0 };
  if (!paired.length) return { kind: 'alone' };
  if (activity?.state === 'error') return { kind: activity.reason === 'shape' ? 'refused' : 'failed' };
  if (game?.autoSync === false) return { kind: 'off', ...last };
  if (!synced.length) return { kind: 'never' };
  return { kind: 'synced', ...last, others: synced.length - 1 };
}

/** heroStatus in words: `t` is the translator, `ago(ms)` says how long ago. */
export function heroStatusText(status, t, ago) {
  const last = status?.device ? { device: status.device, when: ago(status.ms) } : null;
  switch (status?.kind) {
    case 'restoring':
      return t('gameStatus.restoring');
    case 'stopped':
      return last ? t('game.hero.stoppedSince', last) : t('game.hero.stopped');
    case 'failed':
      return t('game.hero.failed');
    case 'refused':
      return t('game.hero.refused');
    case 'off':
      return last ? t('game.hero.offSince', last) : t('game.hero.off');
    case 'playing':
      return t(status.syncs ? 'game.hero.playing' : 'game.hero.playingKept');
    case 'syncing':
      return t('game.hero.syncing', { n: status.percentage });
    case 'conflict':
      return t('game.hero.conflict');
    case 'there':
      return t(status.devices.length > 1 ? 'game.hero.thereMany' : 'game.hero.there', { device: deviceList(status.devices, t) });
    case 'synced':
      return status.others ? t('game.hero.syncedMore', { ...last, n: status.others }) : t('game.hero.synced', last);
    case 'never':
      return t('game.hero.never');
    default:
      return t('game.hero.alone');
  }
}

/** Played time across every device, from Activity's entry for the game,
 *  else this device's own total. */
export function playedTotal(reportGame, game) {
  const sum = (reportGame?.devices ?? []).reduce((n, d) => n + (d.playtimeMs ?? 0), 0);
  return sum || game?.playtimeMs || 0;
}

export { DAY };
