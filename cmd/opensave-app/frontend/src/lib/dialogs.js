// Which dialogs are open, and where the app's notices go meanwhile: the
// toasts (components/Toasts.svelte) and the pairing card (PairingBanner).
//
// Both are always in the middle of the whole window, sidebar and all, so they
// share one line down it whatever page or dialog is open. Toasts sit at its
// bottom, above the status bar. While something is open over the page they go
// to its top, where they can be read and are clear of a dialog's buttons, and
// come back once the page is free again.
//
// Each dialog's own element carries `use:holdsDialog`.
import { writable } from 'svelte/store';
import { pageSize, topOf } from './pagesize.js';

export const openDialogs = writable(0);

/** How far down from the top of the window toasts may stand one under the
 *  other, in page pixels: as far as the dialog in front. Null: nothing is
 *  open that they go to the top for. */
export const toastRoom = writable(null);

// Those open, the last of them in front.
const open = [];
function tell() {
  openDialogs.set(open.length);
  toastRoom.set(open.at(-1)?.room() ?? null);
}

/**
 * Svelte action, on a dialog's own element.
 *
 * `fills`: it takes up the window (Settings), so there is no keeping clear of
 * it, and toasts stand over it. `atTop`: it is at the top itself (the search),
 * so they stay where they are.
 *
 * Counted until it starts to leave, not until it has gone: what a dialog's
 * button says it did arrived while the dialog was still fading, at the top of
 * the window, and dropped to the bottom a moment later.
 */
export function holdsDialog(node, { fills = false, atTop = false } = {}) {
  const me = { room: () => (atTop ? null : fills ? pageSize().height : topOf(node)) };
  const hold = () => {
    if (!open.includes(me)) open.push(me);
    tell();
  };
  const release = () => {
    if (open.includes(me)) open.splice(open.indexOf(me), 1);
    tell();
  };
  // The dimming around it is what leaves (lib/motion.js, dialogOut), and what
  // comes back if the same dialog is opened again before it has gone.
  const around = node.parentElement;
  around?.addEventListener('outrostart', release);
  around?.addEventListener('dialogback', hold);
  // In the middle of the window, it moves as either of them grows.
  const sizes = new ResizeObserver(tell);
  sizes.observe(node);
  addEventListener('resize', tell);
  hold();
  return {
    destroy() {
      around?.removeEventListener('outrostart', release);
      around?.removeEventListener('dialogback', hold);
      sizes.disconnect();
      removeEventListener('resize', tell);
      release();
    }
  };
}

/** How much of the top of the window the pairing card takes: toasts that are
 *  up there too hang below it. */
export const pairingRoom = writable(0);

// Menus and lists open over the page (a game's menu, a dropdown): they do not
// move the toasts, but the Steam Deck's hint bar says A and B work on them.
export const openLayers = writable(0);

export function holdsLayer() {
  openLayers.update((n) => n + 1);
  return { destroy: () => openLayers.update((n) => Math.max(n - 1, 0)) };
}
