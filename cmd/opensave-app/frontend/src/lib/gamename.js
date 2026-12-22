// A game's name as it is shown.
//
// The save scan names a game it finds in several folders "Name (folder)". When
// each folder is one Steam account's, that is the account's number, seventeen
// digits of it: no part of the game's name, and not something to have on
// screen. It is left out here, where names are shown, and nowhere else: a
// game's id is made from the name the daemon keeps, and devices know each
// other's games by that id.

/** A Steam account's number (a SteamID64), the way the scan adds it. */
const ACCOUNT = /\s*\(7656119\d{10}\)$/;

export function shownName(name) {
  const s = String(name ?? '');
  return s.replace(ACCOUNT, '') || s;
}

/**
 * The names of a list, in its order, as they are shown there. Two that would
 * then read the same (one game, once for each account) keep theirs, since the
 * number is all that tells them apart.
 */
export function shownNames(names) {
  const short = names.map(shownName);
  const uses = new Map();
  for (const n of short) uses.set(n, (uses.get(n) ?? 0) + 1);
  return names.map((n, i) => (uses.get(short[i]) > 1 ? String(n ?? '') : short[i]));
}

/**
 * The tracked games, by id, under the names they are shown by. A game whose
 * name stays is the same object it was.
 */
export function withShownNames(games) {
  const all = Object.entries(games ?? {});
  const names = shownNames(all.map(([, g]) => g?.name));
  return Object.fromEntries(all.map(([id, g], i) => [id, names[i] === (g?.name ?? '') ? g : { ...g, name: names[i] }]));
}
