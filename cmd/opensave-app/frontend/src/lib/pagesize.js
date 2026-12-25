// Measuring the page while it is drawn larger or smaller.
//
// Settings → Appearance → Size zooms the whole page (lib/appearance.js), and
// the browser then has two units. What it reports — an element's box, the
// pointer, the window's own size — is in window pixels. What a style is given
// is in page pixels, which the zoom multiplies on the way to the screen. A
// position measured and handed straight back as a style is multiplied twice:
// at 125%, a list hung from a button near the right edge opened outside the
// window, and it looked as if pressing the button did nothing.
//
// So whatever turns a measurement into a style goes through here. (offsetLeft,
// offsetWidth, clientWidth and bind:clientWidth are page pixels already.)
// In CSS the same holds for the window's units: use var(--vh) and var(--vw),
// not vh and vw, and @container app, not @media, for its width (app.css).
import { derived, readable } from 'svelte/store';
import { appearance } from './appearance.js';

/** How much larger than itself the page is drawn: 1 at 100%. */
export const pageZoom = (doc = globalThis.document) => Number(doc?.documentElement?.style.zoom) || 1;

/** A measured box (getBoundingClientRect) in page pixels. */
export function toPage(rect, zoom = pageZoom()) {
  const { left, top, width, height } = rect;
  return {
    left: left / zoom,
    top: top / zoom,
    width: width / zoom,
    height: height / zoom,
    right: (left + width) / zoom,
    bottom: (top + height) / zoom
  };
}

/** An element's box in page pixels. */
export const boxOf = (el) => toPage(el.getBoundingClientRect());

/** The window's size in page pixels: how much room there is. */
export const pageSize = (win = globalThis.window, zoom = pageZoom()) => ({
  width: win.innerWidth / zoom,
  height: win.innerHeight / zoom
});

/**
 * Which way a panel hanging from a control opens, and how tall it can be:
 * down, unless it does not fit there and there is more room above. The room
 * ends where whatever it sits in stops showing it — the page's own scrolling
 * area, not only the window.
 * @param control the box it hangs from
 * @param wants its height, in page pixels
 * @returns {{up: boolean, room: number}}
 */
export function hangFrom(control, wants, gap = 12) {
  const at = boxOf(control);
  let top = 0;
  let bottom = pageSize().height;
  for (let n = control.parentElement; n; n = n.parentElement) {
    if (!/(auto|scroll|hidden|clip)/.test(getComputedStyle(n).overflowY)) continue;
    const r = boxOf(n);
    top = Math.max(top, r.top);
    bottom = Math.min(bottom, r.bottom);
  }
  return hangs({ above: at.top - top - gap, below: bottom - at.bottom - gap, wants });
}

/**
 * Where a panel drawn at the top of the page (lib/portal.js) goes when it
 * opens from a control: under it, lined up with one of its edges; over it
 * where there is no room under it; and in either case whole inside the
 * window. `room` is how tall it can be at most.
 * @param control the control's box, in page pixels (boxOf)
 * @returns {{left: number, top: number, room: number, up: boolean}}
 */
export function placeFrom(control, { width, height }, { align = 'left', gap = 8, edge = 12, page = pageSize() } = {}) {
  const room = page.height - edge * 2;
  const tall = Math.min(height, room);
  const below = page.height - edge - control.bottom - gap;
  const above = control.top - gap - edge;
  const up = tall > below && above > below;
  const within = (at, size, all) => Math.round(Math.max(edge, Math.min(at, all - edge - size)));
  return {
    left: within(align === 'right' ? control.right - width : control.left, width, page.width),
    top: within(up ? control.top - gap - tall : control.bottom + gap, tall, page.height),
    room,
    up
  };
}

/** What an element scrolls in: its nearest ancestor that does, or the page. */
export function scrollerOf(el) {
  let n = el.parentElement;
  while (n && !/(auto|scroll)/.test(getComputedStyle(n).overflowY)) n = n.parentElement;
  return n ?? document.documentElement;
}

/** The choice itself. Never less than 120 tall: shorter than that nothing in
 *  it can be read, and its own end then scrolls out of sight instead. */
export function hangs({ above, below, wants }) {
  const up = wants > below && above > below;
  return { up, room: Math.max(Math.floor(up ? above : below), 120) };
}

const windowWidth = readable(globalThis.innerWidth ?? 1440, (set) => {
  const read = () => set(globalThis.innerWidth);
  if (!globalThis.addEventListener) return;
  read();
  globalThis.addEventListener('resize', read);
  return () => globalThis.removeEventListener('resize', read);
});

/** Where an element's top is, in page pixels, by the layout alone: its box on
 *  screen, measured while a dialog is arriving, is a little small and a little
 *  low. */
export function topOf(node) {
  let top = 0;
  for (let n = node; n; n = n.offsetParent) top += n.offsetTop + (n === node ? 0 : n.clientTop);
  return top;
}

/** The window's width in page pixels, as it changes with the window and with
 *  the size the page is drawn at. */
export const pageWidth = derived([windowWidth, appearance], ([w, a]) => w / (a.scale || 1));
