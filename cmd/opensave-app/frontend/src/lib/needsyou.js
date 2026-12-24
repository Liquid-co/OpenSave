// What needs you, as one list: the bell, the card at the top of the Library,
// the number on the bell and beside Library in the sidebar, and the Steam
// Deck's pill and panel all read this one, so they always agree on what is in
// it and how many there are. An update on offer is not in it: it waits on
// nobody.
import { derived, get, readable, writable } from 'svelte/store';
import { games, conflicts, locationConflicts, waitingThere, pairingRequests, cloudOffers, newGames, navigate, toast } from './stores.js';
import { notifyPrefs } from './notifyprefs.js';
import { waitingOnYou, loadCleared, saveCleared, notCleared } from './notifications.js';
import { timeAgoParts } from './timeago.js';
import { api } from './api.js';
import { t } from './i18n.js';
import { motionOn } from './motion.js';

/** What was put away from the bell on this device. */
export const cleared = writable(loadCleared());
export function setCleared(next) {
  cleared.set(next);
  saveCleared(next);
}

// "5 days ago" must not stay so for as long as the window is open.
const clock = readable(Date.now(), (set) => {
  const tick = setInterval(() => set(Date.now()), 60_000);
  return () => clearInterval(tick);
});

/** All of it, what was put away here included. */
export const waiting = derived(
  [games, conflicts, locationConflicts, waitingThere, pairingRequests, cloudOffers, newGames, notifyPrefs, clock, t],
  ([$games, $conflicts, $locationConflicts, $waitingThere, $pairingRequests, $cloudOffers, $newGames, $prefs, $now, $t]) => {
    const ago = (at) => {
      const { kind, ...params } = timeAgoParts(at, $now);
      return kind === 'invalid' ? params.text : $t('timeAgo.' + kind, params);
    };
    return waitingOnYou(
      {
        games: $games,
        conflicts: $conflicts,
        locationConflicts: $locationConflicts,
        waitingThere: $waitingThere,
        pairingRequests: $pairingRequests,
        cloudOffers: $cloudOffers,
        // Turned off in Settings, they are told nowhere; Scan still finds them.
        newGames: $prefs.newGames ? $newGames : []
      },
      $t,
      ago
    );
  }
);

/** What needs you now: the list every screen shows, and its length the
 *  number every screen says. */
export const needsYou = derived([waiting, cleared], ([$waiting, $cleared]) => notCleared($waiting, $cleared));

/** What the button that deals with an item says, '' where there is nothing to
 *  press here. */
export function actionKey(item) {
  if (item.kind === 'there') return '';
  if (item.kind === 'conflict' || item.kind === 'location') return 'conflictDialog.chooseSave';
  return item.kind === 'offer' ? 'cloudOffer.bring' : 'home.needs.review';
}

/** What that button does: brings the save on offer, or goes where the rest
 *  are answered. */
export const act = (item) => (item.kind === 'offer' ? bringOffer(item.offer) : answer(item));

/** Goes where an item is dealt with. */
export function answer(item) {
  if (item.kind === 'pair') {
    // The request is already on screen, over every page: the keyboard goes to
    // it, and it moves a little, for whoever had not noticed it.
    const card = document.getElementById('pair-' + item.id.slice('pair:'.length))?.closest('.pair-card');
    card?.querySelector('.btn.primary')?.focus();
    if (get(motionOn)) card?.animate([{ transform: 'none' }, { transform: 'translateY(6px)' }, { transform: 'none' }], { duration: 260, easing: 'ease-out' });
    return;
  }
  if (item.kind === 'new') {
    // The scan lists them with everything else, so this has done its job. The
    // time makes each request its own (Home starts one scan per value).
    navigate('home', { scan: Date.now() });
    putOff(item);
    return;
  }
  navigate(item.go.view, item.go.params ?? {});
}

/** Takes the save another device put in the cloud. */
export async function bringOffer(offer) {
  try {
    await api.post('/api/cloud/offers/accept', { gameId: offer.gameId, snapshotId: offer.snapshotId });
    toast(get(t)('cloudOffer.acceptedToast', { device: offer.deviceName, game: offer.gameName }), 'success');
  } catch (e) {
    toast(e.message, 'error');
  }
}

/** "Not now", for what can wait: put away on every screen, not just the one
 *  it was said on. Resolves to whether it was. */
export async function putOff(item) {
  try {
    if (item.kind === 'new') await api.post('/api/presets/new/dismiss', {});
    else if (item.kind === 'offer') await api.post('/api/cloud/offers/dismiss', { gameId: item.offer.gameId, snapshotId: item.offer.snapshotId });
    return true;
  } catch (e) {
    toast(e.message, 'error');
    return false;
  }
}
