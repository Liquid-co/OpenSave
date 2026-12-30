import { get } from 'svelte/store';
import { beforeEach, describe, expect, it } from 'vitest';
import { backOut, controllerOn, padUsed, pageStep, startController } from './controller.js';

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

// B, the mouse's back button and Alt+←.
describe('backOut', () => {
  globalThis.KeyboardEvent ??= class extends Event {
    constructor(type, init) {
      super(type, init);
      this.key = init.key;
    }
  };
  const press = ({ open = false, tag = 'BUTTON', takes = false, typing = false } = {}) => {
    const did = [];
    const on = new EventTarget();
    on.tagName = tag;
    on.addEventListener('keydown', (e) => (did.push(e.key), takes && e.preventDefault()));
    backOut(() => did.push('back'), { doc: { activeElement: on, querySelector: () => (open ? {} : null) }, typing });
    return did;
  };

  it('goes back a page when nothing is open', () => {
    expect(press()).toEqual(['back']);
    expect(press({ typing: true })).toEqual(['Escape', 'back']);
  });
  it('closes what is open, and only that', () => {
    expect(press({ open: true })).toEqual(['Escape']);
    expect(press({ open: true, typing: true })).toEqual(['Escape']);
  });
  it('from a controller, only leaves a text field, or what Escape means there', () => {
    expect(press({ tag: 'INPUT', typing: true })).toEqual(['Escape']);
    expect(press({ takes: true, typing: true })).toEqual(['Escape']);
  });
});

// A pad, a window and a page with one button selected, a frame at a time.
// The window delivers focus, blur and visibility changes as a browser does.
function rig({ wantsPad = () => true } = {}) {
  const A = 0;
  const RB = 5;
  const LT = 6;
  const state = { present: true, adds: 0, removals: 0, focused: true, clicks: 0, pages: 0, steps: 0, scrolls: 0, now: 0, reads: 0 };
  const pad = { connected: true, axes: [0, 0, 0, 0], buttons: Array.from({ length: 16 }, () => ({ pressed: false })) };
  const listeners = {};
  const add = (type, fn) => (type === 'gamepadconnected' && state.adds++, (listeners[type] ??= new Set()).add(fn));
  const remove = (type, fn) => (type === 'gamepadconnected' && state.removals++, listeners[type]?.delete(fn));
  const fire = (type) => [...(listeners[type] ?? [])].forEach((fn) => fn());
  let next = null;
  const win = {
    navigator: { getGamepads: () => (state.reads++, [state.present ? pad : null]) },
    addEventListener: add,
    removeEventListener: remove,
    requestAnimationFrame: (fn) => ((next = fn), 1),
    cancelAnimationFrame: () => (next = null)
  };
  const doc = {
    documentElement: { dataset: {} },
    body: {},
    activeElement: { click: () => state.clicks++ },
    hasFocus: () => state.focused,
    visibilityState: 'visible',
    addEventListener: add,
    removeEventListener: remove,
    querySelector: () => null
  };
  const ctl = startController({
    isOn: () => true,
    wantsPad,
    actions: { page: () => state.pages++, trigger: () => state.steps++, scroll: () => state.scrolls++ },
    win,
    doc
  });
  const frame = () => {
    const run = next;
    next = null;
    run?.((state.now += 16));
  };
  frame(); // the first frame only notes what is down
  const set = (b, down) => {
    pad.buttons[b].pressed = down;
    frame();
  };
  const stickRight = (y) => {
    pad.axes[3] = y;
    frame();
  };
  const blur = () => ((state.focused = false), fire('blur'));
  const focus = () => ((state.focused = true), fire('focus'));
  const hide = () => ((doc.visibilityState = 'hidden'), fire('visibilitychange'));
  const listeningForPads = () => !!listeners.gamepadconnected?.size;
  // The pad goes away, and comes back with these buttons down.
  const unplug = () => {
    state.present = false;
    pad.buttons.forEach((b) => (b.pressed = false));
  };
  const plugIn = (down = []) => {
    state.present = true;
    down.forEach((b) => (pad.buttons[b].pressed = true));
    fire('gamepadconnected');
    frame();
  };
  return { state, stop: ctl, ctl, unplug, plugIn, set, stickRight, frame, blur, focus, hide, listeningForPads, A, RB, LT };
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
    r.blur();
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
    r.stickRight(0);
    r.blur();
    r.set(r.LT, true);
    r.set(r.LT, false);
    r.stickRight(1);
    expect(r.state.steps).toBe(1);
    expect(r.state.scrolls).toBe(1);
    r.stop();
  });

  it('does not take a button still held on coming back for a new press', () => {
    const r = rig();
    r.blur();
    r.set(r.A, true);
    r.focus();
    r.frame();
    expect(r.state.clicks).toBe(0);
    r.set(r.A, false);
    r.set(r.A, true);
    expect(r.state.clicks).toBe(1);
    r.stop();
  });

  // GitHub #191: read in the background, the pad kept the Windows gamepad
  // stack busy, and an Xbox controller on the Xbox Wireless Adapter powered
  // itself off a moment after every reconnection.
  it('stops reading the pad, and listening for one, while another window is in front', () => {
    const r = rig();
    expect(r.listeningForPads()).toBe(true);
    r.blur();
    const reads = r.state.reads;
    for (let i = 0; i < 50; i++) r.frame();
    expect(r.state.reads).toBe(reads);
    expect(r.listeningForPads()).toBe(false);
    r.focus();
    r.frame();
    expect(r.listeningForPads()).toBe(true);
    expect(r.state.reads).toBeGreaterThan(reads);
    r.stop();
    expect(r.listeningForPads()).toBe(false);
  });

  it('stops while the window is hidden', () => {
    const r = rig();
    r.hide();
    const reads = r.state.reads;
    for (let i = 0; i < 10; i++) r.frame();
    expect(r.state.reads).toBe(reads);
    expect(r.listeningForPads()).toBe(false);
    r.stop();
  });

  it('reads no pad at all with controller navigation off, until it is turned on', () => {
    let mode = 'off';
    const r = rig({ wantsPad: () => mode !== 'off' });
    for (let i = 0; i < 10; i++) r.frame();
    expect(r.state.reads).toBe(0);
    expect(r.listeningForPads()).toBe(false);
    mode = 'auto';
    r.ctl.wake();
    r.frame();
    expect(r.listeningForPads()).toBe(true);
    expect(r.state.reads).toBeGreaterThan(0);
    r.stop();
  });
  // The pad going away while OpenSave was in the background, and coming back
  // through gamepadconnected: a button remembered as held from before would
  // swallow the first press after it.
  it('forgets what was held when it stops, so the pad coming back is pressed afresh', () => {
    const r = rig();
    r.set(r.A, true);
    expect(r.state.clicks).toBe(1);
    r.blur();
    r.unplug();
    r.focus();
    r.plugIn([r.A]);
    expect(r.state.clicks).toBe(2);
    r.stop();
  });

  // The browser engine goes on reading a pad for a page that has read one, and
  // starts again when the page is shown, until the page's last gamepad
  // listener is removed: so on stopping with none to remove, one is.
  it('tells the engine to stop reading the pad, even with no listener left to remove', () => {
    const r = rig();
    r.blur();
    const removed = r.state.removals;
    r.hide();
    expect(r.state.removals).toBeGreaterThan(removed);
    expect(r.listeningForPads()).toBe(false);
    r.stop();
  });

  it('touches no gamepad listener at all with controller navigation off from the start', () => {
    const r = rig({ wantsPad: () => false });
    r.hide();
    r.focus();
    expect(r.state.adds).toBe(0);
    expect(r.state.reads).toBe(0);
    r.stop();
  });
});
