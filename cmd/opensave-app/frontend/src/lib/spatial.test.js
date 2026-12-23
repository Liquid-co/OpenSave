import { describe, expect, it } from 'vitest';
import { moveFocus, nextInDirection, nextInRegion, rectsFor, underBar } from './spatial.js';

const box = (left, top, w = 100, h = 60) => ({ left, top, right: left + w, bottom: top + h });

describe('nextInDirection', () => {
  // A sidebar entry at the left, and a row of three tiles with a second row.
  const sidebar = box(0, 200, 200, 30);
  const t1 = box(300, 100);
  const t2 = box(420, 100);
  const t3 = box(540, 100);
  const t4 = box(300, 200);
  const rects = [sidebar, t1, t2, t3, t4];

  it('goes along the row, and down to the one below', () => {
    expect(nextInDirection(rects, t1, 'right')).toBe(2);
    expect(nextInDirection(rects, t2, 'right')).toBe(3);
    expect(nextInDirection(rects, t1, 'down')).toBe(4);
    expect(nextInDirection(rects, t4, 'up')).toBe(1);
  });

  it('prefers straight ahead over nearer but off to the side', () => {
    // From the tile below, left goes to the sidebar entry level with it.
    expect(nextInDirection(rects, t4, 'left')).toBe(0);
    // From the first tile, left also reaches the sidebar: nothing else is that way.
    expect(nextInDirection(rects, t1, 'left')).toBe(0);
  });

  it('says when nothing lies that way', () => {
    expect(nextInDirection(rects, t3, 'right')).toBe(-1);
    expect(nextInDirection(rects, t1, 'up')).toBe(-1);
  });

  it('does not reach round a corner at the end of a row', () => {
    // A toolbar button above the row, over the last tile's right half: right
    // from the last tile is not there.
    const toolbar = box(600, 40, 60, 30);
    const withBar = [...rects, toolbar];
    expect(nextInDirection(withBar, t3, 'right')).toBe(-1);
    // Nor one well above and off to the right, further than it is along.
    const far = box(680, 0, 40, 20);
    expect(nextInDirection([...rects, far], t3, 'right')).toBe(-1);
    // But one ahead and a little higher is still that way.
    const near = box(700, 60, 40, 20);
    expect(nextInDirection([...rects, near], t3, 'right')).toBe(5);
    // And up from the last tile does reach the toolbar button.
    expect(nextInDirection(withBar, t3, 'up')).toBe(5);
  });

  it('goes down from a tab to the wide box below it, not across to the sidebar', () => {
    // A game page: a tab at the left of the page, a comment box the width of
    // it below, and a sidebar button off to the left a little further down.
    const tab = box(280, 164, 110, 37);
    const comment = box(295, 236, 800, 32);
    const sidebarAdd = box(209, 346, 24, 24);
    expect(nextInDirection([tab, comment, sidebarAdd], tab, 'down')).toBe(1);
  });

  it('among controls level with it, takes the one most in line', () => {
    const wide = box(1100, 236, 135, 34);
    const restore = box(1110, 340, 63, 30);
    const del = box(1180, 340, 45, 30);
    expect(nextInDirection([wide, restore, del], wide, 'down')).toBe(1);
  });
});

// A game's tabs, held at the top while its history scrolls under them. The
// bar's place in the page is a screen further up.
describe('a bar held at the top', () => {
  const held = { contains: (el) => el === tab || el === take, getBoundingClientRect: () => box(0, 40, 1000, 45), previousElementSibling: { getBoundingClientRect: () => box(0, -700, 1000, 1) } };
  const page = {};
  const control = (rect, bar = null) => ({ closest: (sel) => (sel === 'main' ? page : bar), getBoundingClientRect: () => ({ ...rect, width: rect.right - rect.left, height: rect.bottom - rect.top }) });
  const tab = control(box(20, 42, 80, 40), held);
  const take = control(box(785, 50, 120, 34), held); // nearer to a row than the row above it is
  const above = control(box(810, 52, 70, 30)); // the row under the bar
  const here = control(box(810, 104, 70, 30));
  const below = control(box(810, 156, 70, 30));
  const els = [tab, take, above, here, below];
  const go = (from, dir) => {
    const rects = rectsFor(els);
    return els[nextInDirection(rects, rects[els.indexOf(from)], dir)];
  };

  it('is not in the way going up the rows under it', () => {
    expect(go(here, 'up')).toBe(above);
    expect(go(here, 'down')).toBe(below);
  });
  it('is moved along, and left for the row under it now, however far across', () => {
    expect(go(tab, 'right')).toBe(take);
    expect(go(take, 'left')).toBe(tab);
    expect(els[underBar(els, take)]).toBe(here);
    expect(els[underBar(els, tab)]).toBe(here);
    expect(underBar(els, here)).toBe(-1);
  });
  it('is left for that row by the Down key itself', () => {
    let focused = null;
    const all = els.map((el) => ({ ...el, focus: () => (focused = el), closest: (sel) => (sel.startsWith('[hidden]') ? null : el.closest(sel)) }));
    // The bar is asked about the controls as the page hands them over.
    const contains = held.contains;
    held.contains = (el) => el === all[0] || el === all[1];
    const doc = { activeElement: all[1], querySelectorAll: () => [], body: { querySelectorAll: () => all } };
    expect(moveFocus('down', doc)).toBe(true);
    held.contains = contains;
    expect(focused).toBe(here);
  });
  it('is measured as it is where nothing is held', () => {
    const free = [above, here];
    expect(rectsFor(free)).toEqual([above.getBoundingClientRect(), here.getBoundingClientRect()]);
  });
});

describe('nextInRegion', () => {
  // The title bar's bell above the page, the sidebar to the left, two rows of
  // tiles in the page, and the status bar below.
  const bell = box(560, 0, 30, 30);
  const side = box(0, 100, 200, 30);
  const t1 = box(300, 100);
  const t2 = box(420, 100);
  const t3 = box(300, 200);
  const status = box(300, 400, 80, 20);
  const rects = [bell, side, t1, t2, t3, status];
  const regions = ['title', 'sidebar', 'main', 'main', 'main', 'status'];

  it('stays in the page while there is somewhere to go in it', () => {
    // Right along the row, and down to the next row, as before.
    expect(nextInRegion(rects, regions, 2, 'right')).toBe(3);
    expect(nextInRegion(rects, regions, 2, 'down')).toBe(4);
    // Up from the second row goes to the first, never to the title bar.
    expect(nextInRegion(rects, regions, 4, 'up')).toBe(2);
  });

  it('crosses into another part only at the edge of this one', () => {
    // Up from the top row: nothing above it in the page, so the title bar.
    expect(nextInRegion(rects, regions, 3, 'up')).toBe(0);
    // Left from the first tile: the sidebar.
    expect(nextInRegion(rects, regions, 2, 'left')).toBe(1);
    // Down from the last row: the status bar.
    expect(nextInRegion(rects, regions, 4, 'down')).toBe(5);
  });

  it('searches everything for a control in no part, such as a dialog', () => {
    const dlg = box(300, 300);
    expect(nextInRegion([...rects, dlg], [...regions, null], 6, 'up')).toBe(4);
  });

  it('goes to the next row when nothing is straight up or down', () => {
    // A row of four tiles, and a last row of two.
    const tiles = [0, 120, 240, 360].map((x) => box(x, 100));
    const last = [0, 120].map((x) => box(x, 200));
    const all = [...tiles, ...last];
    const main = all.map(() => 'main');
    expect(nextInDirection(all, tiles[3], 'down')).toBe(-1);
    expect(nextInRegion(all, main, 3, 'down')).toBe(5);
    // Not a tile in the row it is in, and none from the last row.
    expect(nextInRegion(all, main, 3, 'right')).toBe(-1);
    expect(nextInRegion(all, main, 5, 'down')).toBe(-1);
    // Before leaving the page for the status bar, which is straight below.
    const status = box(360, 400, 80, 20);
    expect(nextInRegion([...all, status], [...main, 'status'], 3, 'down')).toBe(5);
    // The nearest row, however far off to the side: a button on its own.
    const donate = box(0, 0, 80, 30);
    expect(nextInRegion([donate, box(900, 60, 90, 20)], [null, null], 1, 'up')).toBe(0);
    // Nothing of another part: a list beside it, in between.
    expect(nextInRegion([donate, box(900, 60, 90, 20), box(-200, 30, 90, 20)], [null, null, 'list'], 1, 'up')).toBe(0);
  });
});
