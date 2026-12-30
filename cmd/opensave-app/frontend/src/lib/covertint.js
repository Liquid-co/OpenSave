// A game's colour, taken from its cover art: for its page's Play button and
// tab underline, when Settings → Appearance says so (coverColours). Never
// used as-is: the same rules as the accent make it readable — a fill its
// label reads on at 4.5:1, a text colour that reads on the page.
//
// Taken from the colourful part of the cover, not its average: a dark cover
// with one bright figure is that figure's colour, not brown. A cover with
// next to no colour in it (black and white, grey) gives none, and the page
// keeps the accent.
//
// And how light a cover is, for the picture behind the page (LibraryBackdrop).
import { hsvToHex, accentFill, accentText, onAccent, hexToRgb, darken, lighten } from './appearance.js';
import { LABEL_CONTRAST } from './colour.js';
import { isDaemonURL } from './api.js';

/**
 * The colour in RGBA pixels, or null when there is too little of it.
 * Each pixel counts by how colourful and how bright it is; hues are averaged
 * round the circle, so red at 350 and red at 10 make red, not cyan.
 */
export function tintFromPixels(data) {
  let x = 0;
  let y = 0;
  let sSum = 0;
  let vSum = 0;
  let total = 0;
  let pixels = 0;
  for (let i = 0; i + 3 < data.length; i += 4) {
    if (data[i + 3] < 128) continue;
    pixels++;
    const r = data[i] / 255;
    const g = data[i + 1] / 255;
    const b = data[i + 2] / 255;
    const max = Math.max(r, g, b);
    const d = max - Math.min(r, g, b);
    const s = max ? d / max : 0;
    if (max < 0.18 || s < 0.22) continue;
    let h = 0;
    if (max === r) h = ((g - b) / d) % 6;
    else if (max === g) h = (b - r) / d + 2;
    else h = (r - g) / d + 4;
    h = ((h * 60 + 360) % 360) * (Math.PI / 180);
    const w = s * s * max;
    x += Math.cos(h) * w;
    y += Math.sin(h) * w;
    sSum += s * w;
    vSum += max * w;
    total += w;
  }
  // Under about a twentieth of the cover's worth of strong colour: none.
  if (!pixels || total < pixels * 0.05) return null;
  const hue = ((Math.atan2(y, x) * 180) / Math.PI + 360) % 360;
  const s = Math.min(0.85, Math.max(0.42, sSum / total));
  const v = Math.min(0.95, Math.max(0.72, vSum / total));
  return hsvToHex(hue, s, v);
}

// How light a cover may be behind a dark page, as the mean relative luminance
// of its own pixels. Most covers are under it; a yellow or a snow-white one is
// two or three times over, and lit the whole page rather than the top of it.
const BACKDROP_LIGHT = 0.18;

/**
 * How far to hold a cover back when it is the page's backdrop: 1 for one dark
 * enough as it is, less for a bright one, to multiply its brightness by. The
 * colour stays; only the light goes.
 */
export function holdFromPixels(data) {
  const linear = (v) => (v <= 10 ? v / 3294 : ((v / 255 + 0.055) / 1.055) ** 2.4);
  let light = 0;
  let pixels = 0;
  for (let i = 0; i + 3 < data.length; i += 4) {
    if (data[i + 3] < 128) continue;
    light += 0.2126 * linear(data[i]) + 0.7152 * linear(data[i + 1]) + 0.0722 * linear(data[i + 2]);
    pixels++;
  }
  const mean = pixels ? light / pixels : 0;
  // Light goes roughly as brightness to the power of 2.2.
  return mean > BACKDROP_LIGHT ? (BACKDROP_LIGHT / mean) ** (1 / 2.2) : 1;
}

/** The page's CSS variables for a colour, readable in the theme. */
export function tintVars(hex, theme = 'dark') {
  const fill = accentFill(hex);
  const on = onAccent(hex);
  return {
    '--game-accent': hex,
    '--game-accent-rgb': hexToRgb(hex).join(', '),
    '--game-fill': fill,
    '--game-on-fill': on,
    '--game-fill-hover': on === '#ffffff' ? darken(fill, 0.1) : lighten(fill, 0.1),
    '--game-text': accentText(hex, theme),
    '--game-label': accentText(hex, theme, undefined, LABEL_CONTRAST)
  };
}

// Each cover is read once: a few hundred pixels of it. The bytes are fetched,
// so the canvas is never tainted by an image from another origin; null when
// they cannot be.
async function pixelsOf(url, w, h) {
  try {
    const res = await fetch(url);
    if (!res.ok) return null;
    const bitmap = await createImageBitmap(await res.blob());
    const canvas = document.createElement('canvas');
    canvas.width = w;
    canvas.height = h;
    const c = canvas.getContext('2d', { willReadFrequently: true });
    c.drawImage(bitmap, 0, 0, w, h);
    bitmap.close?.();
    return c.getImageData(0, 0, w, h).data;
  } catch {
    return null;
  }
}

const once = (cache, url, read) => {
  if (!cache.has(url)) cache.set(url, read());
  return cache.get(url);
};
const tints = new Map();
const holds = new Map();

/** A cover's colour (a hex), or null. */
export function coverTint(url) {
  if (!url) return Promise.resolve(null);
  return once(tints, url, async () => {
    const data = await pixelsOf(url, 24, 36);
    return data ? tintFromPixels(data) : null;
  });
}

/** How far to hold a cover back as a backdrop (holdFromPixels), 1 when it
 *  cannot be read: one of the reader's own from another site. */
export function coverHold(url) {
  if (!isDaemonURL(url)) return Promise.resolve(1);
  return once(holds, url, async () => {
    const data = await pixelsOf(url, 48, 22);
    return data ? holdFromPixels(data) : 1;
  });
}
