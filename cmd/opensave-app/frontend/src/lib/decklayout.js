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

/**
 * What each button does now, for the bar along the bottom: [glyph, catalog
 * key]. `layer` is what is open over the page: 'needs' (Needs you), 'dialog'
 * (any other), or ''.
 */
export function deckHints(view, layer = '') {
  if (layer === 'needs') return [['A', 'deck.hint.open'], ['B', 'deck.hint.close']];
  if (layer === 'dialog') return [['A', 'deck.hint.select'], ['B', 'deck.hint.close']];
  if (view === 'game') return [['A', 'deck.hint.select'], ['L1 R1', 'deck.hint.tabs'], ['X', 'deck.hint.options'], ['Y', 'deck.hint.snapshot'], ['B', 'deck.hint.back']];
  if (view === 'home') return [['A', 'deck.hint.select'], ['X', 'deck.hint.gameMenu'], ['Y', 'deck.hint.search'], ['☰', 'deck.hint.needsYou'], ['B', 'deck.hint.back']];
  return [['A', 'deck.hint.select'], ['Y', 'deck.hint.search'], ['☰', 'deck.hint.needsYou'], ['B', 'deck.hint.back']];
}
