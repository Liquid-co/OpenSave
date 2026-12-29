// Saves emptied on this device and held back from the others until someone
// says whether that was meant (internal/p2p/syncengine/hold.go). The game
// carries `emptied` while it waits: {state: 'held' | 'fetching', files,
// locations, putBackFrom, putBackFromTime}.

/** Whether a game waits on an answer about its emptied save. */
export const waitsOnAnswer = (game) => game?.emptied?.state === 'held';

/**
 * The games that started waiting since the last look, and the ids waiting
 * now, to pass back next time. The first look reports none: a save emptied
 * before the app opened is on screen already, and is not news.
 * @param {Set<string>|null} before
 * @param {Record<string, object>} games
 */
export function newlyEmptied(before, games) {
  const now = new Set(Object.values(games ?? {}).filter(waitsOnAnswer).map((g) => g.id));
  const fresh = before === null ? [] : Object.values(games).filter((g) => now.has(g.id) && !before.has(g.id));
  return { now, fresh };
}

/** The game's name for a notice about it: with the folder in brackets, as the
 *  notifications name one, when it is one of its other save folders that was
 *  emptied and the save itself is still there. */
export function emptiedName(game) {
  const names = game.emptied?.locations ?? [];
  return names.length === 0 || names.includes('') ? game.name : `${game.name} (${names.join(', ')})`;
}

/** Where the files went from, in words: "its save folder", or a location.
 *  `t` is the translate function. */
export function emptiedWhere(locations, t) {
  const names = (locations ?? []).map((n) => (n === '' ? t('emptied.saveFolder') : t('emptied.location', { name: n })));
  return names.length ? names.join(t('emptied.and')) : t('emptied.saveFolder');
}
