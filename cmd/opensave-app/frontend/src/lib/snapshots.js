// How a snapshot is described in the list: when, and why it exists.
//
// The list used to title each one with its ID — snap_1790235804433 — which is
// a timestamp in milliseconds and tells a person nothing. The time is the
// name people use ("the one from last night"), and the reason matters as much:
// a copy OpenSave kept just before replacing your save is the one you want
// after a sync went wrong, and it looked exactly like every other row.

import { dateLocale } from './i18n.js';

/** How a sync names the snapshot it keeps of another device's save
 *  (syncengine.MirrorCommentPrefix): "Synced from peer: Steam Deck (…)". */
export const MIRROR_PREFIX = 'Synced from peer: ';

/** A snapshot ID's own time: IDs are "snap_" and the creation time in ms. */
export function snapIdTime(id) {
  const m = /^snap_(\d{12,})$/.exec(id ?? '');
  return m ? new Date(Number(m[1])) : null;
}

const timeFmt = { hour: 'numeric', minute: '2-digit' };
const dateTimeFmt = { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' };

/** "4:12 PM" for today, "24 Sep, 4:12 PM" otherwise. */
export function whenLabel(date, now = new Date()) {
  const d = date instanceof Date ? date : new Date(date);
  if (Number.isNaN(d.getTime())) return String(date);
  return sameDay(d, now) ? d.toLocaleTimeString(dateLocale(), timeFmt) : d.toLocaleString(dateLocale(), dateTimeFmt);
}

function sameDay(a, b) {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
}

/** "Today", "Yesterday", or the date. */
export function dayLabel(date, now = new Date()) {
  const d = date instanceof Date ? date : new Date(date);
  if (sameDay(d, now)) return 'Today';
  const y = new Date(now);
  y.setDate(y.getDate() - 1);
  if (sameDay(d, y)) return 'Yesterday';
  return d.toLocaleDateString(dateLocale(), {
    weekday: 'long',
    day: 'numeric',
    month: 'long',
    ...(d.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' })
  });
}

/** How many days back a moment is, by the calendar: 0 today, 1 yesterday. */
export function daysBack(date, now = new Date()) {
  const midnight = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  return Math.round((midnight(now) - midnight(new Date(date))) / 86_400_000);
}

/** Swaps any snapshot IDs in a comment for the time they name. */
export function humanizeComment(comment, now = new Date()) {
  return (comment ?? '').replace(/snap_\d{12,}/g, (id) => {
    const t = snapIdTime(id);
    return t ? `the ${whenLabel(t, now)} snapshot` : id;
  });
}

// Comments the daemon writes when it keeps a copy before changing the save.
// Matched loosely on purpose: the wording has changed between versions and
// older snapshots keep whatever they were given.
const safetyPattern = /^(before|pre-rollback|safety|auto backup before|this device's version)/i;

// The daemon's own wording for the copies it keeps, said plainly: in English,
// and as the catalog's words for it (kindWords). Anything not listed is shown
// as written.
const plainTitles = [
  [/^pre-rollback safety restore point \(before restoring (.+)\)$/i, (m) => `Before restoring ${m[1]}`, 'restoring', (m) => ({ what: m[1] })],
  [/^before sync replaced local files$/i, () => 'Before a sync replaced it', 'syncReplaced', () => ({})],
  // The same for one of a game's other save folders (syncengine, requireRootSafety), and as it was put until 2.5.0.
  [/^before (?:sync replaced the "(.+)" save location|replace local files during sync for the "(.+)" save location)$/i, (m) => `Before a sync replaced “${m[1] ?? m[2]}”`, 'syncReplacedFolder', (m) => ({ name: m[1] ?? m[2] })],
  [/^before (?:choosing which "(.+)" save location to keep|resolve the conflict with .+ for the "(.+)" save location)$/i, (m) => `Before choosing which “${m[1] ?? m[2]}” to keep`, 'choosingFolder', (m) => ({ name: m[1] ?? m[2] })],
  [/^safety snapshot before restoring file "(.+)" from (.+)$/i, (m) => `Before putting back ${m[1]} from ${m[2]}`, 'fileBack', (m) => ({ file: m[1], from: m[2] })],
  [/^auto backup before switching to branch "(.+)"$/i, (m) => `Before switching to ${m[1]}`, 'switching', (m) => ({ branch: m[1] })],
  // Answering a conflict with the other device's version (syncengine/conflict.go).
  [/^this device's version \(before keeping (.+)'s\)$/i, (m) => `Before keeping ${m[1]}'s version`, 'keeping', (m) => ({ device: m[1] })],
  // The save as a session left it (daemon/sessions.go).
  [/^after playing \((.+)\)$/i, (m) => `After playing (${m[1]})`, 'afterPlaying', (m) => ({ length: m[1] })],
  // The copy a sync keeps of the other device's snapshot (syncengine,
  // recordMirrorSnapshot): "Synced from peer: Steam Deck (Auto backup)".
  [/^synced from peer: (.+)$/i, (m) => `Synced from ${beforeLastBrackets(m[1])}`, 'mirror', (m) => ({ device: beforeLastBrackets(m[1]) })],
  [/^branch "(.+)" created from "(.+)"$/i, (m) => `Start of ${m[1]}, copied from ${m[2]}`, 'branchStart', (m) => ({ branch: m[1], from: m[2] })]
];

/** `s` without the brackets it ends in: what the snapshot was called on the
 *  other device. A device can have brackets in its name too ("Steam Deck
 *  (docked)"), and keeps them. As mirrorDevice says it (daemon/activity.go). */
function beforeLastBrackets(s) {
  if (s.endsWith(')')) {
    let depth = 0;
    for (let i = s.length - 1; i > 0; i--) {
      if (s[i] === ')') depth++;
      if (s[i] === '(') depth--;
      if (depth > 0) continue;
      if (s[i - 1] === ' ') return s.slice(0, i - 1);
      break;
    }
  }
  return s.split(' (')[0];
}

function plainTitle(comment) {
  for (const [re, say] of plainTitles) {
    const m = re.exec(comment);
    if (m) return say(m);
  }
  return capitalise(comment);
}

/** The same title as the catalog's words for it; as it is when a person wrote
 *  it, or no version here knows it. */
function titleWords(comment) {
  for (const [re, , key, params] of plainTitles) {
    const m = re.exec(comment);
    if (m) return { key: `snapshots.title.${key}`, params: params(m) };
  }
  return { text: capitalise(comment) };
}

/**
 * Why a snapshot exists.
 * @returns {{kind: 'manual'|'auto'|'start'|'safety'|'session'|'other', label: string, title: string}}
 *   `label` is the short tag; `title` the line the row leads with.
 */
export function snapshotKind(snap, now = new Date()) {
  let comment = humanizeComment(snap.comment ?? '', now).trim();
  // The daemon stores these when no comment was given; they are defaults,
  // not reasons, and read as noise on every row.
  if (/^(auto backup|manual snapshot)$/i.test(comment)) comment = '';
  if (!snap.isSystemAuto) {
    return { kind: 'manual', label: 'Taken by you', title: comment || 'Snapshot' };
  }
  if (comment === '') return { kind: 'auto', label: 'Automatic', title: 'Save changed' };
  if (/^initial snapshot$/i.test(comment)) return { kind: 'start', label: 'Automatic', title: 'When tracking started' };
  // The save as a play session left it (daemon/sessions.go).
  if (/^after playing/i.test(comment)) return { kind: 'session', label: 'After playing', title: comment, words: titleWords(comment) };
  if (safetyPattern.test(comment)) {
    return { kind: 'safety', label: 'Safety copy', title: plainTitle(comment), words: titleWords(comment) };
  }
  return { kind: 'other', label: 'Automatic', title: plainTitle(comment), words: titleWords(comment) };
}

/**
 * snapshotKind's fixed titles and tag as catalog keys, so they are said in
 * the reader's language: {title, label}, each {key} or {text}. A comment the
 * daemon or a person wrote has no translation and passes through as text.
 */
export function kindWords(k) {
  if (k.kind === 'manual')
    return { title: k.title === 'Snapshot' ? { key: 'snapshots.kind.snapshot' } : { text: k.title }, label: { key: 'activity.event.takenByYou' } };
  if (k.kind === 'auto') return { title: { key: 'activity.event.saveChanged' }, label: { key: 'snapshots.kind.automatic' } };
  if (k.kind === 'start') return { title: { key: 'activity.event.trackingStart' }, label: { key: 'snapshots.kind.automatic' } };
  if (k.kind === 'session') return { title: k.words ?? { text: k.title }, label: { key: 'backups.kind.session' } };
  if (k.kind === 'safety') return { title: k.words ?? { text: k.title }, label: { key: 'backups.kind.safety' } };
  return { title: k.words ?? { text: k.title }, label: { key: 'snapshots.kind.automatic' } };
}

/**
 * What a snapshot's picture shows, by why it was taken: 'save', 'camera',
 * 'gamepad', 'shield', 'flag', 'branch', or 'arrived' for one that came over
 * from another device. The history draws them (views/game/KindIcon.svelte).
 */
export function kindIcon(k) {
  const fixed = { manual: 'camera', session: 'gamepad', safety: 'shield', start: 'flag' }[k.kind];
  if (fixed) return fixed;
  return { 'snapshots.title.mirror': 'arrived', 'snapshots.title.branchStart': 'branch' }[k.words?.key] ?? 'save';
}

/** Why a snapshot exists, said in full by `t`, the translate function. */
export function titleOf(snap, t, now = new Date()) {
  const { title } = kindWords(snapshotKind(snap, now));
  return title.text ?? t(title.key, title.params);
}

// What a game's history can be narrowed to, each as the row itself says it.
const HISTORY_FILTERS = {
  all: () => true,
  pinned: (s) => !!s.pinned,
  note: (s) => !!s.note,
  safety: (s) => snapshotKind(s).kind === 'safety',
  mine: (s) => snapshotKind(s).kind === 'manual'
};

/** Whether a snapshot is among those a history filter shows. */
export const inHistoryFilter = (id, snap) => HISTORY_FILTERS[id](snap);

/**
 * The history filters worth offering for some snapshots: how many each one
 * shows, those with any in order, and whether choosing one would leave
 * anything out. Where it would not there is nothing to choose.
 * @returns {{counts: Record<string, number>, ids: string[], useful: boolean}}
 */
export function historyFilters(snaps) {
  const counts = {};
  for (const [id, fits] of Object.entries(HISTORY_FILTERS)) counts[id] = snaps.filter(fits).length;
  const ids = Object.keys(counts).filter((id) => id === 'all' || counts[id] > 0);
  return { counts, ids, useful: ids.some((id) => counts[id] < snaps.length) };
}

const capitalise = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);

/** Snapshots, newest first, in runs by day: [{day, snaps}]. */
export function groupByDay(snaps, now = new Date()) {
  const groups = [];
  for (const s of snaps) {
    const day = dayLabel(new Date(s.timestamp), now);
    const last = groups[groups.length - 1];
    if (last && last.day === day) last.snaps.push(s);
    else groups.push({ day, snaps: [s] });
  }
  return groups;
}

/**
 * The newest of some snapshots, or null: the newest that is a save in its own
 * right. A safety copy is the save before a sync or a restore replaced it, so
 * right after one it is the newest by date and the last thing anybody means by
 * "latest" — restoring it undoes the sync. Only where there is nothing else.
 */
export function newestSave(snapshots) {
  const newest = (list) => list.reduce((best, s) => (!best || s.timestamp > best.timestamp ? s : best), null);
  const all = snapshots ?? [];
  return newest(all.filter((s) => !s.safety)) ?? newest(all);
}

/**
 * Snapshots, newest first, as a history shows them. A save from another device
 * keeps the time it was saved there, so the copy kept of the one it replaced
 * here, made a moment later, came out on top of it. That goes below it.
 */
export function historyOrder(snapshots) {
  const list = [...snapshots].sort((a, b) => (a.timestamp < b.timestamp ? 1 : -1));
  const arrivedJustBefore = (safety, s) =>
    s && !s.safety && s.branch === safety.branch && (s.comment ?? '').startsWith(MIRROR_PREFIX) && new Date(safety.timestamp) - new Date(s.timestamp) < 60_000;
  for (let i = list.length - 2; i >= 0; i--)
    for (let j = i; list[j].safety && arrivedJustBefore(list[j], list[j + 1]); j++) [list[j], list[j + 1]] = [list[j + 1], list[j]];
  return list;
}
