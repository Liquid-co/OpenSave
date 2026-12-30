// Moving focus by direction, the way a controller moves through a console's
// menus: from the control in focus to the nearest one that way.
//
// Nearest means along the direction first, and across it second, weighted so
// a control straight ahead beats a closer one off to the side — pressing
// right from a tile goes to the next tile in the row, not to the sidebar entry
// that happens to be nearer as the crow flies. Off to the side is the gap
// between the two, not between their middles: a wide box straight below a tab
// is straight below it, however far its middle is.

/** @typedef {{left: number, top: number, right: number, bottom: number}} Rect */

const centre = (r) => ({ x: (r.left + r.right) / 2, y: (r.top + r.bottom) / 2 });

/**
 * The index of the rect to go to from `from`, heading `dir` ('up', 'down',
 * 'left' or 'right'), among `rects`; -1 when nothing lies that way.
 * @param {Rect[]} rects
 * @param {Rect} from
 * @param {'up'|'down'|'left'|'right'} dir
 */
export function nextInDirection(rects, from, dir) {
  const c = centre(from);
  let best = -1;
  let bestScore = Infinity;
  rects.forEach((r, i) => {
    if (r === from) return;
    const p = centre(r);
    // How far its middle is past the edge being moved across; how far it is
    // that way from edge to edge; how far off the line its middle is; and the
    // gap between the two across the line, nought when they are level.
    let ahead;
    let along;
    let across;
    let gap;
    switch (dir) {
      case 'right':
        ahead = p.x - from.right;
        along = r.left - from.right;
        across = Math.abs(p.y - c.y);
        gap = Math.max(0, r.top - from.bottom, from.top - r.bottom);
        break;
      case 'left':
        ahead = from.left - p.x;
        along = from.left - r.right;
        across = Math.abs(p.y - c.y);
        gap = Math.max(0, r.top - from.bottom, from.top - r.bottom);
        break;
      case 'down':
        ahead = p.y - from.bottom;
        along = r.top - from.bottom;
        across = Math.abs(p.x - c.x);
        gap = Math.max(0, r.left - from.right, from.left - r.right);
        break;
      case 'up':
        ahead = from.top - p.y;
        along = from.top - r.bottom;
        across = Math.abs(p.x - c.x);
        gap = Math.max(0, r.left - from.right, from.left - r.right);
        break;
      default:
        return;
    }
    // That way means past the edge, and no further off to the side than it
    // is ahead: at the end of a row, right does not reach round the corner to
    // a button above it.
    if (ahead <= 0 || gap > ahead) return;
    // The middles only break ties between controls level with each other.
    const score = Math.max(0, along) + gap * 3 + across / 4;
    if (score < bestScore) {
      bestScore = score;
      best = i;
    }
  });
  return best;
}

/**
 * The next row up or down all the same, when nothing lies straight that way: a
 * last row shorter than the one above it, or a button on its own at the other
 * side. The nearest row wholly past `from`, and in it the rect nearest across.
 */
function nextRow(rects, from, dir) {
  if (dir !== 'up' && dir !== 'down') return -1;
  const past = (r) => (r === from ? -1 : dir === 'down' ? r.top - from.bottom : from.top - r.bottom);
  const across = (r) => Math.max(0, r.left - from.right, from.left - r.right);
  const beyond = rects.filter((r) => past(r) >= 0);
  if (!beyond.length) return -1;
  const row = beyond.reduce((a, b) => (past(b) < past(a) ? b : a));
  const inRow = beyond.filter((r) => r.top < row.bottom && r.bottom > row.top);
  return rects.indexOf(inRow.reduce((a, b) => (across(b) < across(a) ? b : a)));
}

/**
 * nextInDirection, staying in the part of the window `from` is in first:
 * `regions[i]` names the part rects[i] is in (the title bar, the sidebar, the
 * page, the status bar). Only when nothing lies that way in the same part does
 * it cross into another. Up from the top row of the page used to land in the
 * title bar, and left from a card in the status bar's row could reach the
 * sidebar, because whatever was nearest in the whole window won.
 * @param {Rect[]} rects
 * @param {(string|null)[]} regions
 * @param {number} fromIndex
 * @param {'up'|'down'|'left'|'right'} dir
 */
export function nextInRegion(rects, regions, fromIndex, dir) {
  const here = regions[fromIndex];
  const from = rects[fromIndex];
  const same = rects.flatMap((r, i) => (regions[i] === here ? [i] : []));
  const part = same.map((i) => rects[i]);
  const row = () => same[nextRow(part, from, dir)] ?? -1;
  if (here == null) {
    const i = nextInDirection(rects, from, dir);
    return i >= 0 ? i : row();
  }
  const i = same[nextInDirection(part, from, dir)] ?? row();
  return i >= 0 ? i : nextInDirection(rects, from, dir);
}

/** The parts of the window movement stays within before crossing; the last is
 *  the list of sections in Settings. */
export const REGIONS = '.titlebar, aside, main, footer, .menu > .side';

/** Whatever is in front of the page: a dialog, the palette, a menu. Focus
 *  stays inside the frontmost one, and B closes it rather than going back. */
export const LAYERS = '.overlay, .backdrop[role="presentation"], .menu, [role="dialog"]';

const FOCUSABLE =
  'button:not([disabled]), a[href], input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

/** What focus can move among now: inside the dialog in front if one is
 *  open, else the whole window; only what is on screen and not hidden. */
export function focusables(doc = globalThis.document) {
  const dialogs = doc.querySelectorAll(LAYERS);
  const scope = dialogs.length ? dialogs[dialogs.length - 1] : doc.body;
  return [...scope.querySelectorAll(FOCUSABLE)].filter((el) => {
    // [data-spatial-skip]: reached by its own buttons, not the D-pad (the
    // Steam Deck's tabs, which L1 and R1 move between).
    if (el.closest('[hidden], [aria-hidden="true"], [data-spatial-skip]')) return false;
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  });
}

/**
 * Where each control is, for moving among them. One in a bar that is held at
 * the top while the page scrolls under it ([data-stuck], GameDetail) counts as
 * being where the bar sits in the page: it lies over rows scrolled away, and
 * read where it is drawn, Up from the row under it went to the bar and not to
 * the row above.
 */
export function rectsFor(els) {
  const bar = els.map((el) => el.closest('[data-stuck]')).find(Boolean);
  const rects = els.map((el) => el.getBoundingClientRect());
  if (!bar) return rects;
  const place = bar.previousElementSibling?.getBoundingClientRect();
  if (!place) return rects;
  const up = bar.getBoundingClientRect().top - place.top;
  return rects.map((r, i) => (bar.contains(els[i]) ? { left: r.left, right: r.right, top: r.top - up, bottom: r.bottom - up } : r));
}

/** Down from a bar held at the top: the first row wholly in sight under it,
 *  however far to the side its buttons are. -1 when not in such a bar. */
export function underBar(els, current) {
  const bar = current.closest('[data-stuck]');
  if (!bar) return -1;
  const { bottom } = bar.getBoundingClientRect();
  const { left, right } = current.getBoundingClientRect();
  const page = current.closest('main');
  const rects = els.map((el) => (el.closest('main') === page && !bar.contains(el) ? el.getBoundingClientRect() : { left: 0, right: 0, top: -1e9, bottom: -1e9 }));
  return nextRow(rects, { left, right, top: bottom, bottom }, 'down');
}

/** Moves focus one step `dir` from what is focused, and says whether it did. */
export function moveFocus(dir, doc = globalThis.document) {
  const els = focusables(doc);
  if (els.length === 0) return false;
  const current = doc.activeElement;
  if (!current || current === doc.body || !els.includes(current)) {
    // Nothing in focus yet: start in the page, not in the sidebar.
    const start = els.find((el) => el.closest('main')) ?? els[0];
    start.focus();
    start.scrollIntoView?.({ block: 'nearest' });
    return true;
  }
  let i = dir === 'down' ? underBar(els, current) : -1;
  if (i < 0) i = nextInRegion(rectsFor(els), els.map((el) => el.closest(REGIONS)), els.indexOf(current), dir);
  if (i < 0) return false;
  els[i].focus();
  els[i].scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
  return true;
}
