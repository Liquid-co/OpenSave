// Using OpenSave from a controller — on a Steam Deck or a handheld, or a pad
// plugged into a PC — and from the arrow keys the same way.
//
// Two ways in, one behaviour. The Gamepad API reads a controller directly;
// and on a Steam Deck in desktop mode Steam Input already turns the D-pad into
// arrow keys and A and B into Enter and Escape, so the arrow keys have to do
// the same thing. Either way focus moves to the nearest control in the
// direction pressed (lib/spatial.js), A presses it, B backs out.
//
// Off for a mouse-and-keyboard desktop, where the arrow keys scroll: it turns
// itself on the first time a controller is used, on a device set up as a
// Steam Deck or a handheld, or when Settings says so.
import { get, writable } from 'svelte/store';
import { LAYERS, moveFocus } from './spatial.js';
import { isTyping, PAGES } from './shortcuts.js';
import { browserPads } from './padsource.js';

export const CONTROLLER_MODES = { auto: 'Automatic', on: 'On', off: 'Off' };

/** Whether a controller has been used since the app opened. */
export const padUsed = writable(false);

/** Whether controller navigation is on, for this mode and device. */
export function controllerOn(mode, { deviceType = 'desktop', used = false } = {}) {
  if (mode === 'on') return true;
  if (mode === 'off') return false;
  return used || deviceType === 'deck' || deviceType === 'handheld';
}

// Standard gamepad mapping.
const PAD = { a: 0, b: 1, x: 2, y: 3, lb: 4, rb: 5, back: 8, start: 9, up: 12, down: 13, left: 14, right: 15 };
const REPEAT_FIRST = 380;
const REPEAT_EVERY = 110;
const STICK = 0.6;

/**
 * Starts listening. `isOn()` says whether navigation is on right now;
 * `wantsPad()` whether a controller can do anything here at all (not when
 * controller navigation is set to Off); `actions` carries what the buttons do
 * that is not moving focus: {back, menu, palette, page(delta)}. Returns a
 * function that stops it, whose `wake()` checks again whether to read the pad
 * (call it when `wantsPad()` may have changed).
 */
export function startController({ isOn, wantsPad = () => true, actions, win = globalThis.window, doc = globalThis.document, pads = browserPads(win) }) {
  if (!win) return Object.assign(() => {}, { wake() {} });

  // What is moving focus: the pad or the arrow keys, or a pointer. The focus
  // ring shows for the first only (app.css).
  const input = (how) => {
    if (doc.documentElement.dataset.input !== how) doc.documentElement.dataset.input = how;
  };
  const onPointer = () => input('pointer');
  win.addEventListener('pointerdown', onPointer, true);

  function onKey(e) {
    if (!isOn() || e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey) return;
    const dir = { ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right' }[e.key];
    if (!dir || isTyping(e.target)) return;
    input('pad');
    if (regain() || moveFocus(dir, doc)) e.preventDefault();
  }
  win.addEventListener('keydown', onKey);

  // The last control in focus in the page itself. A dialog or menu that
  // closes can leave nothing in focus; the next press puts focus back there,
  // where it was, rather than starting again at the top of the page.
  let last = null;
  const onFocusIn = (e) => {
    if (!e.target?.closest?.(LAYERS)) last = e.target;
  };
  doc.addEventListener('focusin', onFocusIn);
  function regain() {
    const active = doc.activeElement;
    if (active && active !== doc.body) return false;
    if (!last?.isConnected || doc.querySelector(LAYERS)) return false;
    last.focus();
    last.scrollIntoView?.({ block: 'nearest' });
    return true;
  }

  // The pad is polled while one is connected: `pads` tells of one arriving,
  // not of what is pressed on it.
  //
  // And only while OpenSave is the window in use, and a controller can do
  // something in it. Presses are reported with another window in front too, so
  // a game played beside or over OpenSave drove it as well; and an Xbox
  // controller on the Xbox Wireless Adapter powered itself off a moment after
  // every reconnection while OpenSave read it in the background (GitHub #191,
  // see padsource.js). So with OpenSave not in front, or controller navigation
  // off, the polling stops and so does waiting for a pad to arrive; both start
  // again when OpenSave comes back.
  let frame = 0;
  // The first frame after coming back: what is down then was pressed
  // elsewhere, and is taken as held, not as a new press.
  let resumed = false;
  const held = new Map(); // button -> {since, last}
  const wanted = () => doc.hasFocus() && doc.visibilityState !== 'hidden' && wantsPad();
  function pressed(pad, b) {
    return !!pad.buttons[b]?.pressed;
  }
  function stickDir(pad) {
    const [x = 0, y = 0] = pad.axes;
    if (Math.abs(x) < STICK && Math.abs(y) < STICK) return null;
    return Math.abs(x) > Math.abs(y) ? (x > 0 ? 'right' : 'left') : y > 0 ? 'down' : 'up';
  }
  function fire(button, now, repeat, act) {
    const h = held.get(button);
    if (!h) {
      held.set(button, { since: now, last: now });
      act();
    } else if (repeat && now - h.since > REPEAT_FIRST && now - h.last > REPEAT_EVERY) {
      h.last = now;
      act();
    }
  }
  function poll(now) {
    frame = 0;
    if (!wanted()) return sleep();
    frame = win.requestAnimationFrame(poll);
    const pad = pads.read().find((p) => p && p.connected);
    if (!pad) return held.clear();
    const down = new Set();
    const stick = stickDir(pad);
    for (const dir of ['up', 'down', 'left', 'right']) {
      if (pressed(pad, PAD[dir]) || stick === dir) down.add(dir);
    }
    for (const name of ['a', 'b', 'x', 'y', 'lb', 'rb', 'start', 'back']) {
      if (pressed(pad, PAD[name])) down.add(name);
    }
    // Back in front: what is down was pressed while another window was in
    // use — every A pressed in a game would otherwise press whatever was
    // selected here. It is remembered as held, so a button still down on
    // coming back is not taken for a new press.
    if (resumed) {
      resumed = false;
      held.clear();
      for (const name of down) held.set(name, { since: now, last: now });
      return;
    }
    if (down.size && !get(padUsed)) padUsed.set(true);
    if (down.size && isOn()) input('pad');
    for (const name of down) {
      if (!isOn()) continue;
      switch (name) {
        case 'up':
        case 'down':
        case 'left':
        case 'right':
          fire(name, now, true, () => regain() || moveFocus(name, doc));
          break;
        case 'a':
          fire(name, now, false, () => {
            if (regain()) return;
            const el = doc.activeElement;
            if (el && el !== doc.body) el.click();
          });
          break;
        case 'b':
          fire(name, now, false, () => {
            const target = doc.activeElement ?? doc.body;
            // Asked before Escape goes out: by the time it has, whatever was
            // open is closed, and B would close it and go back a page too.
            const open = !!doc.querySelector(LAYERS) || isTyping(target);
            const esc = new KeyboardEvent('keydown', { key: 'Escape', code: 'Escape', bubbles: true, cancelable: true });
            target.dispatchEvent(esc);
            // Nothing open to close: go back to where you came from.
            if (!open && !esc.defaultPrevented) actions.back?.();
          });
          break;
        case 'x':
          fire(name, now, false, () => actions.menu?.(doc.activeElement));
          break;
        case 'y':
        case 'start':
          fire(name, now, false, () => actions.palette?.());
          break;
        case 'lb':
          fire(name, now, false, () => actions.page?.(-1));
          break;
        case 'rb':
          fire(name, now, false, () => actions.page?.(1));
          break;
      }
    }
    for (const b of [...held.keys()]) if (!down.has(b)) held.delete(b);
  }
  const arrived = (already) => {
    if (frame || !wanted()) return;
    resumed = already;
    frame = win.requestAnimationFrame(poll);
  };
  function sleep() {
    pads.stop();
    // What was down is forgotten too: the pad may arrive again rather than be
    // there already on coming back, and a press remembered from before would
    // swallow a new one, or repeat a direction at once.
    held.clear();
    if (frame) win.cancelAnimationFrame(frame);
    frame = 0;
  }
  function wake() {
    if (!wanted()) return sleep();
    pads.start(arrived);
  }
  win.addEventListener('focus', wake);
  win.addEventListener('blur', sleep);
  doc.addEventListener('visibilitychange', wake);
  wake();

  const stop = () => {
    win.removeEventListener('keydown', onKey);
    win.removeEventListener('pointerdown', onPointer, true);
    doc.removeEventListener('focusin', onFocusIn);
    win.removeEventListener('focus', wake);
    win.removeEventListener('blur', sleep);
    doc.removeEventListener('visibilitychange', wake);
    sleep();
  };
  return Object.assign(stop, { wake });
}

/** The page after (or before) the one showing, round the sidebar. */
export function pageStep(current, delta) {
  const ids = PAGES.map((p) => p.id);
  const i = Math.max(0, ids.indexOf(current));
  return ids[(i + delta + ids.length) % ids.length];
}
