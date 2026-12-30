// The one sentence under the Library's title: how many things need you, and
// the most important thing about the rest of the library. In order, the first
// that applies to the games nobody is being asked about: syncing now, a sync
// that failed, games with no snapshot yet, games with auto-sync off — and
// otherwise, everything backed up.
import { latestSnapshotAt } from './gamestatus.js';

function restOf(list) {
  const by = (state) => list.filter((r) => r.status?.state === state);
  const pick = (found, one, many, oneParams) =>
    found.length === 1 ? { key: one, params: oneParams(found[0]) } : { key: many, params: { count: found.length } };

  const syncing = by('syncing');
  if (syncing.length) return { ...pick(syncing, 'home.summaryLine.syncingOne', 'home.summaryLine.syncingMany', (r) => ({ name: r.game.name })), going: true };
  const failed = by('error');
  const again = failed.filter((r) => !r.status.refused);
  if (again.length) return pick(again, 'home.summaryLine.failedOne', 'home.summaryLine.failedMany', (r) => ({ name: r.game.name }));
  if (failed.length) return pick(failed, 'home.summaryLine.refusedOne', 'home.summaryLine.refusedMany', (r) => ({ name: r.game.name }));
  const empty = list.filter((r) => latestSnapshotAt(r.game) === null);
  if (empty.length) return pick(empty, 'home.summaryLine.emptyOne', 'home.summaryLine.emptyMany', () => ({ count: 1 }));
  const paused = by('paused');
  if (paused.length) return pick(paused, 'home.summaryLine.pausedOne', 'home.summaryLine.pausedMany', () => ({ count: 1 }));
  return null;
}

/**
 * @param {{game, status: {state}}[]} rows every tracked game
 * @param {{gameId?: string}[]} needs what needs you (lib/needsyou.js)
 * @param {(key: string, params?: object) => string} t
 */
export function libraryHeadline(rows, needs, t) {
  const asked = new Set((needs ?? []).map((x) => x.gameId).filter(Boolean));
  const others = (rows ?? []).filter((r) => !asked.has(r.game.id));
  const rest = restOf(others);
  if (!needs?.length) {
    if (rest) return t(rest.key, rest.params);
    return others.length === 1 ? t('home.summaryLine.backedUpOne') : t('home.summaryLine.backedUpMany', { count: others.length });
  }
  const first = t('home.needs.title', { n: needs.length });
  if (!others.length) return first;
  const second = rest ? t(rest.key, rest.params) : t('home.summaryLine.restBackedUp');
  // "Syncing Hades…" ends in its own dots.
  return t(rest?.going ? 'home.summaryLine.twoGoing' : 'home.summaryLine.two', { first, second });
}
