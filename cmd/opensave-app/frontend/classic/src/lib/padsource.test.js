import { beforeEach, describe, expect, it } from 'vitest';
import { appPads, padSource } from './padsource.js';
import { padUsed, startController } from './controller.js';

const settled = () => new Promise((resolve) => setTimeout(resolve));

// A window whose browser engine notes being asked for controllers in any way.
function page({ pad = null } = {}) {
  const engine = { asked: 0, listeners: new Set() };
  const others = {};
  const on = (type, fn) => (/^gamepad/.test(type) ? (engine.asked++, engine.listeners.add(fn)) : (others[type] ??= new Set()).add(fn));
  const off = (type, fn) => (/^gamepad/.test(type) ? (engine.asked++, engine.listeners.delete(fn)) : others[type]?.delete(fn));
  const state = { focused: true, clicks: 0, pages: 0 };
  let next = null;
  const win = {
    navigator: { getGamepads: () => (engine.asked++, [pad]) },
    addEventListener: on,
    removeEventListener: off,
    requestAnimationFrame: (fn) => ((next = fn), 1),
    cancelAnimationFrame: () => (next = null)
  };
  const doc = {
    documentElement: { dataset: {} },
    body: {},
    activeElement: { click: () => state.clicks++ },
    hasFocus: () => state.focused,
    visibilityState: 'visible',
    addEventListener: on,
    removeEventListener: off,
    querySelector: () => null
  };
  let now = 0;
  const frames = (n = 1) => {
    for (let i = 0; i < n; i++) {
      const run = next;
      next = null;
      run?.((now += 16));
    }
  };
  const fire = (type) => [...(others[type] ?? [])].forEach((fn) => fn());
  const blur = () => ((state.focused = false), fire('blur'));
  const focus = () => ((state.focused = true), fire('focus'));
  return { win, doc, engine, state, frames, blur, focus };
}

// The app: what it was told, in the order it heard it, and what it says.
function theApp({ reads = true } = {}) {
  const told = [];
  let hear;
  const app = { watch: async (on) => (told.push(on), reads), hear: (fn) => (hear = fn) };
  const says = (from, ...down) => hear({ from, buttons: down.reduce((bits, b) => bits | (1 << b), 0), axes: [0, 0, 0, 0] });
  return { app, told, says };
}

const A = 0;
const RB = 5;

function start(p, app) {
  return startController({
    isOn: () => true,
    actions: { page: () => p.state.pages++ },
    win: p.win,
    doc: p.doc,
    pads: padSource(app, p.win)
  });
}

describe('controllers read by the app', () => {
  beforeEach(() => padUsed.set(false));

  it('works OpenSave as one read by the browser does', async () => {
    const p = page();
    const { app, says } = theApp();
    start(p, app);
    says('app');
    p.frames();
    says('app', A);
    p.frames();
    says('app');
    p.frames();
    says('app', RB);
    p.frames(3);
    expect(p.state.clicks).toBe(1);
    expect(p.state.pages).toBe(1);
  });

  // GitHub #191: asked once, the engine holds on to the controllers until
  // OpenSave quits.
  it('never asks the browser engine, whatever comes and goes', async () => {
    const p = page();
    const { app, says } = theApp();
    const stop = start(p, app);
    await settled();
    says('none');
    p.frames(3);
    says('app', A);
    p.frames(3);
    p.blur();
    p.focus();
    await settled();
    says('app');
    p.frames(3);
    says('none');
    p.frames(3);
    stop.wake();
    stop();
    await settled();
    expect(p.engine.asked).toBe(0);
  });

  it('takes what is down on coming to the front for held, not pressed', () => {
    const p = page();
    const { app, says } = theApp();
    start(p, app);
    says('app', A);
    p.frames(3);
    expect(p.state.clicks).toBe(0);
    p.blur();
    p.focus();
    says('app', A);
    p.frames(3);
    expect(p.state.clicks).toBe(0);
    says('app');
    p.frames();
    says('app', A);
    p.frames();
    expect(p.state.clicks).toBe(1);
  });

  it('takes a button on one that arrives later for pressed', () => {
    const p = page();
    const { app, says } = theApp();
    start(p, app);
    says('none');
    p.frames(3);
    says('app', A);
    p.frames(3);
    expect(p.state.clicks).toBe(1);
  });

  it('leaves nothing pressed when it goes', () => {
    const p = page();
    const { app, says } = theApp();
    start(p, app);
    says('app');
    p.frames();
    says('app', A);
    p.frames();
    says('none');
    p.frames(3);
    says('app', A);
    p.frames(3);
    expect(p.state.clicks).toBe(2);
  });

  it('hears nothing once OpenSave is not in front', async () => {
    const p = page();
    const { app, told, says } = theApp();
    start(p, app);
    says('app');
    p.frames();
    p.blur();
    says('app', A);
    p.frames(3);
    await settled();
    expect(p.state.clicks).toBe(0);
    expect(told).toEqual([true, false]);
    // That last report, sent before the app heard to stop, is not taken for
    // how things are on coming back.
    p.focus();
    says('app', A);
    p.frames(3);
    expect(p.state.clicks).toBe(0);
    says('app');
    p.frames();
    says('app', A);
    p.frames();
    expect(p.state.clicks).toBe(1);
  });

  it('tells the app to stop from the start when OpenSave is not in front', async () => {
    // The page before this one, loaded again, may have left it reading.
    const p = page();
    p.state.focused = false;
    const { app, told } = theApp();
    start(p, app);
    await settled();
    expect(told).toEqual([false]);
    p.blur();
    await settled();
    expect(told).toEqual([false]);
  });

  it('tells the app one thing at a time, and the latest last', async () => {
    const told = [];
    const answer = [];
    let hear;
    const pads = appPads(
      { watch: (on) => (told.push(on), new Promise((resolve) => answer.push(() => resolve(true)))), hear: (fn) => (hear = fn) },
      { start() {}, stop() {}, read: () => [] }
    );
    pads.start(() => {});
    pads.stop();
    pads.start(() => {});
    pads.stop();
    expect(told).toEqual([true]);
    answer.shift()();
    await settled();
    expect(told).toEqual([true, false]);
    answer.shift()();
    await settled();
    // Stopped and started again while it is being told to read: told once
    // more, and so it says again how things are. A controller that is there
    // and lies still would be missed otherwise.
    let there = 0;
    pads.start(() => there++);
    pads.stop();
    pads.start(() => there++);
    answer.shift()();
    await settled();
    expect(told).toEqual([true, false, true, true]);
    hear({ from: 'app', buttons: 0, axes: [0, 0, 0, 0] });
    expect(there).toBe(1);
    answer.shift()();
    await settled();
    expect(told).toEqual([true, false, true, true]);
  });
});

describe('controllers the app does not read', () => {
  const pad = { connected: true, axes: [0, 0, 0, 0], buttons: Array.from({ length: 16 }, () => ({ pressed: false })) };
  beforeEach(() => {
    padUsed.set(false);
    pad.buttons.forEach((b) => (b.pressed = false));
  });

  for (const [where, app] of [
    ['on Linux and macOS', () => theApp({ reads: false }).app],
    ['in a browser', () => null],
    ['when the app cannot be asked', () => ({ watch: () => Promise.reject(new Error('gone')), hear() {} })]
  ]) {
    it(`come from the browser ${where}`, async () => {
      const p = page({ pad });
      const stop = start(p, app());
      await settled();
      p.frames();
      pad.buttons[A].pressed = true;
      p.frames();
      expect(p.state.clicks).toBe(1);
      p.blur();
      expect(p.engine.listeners.size).toBe(0);
      p.focus();
      p.frames();
      pad.buttons[A].pressed = false;
      p.frames();
      pad.buttons[A].pressed = true;
      p.frames();
      expect(p.state.clicks).toBe(2);
      stop();
      expect(p.engine.listeners.size).toBe(0);
    });
  }

  it('come from the browser when the app says so, until it has one itself', async () => {
    const p = page({ pad });
    const { app, says } = theApp();
    start(p, app);
    await settled();
    expect(p.engine.asked).toBe(0);
    says('browser');
    p.frames();
    pad.buttons[RB].pressed = true;
    p.frames();
    expect(p.state.pages).toBe(1);
    says('app');
    expect(p.engine.listeners.size).toBe(0);
    const asked = p.engine.asked;
    p.frames(3);
    says('app', A);
    p.frames(3);
    expect(p.state.clicks).toBe(1);
    expect(p.engine.asked).toBe(asked);
  });
});
