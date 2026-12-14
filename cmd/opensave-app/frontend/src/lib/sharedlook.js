// "Same look on my other devices" (p2p/look.go, routes_look.go).
//
// What travels: the theme, light or dark, the accent colour and the colours
// you picked, your own themes, and whether a game's page takes its colours
// from the cover. What stays with each device: text size, motion, the
// controller, the Library's background and layout, and this switch itself. A
// Steam Deck at arm's length and a PC on a desk want different sizes; they
// can still look the same.
//
// The newest change wins, on whichever device it was made. A look that
// arrives is checked as one read from a file is (sanitizeAppearance), and
// only its travelling parts are taken.

import { get } from 'svelte/store';
import { appearance, sanitizeAppearance } from './appearance.js';

export const LOOK_FIELDS = ['family', 'theme', 'accent', 'customAccents', 'customThemes', 'coverColours'];
const CHANGED_KEY = 'opensave.lookChangedMs';

/** The travelling part of an appearance. */
export function lookOf(a) {
  const out = {};
  for (const k of LOOK_FIELDS) out[k] = a?.[k];
  return out;
}

/** An appearance with a look laid over it; everything else stays as it was. */
export function withLook(a, look) {
  if (!look || typeof look !== 'object') return sanitizeAppearance(a);
  const next = { ...a };
  for (const k of LOOK_FIELDS) if (k in look) next[k] = look[k];
  return sanitizeAppearance(next);
}

/** Parses a look as sent; null for anything that is not one. */
export function parseLook(text) {
  try {
    const v = JSON.parse(text);
    return v && typeof v === 'object' && !Array.isArray(v) ? v : null;
  } catch {
    return null;
  }
}

/**
 * Keeps this device's look and the shared one together. `api` is lib/api.js's
 * (get/post); `events` is a store of looks taken from other devices.
 * Returns a function that stops it.
 */
export function startSharedLook({ api, events, storage = globalThis.localStorage, now = () => Date.now(), delay = 800 }) {
  let changedMs = Number(storage?.getItem?.(CHANGED_KEY)) || 0;
  let lastKey = JSON.stringify(lookOf(get(appearance)));
  let lastShared = get(appearance).sameLook;
  let timer = null;
  let applying = false;

  const remember = (ms) => {
    changedMs = ms;
    try {
      storage?.setItem?.(CHANGED_KEY, String(ms));
    } catch {}
  };
  const take = (l) => {
    if (!l?.shared || !l.look || !(l.changedMs > changedMs) || !get(appearance).sameLook) return false;
    const look = parseLook(l.look);
    if (!look) return false;
    applying = true;
    appearance.update((a) => withLook(a, look));
    applying = false;
    lastKey = JSON.stringify(lookOf(get(appearance)));
    remember(l.changedMs);
    return true;
  };
  const send = async () => {
    const a = get(appearance);
    try {
      const answer = await api.post('/api/look', { look: JSON.stringify(lookOf(a)), changedMs: changedMs, shared: a.sameLook });
      take(answer);
    } catch {
      // The next change, or the next start, tries again.
    }
  };

  const stopAppearance = appearance.subscribe((a) => {
    const key = JSON.stringify(lookOf(a));
    const sharedChanged = a.sameLook !== lastShared;
    lastShared = a.sameLook;
    if (applying) return;
    if (key !== lastKey) {
      lastKey = key;
      remember(now());
    } else if (!sharedChanged) {
      return;
    }
    if (!a.sameLook && !sharedChanged) return;
    clearTimeout(timer);
    timer = setTimeout(send, sharedChanged ? 0 : delay);
  });
  const stopEvents = events.subscribe((l) => l && take(l));
  // At start: another device's change may have arrived while this one was closed.
  api
    .get('/api/look')
    .then((l) => take(l))
    .catch(() => {});

  return () => {
    clearTimeout(timer);
    stopAppearance();
    stopEvents();
  };
}
