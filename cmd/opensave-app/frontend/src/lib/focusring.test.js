import { describe, expect, it } from 'vitest';
import { HOLDERS, ringBox, ringFor, RING_GAP, cornerOf, ringCut, scrollersOf, shownIn } from './focusring.js';

// A stand-in for an element: what it matches, as a set of selectors.
const el = ({ focusVisible = false, text = false, holder = false } = {}) => {
  const doc = { body: null };
  return {
    nodeType: 1,
    ownerDocument: doc,
    matches(sel) {
      if (sel === ':focus-visible') return focusVisible;
      if (sel.startsWith('input')) return text;
      if (sel === HOLDERS) return holder;
      return false;
    }
  };
};

describe('ringFor', () => {
  it('rings what the keyboard selected', () => {
    expect(ringFor(el({ focusVisible: true }))).toBe(true);
  });

  it('does not ring what a click focused', () => {
    expect(ringFor(el({ focusVisible: false }))).toBe(false);
  });

  it('rings anything the controller selected', () => {
    expect(ringFor(el({ focusVisible: false }), { padMoving: true })).toBe(true);
    expect(ringFor(el({ text: true }), { padMoving: true })).toBe(true);
  });

  it('leaves a text field the keyboard reached to its own border', () => {
    expect(ringFor(el({ focusVisible: true, text: true }))).toBe(false);
  });

  it('does not ring a dialog that holds the focus, however it got there', () => {
    expect(ringFor(el({ focusVisible: true, holder: true }))).toBe(false);
    expect(ringFor(el({ holder: true }), { padMoving: true })).toBe(false);
  });

  it('rings nothing when nothing is focused', () => {
    expect(ringFor(null)).toBe(false);
    const body = { nodeType: 1, matches: () => true };
    body.ownerDocument = { body };
    expect(ringFor(body, { padMoving: true })).toBe(false);
  });
});

describe('shownIn', () => {
  const rect = (left, top, width, height) => () => ({ left, top, width, height, right: left + width, bottom: top + height });
  const inBar = { closest: () => null };
  const bar = { getBoundingClientRect: rect(0, 40, 1000, 45), contains: (el) => el === inBar };
  const page = (held) => ({ getBoundingClientRect: rect(0, 40, 1000, 700), querySelector: () => held });

  it('ends under a bar held at the top', () => {
    expect(shownIn(page(bar), { closest: () => null })).toMatchObject({ top: 85, bottom: 740 });
  });
  it('is all of it for the bar itself, for a menu over it, and with no bar', () => {
    expect(shownIn(page(bar), inBar).top).toBe(40);
    expect(shownIn(page(bar), { closest: () => ({}) }).top).toBe(40);
    expect(shownIn(page(null), { closest: () => null }).top).toBe(40);
  });
});

describe('ringBox', () => {
  it('sits around the control by the gap', () => {
    expect(ringBox({ left: 10, top: 20, width: 100, height: 40 })).toEqual({
      x: 10 - RING_GAP,
      y: 20 - RING_GAP,
      width: 100 + RING_GAP * 2,
      height: 40 + RING_GAP * 2
    });
  });
});

describe('cornerOf', () => {
  it('reads a round control as round, whatever its size', () => {
    expect(cornerOf('9px')).toBe(9);
    expect(cornerOf('50%', { offsetWidth: 192, offsetHeight: 192 })).toBe(96);
    expect(cornerOf('50%', { offsetWidth: 28, offsetHeight: 28 })).toBe(14);
    expect(cornerOf('', {})).toBe(0);
  });
});

describe('scrollersOf', () => {
  // Elements by name, innermost first, each with the style that matters here.
  const chain = (...styles) => {
    const els = styles.map(([name, style = {}]) => ({ name, style: { position: 'static', overflowX: 'visible', overflowY: 'visible', ...style } }));
    els.forEach((e, i) => (e.parentElement = els[i + 1] ?? null));
    return els[0];
  };
  const win = { getComputedStyle: (e) => e.style };
  const names = (el) => scrollersOf(el, win).map((e) => e.name);
  const page = ['main', { overflowY: 'auto' }];

  it('finds the page and a list in it, not a card that only clips', () => {
    expect(names(chain(['button'], ['list', { overflowX: 'scroll' }], ['card', { overflowX: 'hidden', overflowY: 'hidden' }], page, ['body']))).toEqual(['list', 'main']);
  });

  it('leaves out what a pop-up is not placed in', () => {
    expect(names(chain(['item'], ['menu', { position: 'fixed' }], page))).toEqual([]);
    expect(names(chain(['item', { position: 'absolute' }], page, ['app', { position: 'relative' }]))).toEqual([]);
    expect(names(chain(['item', { position: 'absolute' }], ['row', { position: 'relative' }], page))).toEqual(['main']);
  });
});

describe('ringCut', () => {
  const box = (left, top, right, bottom) => ({ left, top, right, bottom });
  const page = box(200, 40, 1280, 760);

  it('leaves the ring whole on a control in sight, at the very edge too', () => {
    expect(ringCut(box(300, 100, 400, 140), [page])).toEqual([0, 0, 0, 0]);
    expect(ringCut(box(200, 40, 300, 80), [page])).toEqual([0, 0, 0, 0]);
    expect(ringCut(box(300, 100, 400, 140), [])).toEqual([0, 0, 0, 0]);
  });

  it('cuts it where the page ends', () => {
    expect(ringCut(box(300, 740, 400, 780), [page])).toEqual([0, 0, 20, 0]);
    expect(ringCut(box(300, 30, 400, 70), [page])).toEqual([10, 0, 0, 0]);
    // In a list that scrolls sideways, in a page that scrolls down.
    expect(ringCut(box(560, 740, 660, 780), [box(300, 700, 600, 800), page])).toEqual([0, 60, 20, 0]);
  });

  it('draws none for a control scrolled out of sight', () => {
    expect(ringCut(box(300, 770, 400, 800), [page])).toBe(null);
    expect(ringCut(box(300, 0, 400, 40), [page])).toBe(null);
    expect(ringCut(box(610, 710, 700, 740), [box(300, 700, 600, 800), page])).toBe(null);
  });
});
