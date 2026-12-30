// Going back to where you were (Settings → Appearance, "Going back keeps your
// place"): from a game to the page it was opened from, scrolled as it was left
// and with its search and filters still set.
//
// Pages are made anew each time one is opened, and share one scroller
// (App.svelte), so without this every page opens fresh, at its top. As a page
// is left it goes on the trail here: how far down it was, what had the focus,
// and whatever the parts of it say to keep (keeps). navigate and goBack
// (lib/stores.js) are the only ones to walk the trail.
//
// A game does not go on it when left for another game: back is to the page the
// games were picked from, however many were looked at in between.
import { onDestroy } from 'svelte';
import { writable, get } from 'svelte/store';

/** @typedef {{name: string, params: object, scroll: number, focus: object|null, kept: object}} Place */

const MOST = 20;

/** The pages left behind, the last one last. @type {import('svelte/store').Writable<Place[]>} */
export const trail = writable([]);

// What the parts of the page on screen say to keep, and the place being gone
// back to, for them to take up.
const readers = new Map();
let returning = null;

/** The same page, or the same game's. */
export const samePage = (a, b) => a?.name === b?.name && (a?.params?.gameId ?? '') === (b?.params?.gameId ?? '');

/**
 * For a part of a page, as it is made: `read` says what to keep of it when the
 * page is left. Returns what it kept the last time, if that place is being
 * gone back to, and otherwise null.
 */
export function keeps(key, read) {
  readers.set(key, read);
  onDestroy(() => readers.get(key) === read && readers.delete(key));
  const was = returning?.kept[key] ?? null;
  // Once: a part taken away and brought back on the same page starts afresh.
  if (was) delete returning.kept[key];
  return was;
}

const labelOf = (el) => el.getAttribute('title') || el.getAttribute('aria-label') || el.textContent.trim();

/** Which control of the page has the focus, to find it again: null when the
 *  pointer put it there, or in a text field, which would bring up a keyboard. */
export function focusMark(main, doc = globalThis.document) {
  const el = doc.activeElement;
  if (!el || !main.contains(el) || el.matches('input, textarea, select')) return null;
  const pad = doc.documentElement.dataset.input === 'pad';
  if (!pad && !el.matches(':focus-visible')) return null;
  const all = [...main.querySelectorAll(el.tagName)];
  const label = labelOf(el);
  return { tag: el.tagName, label, nth: all.filter((x) => labelOf(x) === label).indexOf(el), at: all.indexOf(el), of: all.length };
}

/** The control a mark stands for, on the page made anew: by its name, or by
 *  where it was if its words have changed ("just now") and nothing else has. */
export function findMark(main, mark) {
  if (!mark) return null;
  const all = [...main.querySelectorAll(mark.tag)];
  return all.filter((x) => labelOf(x) === mark.label)[mark.nth] ?? (all.length === mark.of ? all[mark.at] : null);
}

function placeOf(view, doc) {
  const kept = Object.fromEntries([...readers].map(([key, read]) => [key, read()]));
  const main = doc?.querySelector('main');
  return {
    name: view.name,
    // Which game, and nothing a link asked of the page ("open the scan").
    params: view.params?.gameId ? { gameId: view.params.gameId } : {},
    scroll: main?.scrollTop ?? 0,
    focus: main ? focusMark(main, doc) : null,
    kept
  };
}

/**
 * Leaves `from` for `to`, and says what to show. Going to the page that was
 * open just before is going back to it, whichever way it was asked for, unless
 * something is asked of it. With `on` false nothing is kept.
 */
export function leave(from, to, { on = true, doc = globalThis.document } = {}) {
  returning = null;
  if (!on) {
    trail.set([]);
    return to;
  }
  if (samePage(from, to)) return to;
  const past = get(trail);
  const last = past[past.length - 1];
  if (last && to.name !== 'game' && last.name === to.name && Object.keys(to.params ?? {}).length === 0) {
    trail.set(past.slice(0, -1));
    returning = last;
    return { name: last.name, params: last.params };
  }
  if (!(from.name === 'game' && to.name === 'game')) trail.set([...past, placeOf(from, doc)].slice(-MOST));
  return to;
}

/** The place going back leads to, and how far down the trail it is: the last
 *  one that is not this page, or of a game no longer there. */
function lastPlace(past, from, games) {
  for (let i = past.length - 1; i >= 0; i--) {
    if (samePage(past[i], from) || (past[i].name === 'game' && !games[past[i].params.gameId])) continue;
    return { at: i, place: past[i] };
  }
  return null;
}

/** Where going back from `from` leads: {name, params}, or null for the Library. */
export const backFrom = (past, from, games) => lastPlace(past, from, games)?.place ?? null;

/** Goes back from `from`, and says what to show. */
export function takeBack(from, games) {
  const found = lastPlace(get(trail), from, games);
  returning = found?.place ?? null;
  trail.update((past) => past.slice(0, found?.at ?? 0));
  return found ? { name: found.place.name, params: found.place.params } : { name: 'home', params: {} };
}

/** The place the page on screen was gone back to, if it was. */
export const returningTo = () => returning;

// How long the page may go on filling in after it is back: until it is long
// enough and nothing in it has changed size for a moment, and not past the
// point of someone waiting.
const SETTLED = 500;
const LONGEST = 3000;

/**
 * Puts the page back as it was left: its focus, and how far down it was. Parts
 * of a page arrive after it (covers, what the daemon is asked for), so this is
 * held to until the page has settled, or someone moves it. Returns a function
 * that lets go.
 */
export function putBack(main, place, { win = globalThis.window } = {}) {
  findMark(main, place.focus)?.focus({ preventScroll: true });
  let quiet;
  const go = () => {
    if (Math.abs(main.scrollTop - place.scroll) > 1) main.scrollTop = place.scroll;
    clearTimeout(quiet);
    // Not there yet: the page is still short of what was in it.
    if (Math.abs(main.scrollTop - place.scroll) <= 1) quiet = setTimeout(stop, SETTLED);
  };
  const moved = ['wheel', 'pointerdown', 'touchstart', 'keydown', 'focusin'];
  const stop = () => {
    clearTimeout(quiet);
    clearTimeout(end);
    grown.disconnect();
    main.style.overflowAnchor = '';
    for (const type of moved) win.removeEventListener(type, stop, true);
  };
  const end = setTimeout(stop, LONGEST);
  const grown = new win.ResizeObserver(go);
  // Held by its distance from the top: the browser would hold what is in sight
  // instead, and end up further down once a row above it had arrived.
  main.style.overflowAnchor = 'none';
  for (const child of main.children) grown.observe(child);
  for (const type of moved) win.addEventListener(type, stop, true);
  go();
  return stop;
}
