// The game page's facts: the timeline of where the save has been, where each
// branch came from and who is on it, and the line under the game's name.
//
// Only what the app knows. Play sessions are what each device recorded
// (Activity's own report); a branch's origin is read from its first snapshot,
// which says how it began; a paired device's branch is the one it answered
// the last sync with, and is never said to be more current than that.
import { MIRROR_PREFIX } from './snapshots.js';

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
 * Play per device per day of the window, for the timeline's columns: one
 * lane per device the game was played on, this device first (kept when it
 * never played, so the page always says so), each with a day for every day
 * of the window: { ms, sessions, arrived }.
 *
 * A session's `atMs` is when it ended; it began `durationMs` earlier. One
 * that ran past midnight counts on each day for the part played then.
 * `arrived` counts the newer saves that came from that device that day
 * (Activity's 'received'): it was played there, but for how long only a
 * session says, and a device on an older version tells none. `most` is the
 * longest any device played on any one day, which the columns are drawn
 * against.
 */
export function playByDay(items = [], gameId, here, win) {
  const n = win.dayStarts.length;
  const blank = () => Array.from({ length: n }, () => ({ ms: 0, sessions: 0, arrived: 0 }));
  const lanes = new Map([[here, blank()]]);
  const laneOf = (device) => {
    if (!lanes.has(device)) lanes.set(device, blank());
    return lanes.get(device);
  };
  for (const i of items) {
    if (i.gameId !== gameId) continue;
    if (i.kind === 'received' && i.device) {
      const d = dayOf(win, i.atMs);
      if (d >= 0) laneOf(i.device)[d].arrived += 1;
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
      }
    }
  }
  const out = [...lanes].map(([device, days]) => ({ device, here: device === here, days }));
  const most = Math.max(0, ...out.flatMap((l) => l.days.map((d) => d.ms)));
  return { lanes: out, most };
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
 * - 'copied': made here from another branch (`from`);
 * - 'kept': another device's save kept apart when both changed (`peer`);
 * - 'made': began some other way, on `ms`;
 * - 'empty': no snapshot on it yet, so nothing says.
 */
export function branchOrigin(branch) {
  const snaps = [...(branch?.snapshots ?? [])].sort((a, b) => (a.timestamp < b.timestamp ? -1 : 1));
  const first = snaps[0];
  const ms = first ? Date.parse(first.timestamp) : 0;
  if (branch?.name === 'main') return { kind: 'main', ms };
  if (!first) return { kind: 'empty', ms: 0 };
  const copied = /^branch "(.+)" created from "(.+)"$/i.exec(first.comment ?? '');
  if (copied) return { kind: 'copied', from: copied[2], ms };
  if ((first.comment ?? '').startsWith(MIRROR_PREFIX)) {
    const peer = (first.comment.slice(MIRROR_PREFIX.length).match(/^(.+?)(?: \(.*\))?$/) ?? [])[1] ?? '';
    return { kind: 'kept', peer, ms };
  }
  return { kind: 'made', ms };
}

/** The branch's newest snapshot, or null. */
export function latestOf(branch) {
  let best = null;
  for (const s of branch?.snapshots ?? []) if (!best || s.timestamp > best.timestamp) best = s;
  return best;
}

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
 * - 'playing': being played here now;
 * - 'syncing': a sync running, with its percentage;
 * - 'conflict': both sides changed it, waiting on you;
 * - 'synced': last agreed with a device (the most recent), `others` more;
 * - 'never': paired devices, none synced with yet;
 * - 'alone': no paired device.
 */
export function heroStatus({ game, peers = {}, activity = null, conflict = false }) {
  if (game?.playingSince) return { kind: 'playing', since: Date.parse(game.playingSince) };
  if (activity?.state === 'running') return { kind: 'syncing', percentage: activity.percentage ?? 0 };
  if (conflict) return { kind: 'conflict' };
  const paired = Object.values(peers);
  if (!paired.length) return { kind: 'alone' };
  const synced = paired
    .map((p) => ({ name: p.name, ms: Date.parse(game?.lastSyncedWith?.[p.id] ?? '') }))
    .filter((d) => Number.isFinite(d.ms))
    .sort((a, b) => b.ms - a.ms);
  if (!synced.length) return { kind: 'never' };
  return { kind: 'synced', device: synced[0].name, ms: synced[0].ms, others: synced.length - 1 };
}

/** heroStatus in words: `t` is the translator, `ago(ms)` says how long ago. */
export function heroStatusText(status, t, ago) {
  switch (status?.kind) {
    case 'playing':
      return t('game.hero.playing');
    case 'syncing':
      return t('game.hero.syncing', { n: status.percentage });
    case 'conflict':
      return t('game.hero.conflict');
    case 'synced':
      return status.others
        ? t('game.hero.syncedMore', { device: status.device, when: ago(status.ms), n: status.others })
        : t('game.hero.synced', { device: status.device, when: ago(status.ms) });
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
