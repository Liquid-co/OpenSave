// Giving the focus back when something that took it goes away: a dialog, a
// menu, Needs you. To what had it before, if that is still there; else to
// where the page starts ([data-deck-start], or its first control). With a
// keyboard or a controller, focus left on nothing means the next press does
// nothing, and nothing on screen says where you are.

const CONTROL = 'button, a[href], input, select, textarea, [tabindex]:not([tabindex="-1"])';

/** Whether focus is somewhere real now, outside `leaving`. */
function focusHeld(leaving, doc) {
  const now = doc.activeElement;
  return !!now && now.isConnected && now !== doc.body && !leaving?.contains(now) && now.matches(CONTROL);
}

/** Puts focus back on `opener`, or the page's start, unless it is held elsewhere. */
export function giveFocusBack(opener, leaving = null, doc = globalThis.document) {
  if (!doc || focusHeld(leaving, doc)) return;
  if (opener?.isConnected && !leaving?.contains(opener)) return opener.focus();
  const main = doc.querySelector('main');
  const start =
    main?.querySelector('[data-deck-start] button:not([disabled])') ??
    main?.querySelector('button:not([disabled]), a[href], input:not([disabled]):not([type="hidden"]), [tabindex="0"]');
  start?.focus();
}
