// What can be done to a game from anywhere: the right-click menu on the
// library and the sidebar, the game's own page, the Ctrl+K palette.
//
// One place, so that "Stop tracking" from a menu is the same act as the
// button on the game's page — same undo, same cloud question afterwards —
// rather than a second, slightly different copy of it.
import { derived, get, writable } from 'svelte/store';
import { api, native } from './api.js';
import { askConfirm, gameList, games, navigate, toast, view } from './stores.js';
import { hiddenKeys, withUndo } from './undo.js';
import { newestSave, whenLabel } from './snapshots.js';
import { askRestore } from './restore.js';
import { t } from './i18n.js';
import { restoreKey } from './toasts.js';
import { collections, toggleFavourite } from './collections.js';

/** The game whose collections are being edited, or null. */
export const collectionsDialog = writable(null);

/** The library as shown: without games on their way out (see undo.js). */
export const visibleGames = derived([gameList, hiddenKeys], ([$games, $hidden]) => $games.filter((g) => !$hidden.has(g.id)));

/** Asks for every game in the library to be synced now: the Library's Sync
 *  button, the sync panel and the palette all mean this. A game being played
 *  answers that it syncs when the session ends, which is not a failure. */
export function syncAllGames() {
  for (const g of get(visibleGames)) api.post(`/api/games/${g.id}/sync`).catch(() => {});
}

// In the reader's language, as of when it is said.
const say = (key, params) => get(t)(key, params);

/** The newest snapshot on the branch being played, or null. */
export const latestSnapshot = (game) => newestSave(game?.branches?.[game.activeBranch]?.snapshots);

/** Whether a game can be launched from here: it has a program or a Steam App
 *  ID, and is not known to be missing from this device — Steam asked to run a
 *  game it does not have offers to install it instead (daemon.InstallState). */
export function canLaunch(game) {
  return !!(game?.appId || game?.exePath) && game.installed !== 'not-found';
}

/** The menu for one game, in order; `null` is a divider. Pure, so tested.
 *  `favourite` is whether the game is in Favourites. */
export function gameMenuItems(game, { now = new Date(), favourite = false } = {}) {
  const latest = latestSnapshot(game);
  return [
    { id: 'open', label: say('common.open') },
    { id: 'favourite', label: say(favourite ? 'gameMenu.favouriteRemove' : 'gameMenu.favouriteAdd') },
    { id: 'collections', label: say('gameMenu.collections') },
    { id: 'rename', label: say('gameMenu.rename') },
    null,
    { id: 'sync', label: say('gameMenu.sync') },
    { id: 'snapshot', label: say('gameMenu.snapshot') },
    ...(canLaunch(game) ? [{ id: 'launch', label: say('gameMenu.launch') }] : []),
    { id: 'folder', label: say('gameMenu.folder') },
    {
      id: 'restore-latest',
      label: say('gameMenu.restoreLatest'),
      disabled: !latest,
      hint: latest ? whenLabel(latest.timestamp, now) : say('gameMenu.noneYet')
    },
    null,
    { id: 'untrack', label: say('gameMenu.untrack'), danger: true }
  ];
}

// Does one thing to a game and says how it went; a failure offers to try
// again. `shown` goes to the toasts (lib/toasts.js): the game, a key.
async function attempt(fn, success, shown = {}) {
  try {
    await fn();
    if (success) toast(success, 'success', shown);
  } catch (e) {
    toast(e.message, 'error', { ...shown, retry: () => attempt(fn, success, shown) });
  }
}

export async function runGameAction(id, game) {
  switch (id) {
    case 'open':
      return navigate('game', { gameId: game.id });
    case 'sync':
      return attempt(() => api.post(`/api/games/${game.id}/sync`), say('toast.syncing'), { game, detail: game.name });
    case 'snapshot':
      return attempt(() => api.post(`/api/games/${game.id}/snapshot`, { comment: '' }), say('toast.snapshotTaken'), { game, detail: game.name });
    case 'launch':
      return attempt(() => api.post(`/api/games/${game.id}/launch`), say('toast.launching'), { game, detail: game.name });
    case 'folder': {
      const problem = await native.openFolder(game.savePath);
      if (problem) toast(problem, 'error');
      return;
    }
    case 'restore-latest':
      return restoreLatest(game);
    case 'untrack':
      return untrackGame(game);
    case 'favourite':
      return toggleFavourite(get(collections), game);
    case 'collections':
      return collectionsDialog.set(game);
    case 'rename':
      // On the game's page, where its name is: `rename` opens the name for
      // editing there (GameHero). A new value each time, so asking twice
      // for the same game opens it again.
      return navigate('game', { gameId: game.id, rename: Date.now() });
  }
}

/** The longest name a game can have, in characters (store.MaxGameNameLength). */
export const MAX_GAME_NAME = 120;

/** A typed game name as it would be kept — trimmed — or why it cannot be:
 *  {name} or {error}. The same rules as the daemon's store.CleanGameName, so
 *  the field can say so before anything is sent. Pure, so tested. */
export function cleanGameName(raw) {
  const name = String(raw ?? '').trim();
  if (!name) return { error: say('toast.nameEmpty') };
  const length = [...name].length;
  if (length > MAX_GAME_NAME) return { error: say('toast.nameLong', { max: MAX_GAME_NAME, n: length }) };
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f-\u009f]/.test(name)) return { error: say('toast.nameBreaks') };
  return { name };
}

/** Renames a game on this device. Its ID stays, so sync, snapshots and cloud
 *  copies carry on under it; other devices keep their own name for it.
 *  Resolves to whether it was renamed. */
export async function renameGame(game, raw) {
  const { name, error } = cleanGameName(raw);
  if (error) {
    toast(error, 'error');
    return false;
  }
  if (name === game.name) return true;
  try {
    await api.patch(`/api/games/${game.id}`, { name });
    toast(say('toast.renamed', { name }), 'success');
    return true;
  } catch (e) {
    toast(e.message, 'error');
    return false;
  }
}

async function restoreLatest(game) {
  const snap = latestSnapshot(game);
  if (!snap) return;
  if (!(await askRestore(game, snap))) return;
  return attempt(() => api.post(`/api/games/${game.id}/rollback`, { snapshotId: snap.id }), say('toast.restored', { name: game.name }), {
    key: restoreKey(game.id),
    game
  });
}

/** Stops tracking a game, with a few seconds to undo it. */
export async function untrackGame(game) {
  const current = get(view);
  if (current.name === 'game' && current.params?.gameId === game.id) navigate('home');
  const outcome = await withUndo({
    message: `${say('toast.untracked', { name: game.name })} — ${say('toast.untrackedDetail')}`,
    title: say('toast.untracked', { name: game.name }),
    detail: say('toast.untrackedDetail'),
    game,
    keys: [game.id],
    stillThere: (id) => !!get(games)[id],
    run: () => api.del(`/api/games/${game.id}`)
  });
  if (outcome === 'done') offerCloudCleanup(game);
  return outcome;
}

/** Stops tracking several games at once, with the same few seconds. */
export function untrackGames(list) {
  const ids = list.map((g) => g.id);
  const n = ids.length;
  return withUndo({
    message: say('toast.untrackedMany', { n }),
    keys: ids,
    stillThere: (id) => !!get(games)[id],
    run: () => api.post('/api/games/untrack-bulk', { ids })
  });
}

// Cloud copies outlive an untrack unless removed. Offered, not asked: a
// dialog arriving seconds after the click, over whatever is on screen by
// then, would be answered without being read.
async function offerCloudCleanup(game) {
  let settings;
  try {
    settings = await api.get('/api/settings');
  } catch {
    return;
  }
  if (!settings?.cloudSync?.ready) return;
  toast(say('toast.cloudKept', { name: game.name }), 'info', {
    game,
    ttl: 12000,
    action: {
      label: say('toast.cloudDelete'),
      run: async () => {
        const ok = await askConfirm(say('toast.cloudConfirm', { name: game.name }), {
          title: say('toast.cloudConfirmTitle'),
          confirmText: say('toast.cloudConfirmYes'),
          danger: true
        });
        if (!ok) return;
        try {
          const res = await api.post(`/api/cloud/delete-game/${game.id}`);
          toast(res.deleted > 0 ? say('toast.cloudRemoved', { n: res.deleted }) : say('toast.cloudNone'), 'success');
        } catch (e) {
          toast(say('toast.cloudFailed', { error: e.message }), 'error');
        }
      }
    }
  });
}
