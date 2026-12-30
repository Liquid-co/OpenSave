// The Steam Deck layout (DeckHomeV3, DeckNotifyV3, DeckGameV3): the same
// app at arm's length, driven by the controller. Pages are tabs along the top
// that L1 and R1 step through, the Library opens on the game played last,
// what needs you waits behind one pill that the Menu button opens, and a bar
// along the bottom says what each button does right now.

import { writable } from 'svelte/store';

export const DECK_LAYOUTS = ['auto', 'on', 'off'];

/** Whether the Deck layout is on: by itself on a Steam Deck or a handheld
 *  PC set as one in Settings (lib/devices.js), or when set. */
export function deckLayoutOn(mode, { deviceType = 'desktop' } = {}) {
  if (mode === 'on') return true;
  if (mode === 'off') return false;
  return deviceType === 'deck' || deviceType === 'handheld';
}

/** The pages along the top, in order. */
export const DECK_TABS = ['home', 'activity', 'devices', 'cloud', 'settings'];

/** The tab after (or before) the one showing; a page not among them (a game)
 *  counts as the Library it was opened from. */
export function deckTabStep(current, delta) {
  const i = Math.max(0, DECK_TABS.indexOf(current));
  return DECK_TABS[(i + delta + DECK_TABS.length) % DECK_TABS.length];
}

/** A request for the game page to move between its own tabs (L1/R1 there). */
export const gameTabStep = writable(null);

/** Whether the Deck layout is showing now (App.svelte keeps it). */
export const deckOn = writable(false);

/** Whether "Needs you" is open (the Menu button). */
export const needsYouOpen = writable(false);

/** A request for Settings to move between its sections (L2/R2 there). */
export const sectionStep = writable(null);

/** Whether a text field has the focus: the hint bar says how to bring up the
 *  Deck's keyboard then, which is not obvious from a controller. */
export const typing = writable(false);

/** Whether an element takes typed text (the on-screen keyboard's business). */
export const isTextField = (el) =>
  !!el?.matches?.('input:not([type="checkbox"]):not([type="radio"]):not([type="range"]):not([type="button"]), textarea, [contenteditable="true"]');

/**
 * What each button does now, for the bar along the bottom: [glyph, catalog
 * key]. `layer` is what is open over the page: 'needs' (Needs you),
 * 'settings', 'dialog' (any other), or ''. `textField`: one has the focus.
 */
export function deckHints(view, layer = '', { textField = false } = {}) {
  const keyboard = textField ? [['STEAM + X', 'deck.hint.keyboard']] : [];
  if (layer === 'needs') return [['A', 'deck.hint.open'], ['B', 'deck.hint.close']];
  if (layer === 'dialog') return [...keyboard, ['A', 'deck.hint.select'], ['B', 'deck.hint.close']];
  if (layer === 'settings') return [...keyboard, ['A', 'deck.hint.select'], ['L2 R2', 'deck.hint.sections'], ['Y', 'deck.hint.searchSettings'], ['B', 'deck.hint.back']];
  if (view === 'game') return [['A', 'deck.hint.select'], ['L1 R1', 'deck.hint.tabs'], ['X', 'deck.hint.options'], ['Y', 'deck.hint.snapshot'], ['B', 'deck.hint.back']];
  if (view === 'home') return [['A', 'deck.hint.select'], ['X', 'deck.hint.gameMenu'], ['Y', 'deck.hint.search'], ['☰', 'deck.hint.needsYou'], ['B', 'deck.hint.back']];
  return [...keyboard, ['A', 'deck.hint.select'], ['Y', 'deck.hint.search'], ['☰', 'deck.hint.needsYou'], ['B', 'deck.hint.back']];
}

/** The element the right stick scrolls: the nearest one around `el` that
 *  scrolls up and down, else `fallback`. */
export function scrollerOf(el, fallback = null, win = globalThis.window) {
  for (let n = el; n && n.nodeType === 1; n = n.parentElement) {
    const o = win?.getComputedStyle?.(n).overflowY;
    if ((o === 'auto' || o === 'scroll') && n.scrollHeight > n.clientHeight + 1) return n;
  }
  return fallback;
}
