import { get } from 'svelte/store';
import { beforeEach, describe, expect, it } from 'vitest';
import { controllerOn, padUsed, pageStep, startController } from './controller.js';

describe('controllerOn', () => {
  it('is on when set, off when set, and otherwise on by itself where it is wanted', () => {
    expect(controllerOn('on')).toBe(true);
    expect(controllerOn('off', { deviceType: 'deck', used: true })).toBe(false);
    expect(controllerOn('auto')).toBe(false);
    expect(controllerOn('auto', { used: true })).toBe(true);
    expect(controllerOn('auto', { deviceType: 'deck' })).toBe(true);
    expect(controllerOn('auto', { deviceType: 'handheld' })).toBe(true);
    expect(controllerOn('auto', { deviceType: 'desktop' })).toBe(false);
  });
});

describe('pageStep', () => {
  it('goes round the sidebar either way', () => {
    expect(pageStep('home', 1)).toBe('activity');
    expect(pageStep('home', -1)).toBe('changelog');
    expect(pageStep('changelog', 1)).toBe('home');
    // From a page not in the sidebar (a game's), as if from Home.
    expect(pageStep('game', 1)).toBe('activity');
  });
});

// A pad, a window and a page with one button selected, a frame at a time.
function rig() {
  const A = 0;
  const RB = 5;
  const LT = 6;
  const state = { focused: true, clicks: 0, pages: 0, steps: 0, scrolls: 0, now: 0 };
  const pad = { connected: true, axes: [0, 0, 0, 0], buttons: Array.from({ length: 16 }, () => ({ pressed: false })) };
  let next = null;
  const win = {
    navigator: { getGamepads: () => [pad] },
    addEventListener() {},
    removeEventListener() {},
    requestAnimationFrame: (fn) => ((next = fn), 1),
    cancelAnimationFrame() {}
  };
  const doc = {
    documentElement: { dataset: {} },
    body: {},
    activeElement: { click: () => state.clicks++ },
    hasFocus: () => state.focused,
    addEventListener() {},
    removeEventListener() {},
    querySelector: () => null
  };
  const stop = startController({ isOn: () => true, actions: { page: () => state.pages++, trigger: () => state.steps++, scroll: () => state.scrolls++ }, win, doc });
  const frame = () => next((state.now += 16));
  const set = (b, down) => {
    pad.buttons[b].pressed = down;
    frame();
  };
  const stickRight = (y) => {
    pad.axes[3] = y;
    frame();
  };
  return { state, stop, set, stickRight, frame, A, RB, LT };
}

describe('startController', () => {
  beforeEach(() => padUsed.set(false));

  it('presses what is selected while OpenSave is in front', () => {
    const r = rig();
    r.set(r.A, true);
    r.set(r.A, false);
    r.set(r.RB, true);
    expect(r.state.clicks).toBe(1);
    expect(r.state.pages).toBe(1);
    expect(get(padUsed)).toBe(true);
    r.stop();
  });

  it('does nothing with a game in front', () => {
    const r = rig();
    r.state.focused = false;
    for (let i = 0; i < 20; i++) {
      r.set(r.A, true);
      r.set(r.A, false);
      r.set(r.RB, true);
      r.set(r.RB, false);
    }
    expect(r.state.clicks).toBe(0);
    expect(r.state.pages).toBe(0);
    // Nor does playing a game turn controller navigation on.
    expect(get(padUsed)).toBe(false);
    r.stop();
  });

  // What the Steam Deck layout adds: the triggers step through a page's
  // sections, and the right stick scrolls it.
  it('leaves the triggers and the right stick to the game in front, too', () => {
    const r = rig();
    r.set(r.LT, true);
    r.set(r.LT, false);
    r.stickRight(1);
    expect(r.state.steps).toBe(1);
    expect(r.state.scrolls).toBe(1);
    r.state.focused = false;
    r.set(r.LT, true);
    r.set(r.LT, false);
    r.stickRight(1);
    expect(r.state.steps).toBe(1);
    expect(r.state.scrolls).toBe(1);
    r.stop();
  });

  it('does not take a button still held on coming back for a new press', () => {
    const r = rig();
    r.state.focused = false;
    r.set(r.A, true);
    r.state.focused = true;
    r.frame();
    expect(r.state.clicks).toBe(0);
    r.set(r.A, false);
    r.set(r.A, true);
    expect(r.state.clicks).toBe(1);
    r.stop();
  });
});
