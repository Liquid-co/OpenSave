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
    expect(pageStep('home', 1)).toBe('devices');
    expect(pageStep('home', -1)).toBe('changelog');
    expect(pageStep('changelog', 1)).toBe('home');
    // From a page not in the sidebar (a game's), as if from Home.
    expect(pageStep('game', 1)).toBe('devices');
  });
});

// A pad, a window and a page with one button selected, a frame at a time.
// It counts every read of the pad and every pad listener, to show when the
// Gamepad API is left alone.
function rig({ focused = true, mayUsePad = () => true } = {}) {
  const A = 0;
  const RB = 5;
  const state = { focused, hidden: false, clicks: 0, pages: 0, now: 0, reads: 0 };
  const pad = { connected: true, axes: [0, 0], buttons: Array.from({ length: 16 }, () => ({ pressed: false })) };
  let next = null;
  const listeners = { win: {}, doc: {} };
  const on = (where) => (type, fn) => ((listeners[where][type] ??= new Set()).add(fn));
  const off = (where) => (type, fn) => listeners[where][type]?.delete(fn);
  const emit = (where, type) => [...(listeners[where][type] ?? [])].forEach((fn) => fn({ type }));
  const win = {
    navigator: { getGamepads: () => (state.reads++, [pad]) },
    addEventListener: on('win'),
    removeEventListener: off('win'),
    requestAnimationFrame: (fn) => ((next = fn), 1),
    cancelAnimationFrame: () => (next = null)
  };
  const doc = {
    documentElement: { dataset: {} },
    body: {},
    activeElement: { click: () => state.clicks++ },
    hasFocus: () => state.focused,
    get visibilityState() {
      return state.hidden ? 'hidden' : 'visible';
    },
    addEventListener: on('doc'),
    removeEventListener: off('doc'),
    querySelector: () => null
  };
  const stop = startController({ isOn: () => true, mayUsePad, actions: { page: () => state.pages++ }, win, doc });
  const frame = () => next?.((state.now += 16));
  const set = (b, down) => {
    pad.buttons[b].pressed = down;
    frame();
  };
  const focus = (yes) => {
    state.focused = yes;
    emit('win', yes ? 'focus' : 'blur');
  };
  const padListeners = () => listeners.win.gamepadconnected?.size ?? 0;
  return { state, stop, set, frame, focus, padListeners, A, RB };
}

describe('startController', () => {
  beforeEach(() => padUsed.set(false));

  it('presses what is selected while OpenSave is in front', () => {
    const r = rig();
    r.frame(); // the first frame only notes what is already down
    r.set(r.A, true);
    r.set(r.A, false);
    r.set(r.RB, true);
    expect(r.state.clicks).toBe(1);
    expect(r.state.pages).toBe(1);
    expect(get(padUsed)).toBe(true);
    r.stop();
  });

  it('leaves the controller alone while started in the background (GitHub #191)', () => {
    const r = rig({ focused: false });
    for (let i = 0; i < 20; i++) {
      r.set(r.A, true);
      r.set(r.A, false);
    }
    expect(r.state.reads).toBe(0);
    expect(r.padListeners()).toBe(0);
    expect(r.state.clicks).toBe(0);
    expect(get(padUsed)).toBe(false);
    r.stop();
  });

  it('stops reading the controller when another window comes to the front, and starts again after', () => {
    const r = rig();
    r.frame();
    expect(r.state.reads).toBeGreaterThan(0);
    r.focus(false);
    const before = r.state.reads;
    for (let i = 0; i < 20; i++) {
      r.set(r.A, true);
      r.set(r.A, false);
    }
    expect(r.state.reads).toBe(before);
    expect(r.padListeners()).toBe(0);
    expect(r.state.clicks).toBe(0);
    r.focus(true);
    r.frame();
    r.set(r.A, true);
    expect(r.state.clicks).toBe(1);
    r.stop();
  });

  it('never reads the controller when the mode is Off', () => {
    let allowed = false;
    const r = rig({ mayUsePad: () => allowed });
    r.set(r.A, true);
    expect(r.state.reads).toBe(0);
    expect(r.padListeners()).toBe(0);
    allowed = true;
    r.stop.refresh();
    r.set(r.A, false);
    expect(r.state.reads).toBeGreaterThan(0);
    r.stop();
  });

  it('does not take a button still held on coming back for a new press', () => {
    const r = rig({ focused: false });
    r.set(r.A, true);
    r.focus(true);
    r.frame();
    expect(r.state.clicks).toBe(0);
    r.set(r.A, false);
    r.set(r.A, true);
    expect(r.state.clicks).toBe(1);
    r.stop();
  });

  it('lets go of the controller when stopped', () => {
    const r = rig();
    r.frame();
    r.stop();
    const before = r.state.reads;
    r.frame();
    expect(r.state.reads).toBe(before);
    expect(r.padListeners()).toBe(0);
  });
});
