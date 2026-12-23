import { describe, expect, it } from 'vitest';
import { pressElsewhere } from './elsewhere.js';

// Enough of a page: elements in elements, and a window whose presses reach
// the listeners that take them on the way down.
function page() {
  const listeners = new Set();
  const win = {
    addEventListener: (type, fn, capture) => type === 'pointerdown' && capture === true && listeners.add(fn),
    removeEventListener: (type, fn, capture) => type === 'pointerdown' && capture === true && listeners.delete(fn)
  };
  const el = (parentElement = null) => ({
    parentElement,
    ownerDocument: { defaultView: win },
    contains(other) {
      for (let n = other; n; n = n.parentElement) if (n === this) return true;
      return false;
    }
  });
  const body = el();
  const wrap = el(body);
  const button = el(wrap);
  const menu = el(wrap);
  return { el, body, button, menu, item: el(menu), press: (target) => [...listeners].forEach((fn) => fn({ target })) };
}

describe('a press elsewhere', () => {
  it('closes what is open, and one on it does not', () => {
    const p = page();
    let closed = 0;
    pressElsewhere(p.menu, () => closed++);
    p.press(p.item);
    p.press(p.menu);
    expect(closed).toBe(0);
    p.press(p.el(p.body));
    expect(closed).toBe(1);
    p.press(p.body);
    expect(closed).toBe(2);
  });

  it('is not one on the control it opened from', () => {
    const p = page();
    let closed = 0;
    pressElsewhere(p.menu, () => closed++);
    p.press(p.button);
    p.press(p.el(p.button));
    expect(closed).toBe(0);
  });

  it('knows a control that is somewhere else on the page', () => {
    // Transfers: its panel is over the page, its button in the bar below.
    const p = page();
    const panel = p.el(p.body);
    let closed = 0;
    pressElsewhere(panel, { close: () => closed++, control: p.button });
    p.press(p.el(p.button));
    p.press(p.el(panel));
    expect(closed).toBe(0);
    p.press(p.menu);
    expect(closed).toBe(1);
  });

  it('is nothing to it once it is closed', () => {
    const p = page();
    let closed = 0;
    pressElsewhere(p.menu, () => closed++).destroy();
    p.press(p.body);
    expect(closed).toBe(0);
  });
});
