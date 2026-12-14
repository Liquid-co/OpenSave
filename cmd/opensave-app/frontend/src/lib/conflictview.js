// What the conflict dialog says, worked out from records (ConflictV4).
//
// Every fact it shows comes from something the app saw: play sessions on
// each device, its own record of the last sync both agreed on, and the files
// compared by content. File dates are shown beside a file and decide nothing;
// no side is picked for you, and a tag appears only where the records make it
// true (the board's rules, kept in the backend's conflict-facts route too).

/** One side must have played at least this much more to be "Most play time". */
export const MORE_PLAY_MS = 5 * 60_000;
/** Clocks further apart than this are mentioned. */
export const CLOCK_WARN_MS = 2 * 60_000;

/**
 * The tags each side earns: 'most' (Most play time) only when both sides have
 * recorded play and one played at least five minutes more; 'recent' (Played
 * most recently) only when both have sessions, and only by more than the two
 * clocks may be apart. Otherwise none, so nothing points the wrong way.
 * @returns {{local: string[], remote: string[]}}
 */
export function conflictTags(facts) {
  const out = { local: [], remote: [] };
  const here = facts?.here;
  const peer = facts?.peer;
  if (!here?.recorded || !peer?.recorded) return out;
  const more = (here.playedMs ?? 0) - (peer.playedMs ?? 0);
  if (Math.abs(more) >= MORE_PLAY_MS) out[more > 0 ? 'local' : 'remote'].push('most');
  if (here.playingNow) {
    out.local.push('recent');
  } else {
    const later = (here.lastPlayedMs ?? 0) - (peer.lastPlayedMs ?? 0);
    const slack = facts.clockKnown ? Math.abs(facts.clockSkewMs ?? 0) : 0;
    if (later !== 0 && Math.abs(later) > slack) out[later > 0 ? 'local' : 'remote'].push('recent');
  }
  return out;
}

/** Whether to say the other device's clock is off, and by how much. */
export function clockNote(facts) {
  if (!facts?.clockKnown) return null;
  const skew = facts.clockSkewMs ?? 0;
  if (Math.abs(skew) <= CLOCK_WARN_MS) return null;
  return { ahead: skew > 0, minutes: Math.round(Math.abs(skew) / 60_000) };
}

/**
 * The strip of play since the last sync: each side's sessions placed between
 * the mark and now. With no mark (never synced), it starts at the earliest
 * session either side recorded, or is empty.
 * @returns {{from: number, to: number, local: {left: number, width: number}[], remote: {left: number, width: number}[]}|null}
 */
export function playStrip(facts, now = Date.now()) {
  if (!facts) return null;
  const all = [...(facts.here?.sessions ?? []), ...(facts.peer?.sessions ?? [])];
  let from = facts.lastSyncedMs || (all.length ? Math.min(...all.map((s) => s[0])) : 0);
  if (!from) return null;
  const to = Math.max(now, ...all.map((s) => s[1]));
  if (to <= from) return null;
  const span = to - from;
  const place = (list) =>
    (list ?? []).map(([a, b]) => {
      const left = Math.max(0, Math.min(1, (a - from) / span));
      const right = Math.max(left, Math.min(1, (b - from) / span));
      return { left, width: right - left };
    });
  const local = place(facts.here?.sessions);
  if (facts.here?.playingNow && local.length === 0) local.push({ left: 1, width: 0 });
  return { from, to, local, remote: place(facts.peer?.sessions) };
}

/**
 * What one differing file is on each side, for the table: 'differs' (both
 * have it, with different content), 'new' (only this side has it, and both
 * did not before), 'kept' (only this side has it, but both had it at the last
 * sync: the other side removed it), 'removed' (that), 'absent' (doesn't have
 * it), and 'has' (has it, history unknown).
 * @returns {{local: string, remote: string}}
 */
export function fileSides(d, shared, lineageKnown) {
  if (d.status === 'changed') return { local: 'differs', remote: 'differs' };
  const before = lineageKnown && shared?.has(d.path);
  if (d.status === 'only-local') {
    if (before) return { local: 'kept', remote: 'removed' };
    return { local: lineageKnown ? 'new' : 'has', remote: 'absent' };
  }
  if (before) return { local: 'removed', remote: 'kept' };
  return { local: 'absent', remote: lineageKnown ? 'new' : 'has' };
}

/**
 * What a choice does, in the words the footer uses. 'local' keeps this
 * device's save and the other device keeps a copy of its own in its History
 * as it takes this one; 'remote' keeps a copy of this one here first; 'both'
 * keeps this one and puts the other on a branch. `removes` is how many files
 * only this device has, which taking the other save takes away (they stay in
 * the copy).
 */
export function choiceOutcome(choice, conflict) {
  if (choice === 'remote') {
    const removes = conflict?.onlyLocalTotal ?? (conflict?.diffFiles ?? []).filter((d) => d.status === 'only-local').length;
    return { resolution: 'keep-remote', removes, many: removes >= 100 };
  }
  if (choice === 'local') return { resolution: 'keep-local', removes: 0, many: false };
  if (choice === 'both') return { resolution: 'merge-branch', removes: 0, many: false };
  return null;
}
