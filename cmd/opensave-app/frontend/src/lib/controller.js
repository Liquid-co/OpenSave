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
const PAD = { a: 0, b: 1, x: 2, y: 3, lb: 4, rb: 5, lt: 6, rt: 7, back: 8, start: 9, up: 12, down: 13, left: 14, right: 15 };
// The right stick scrolls: past this much tilt, by up to SCROLL_MAX pixels a frame.
const SCROLL_DEAD = 0.2;
const SCROLL_MAX = 22;
const REPEAT_FIRST = 380;
const REPEAT_EVERY = 110;
const STICK = 0.6;

/**
 * Starts listening. `isOn()` says whether navigation is on right now;
 * `wantsPad()` whether a controller can do anything here at all (not when
 * controller navigation is set to Off); `actions` carries what the buttons do
 * that is not moving focus:
 * {back, menu, palette, start, page(delta), trigger(delta), scroll(dy)};
 * `start` (the Menu button) does what `palette` does unless given; `trigger`
 * is L2/R2, and `scroll` the right stick, by pixels. Returns a function that
 * stops it, whose `wake()` checks again whether to read the pad (call it when
 * `wantsPad()` may have changed).
 */
export function startController({ isOn, wantsPad = () => true, actions, win = globalThis.window, doc = globalThis.document }) {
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

  // The pad is polled while one is connected: the Gamepad API has no events
  // for buttons, only for arrival and departure.
  //
  // And only while OpenSave is the window in use, and a controller can do
  // something in it. The Gamepad API goes on reporting presses with another
  // window in front, so a game played beside or over OpenSave drove it too;
  // and reading the pad at all while in the tray kept the Windows gamepad
  // stack busy: an Xbox controller on the Xbox Wireless Adapter powered itself
  // off a moment after every reconnection while OpenSave ran in the
  // background (GitHub #191). So with OpenSave not in front, or controller
  // navigation off, the polling stops and so does listening for a pad to
  // arrive; both start again when OpenSave comes back.
  let frame = 0;
  let listening = false;
  // The first frame after coming back: what is down then was pressed
  // elsewhere, and is taken as held, not as a new press.
  let resumed = false;
  // Whether the pad has been read at all (see sleep).
  let readOnce = false;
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
    readOnce = true;
    const pads = win.navigator.getGamepads?.() ?? [];
    const pad = [...pads].find((p) => p && p.connected);
    if (!pad) return;
    const down = new Set();
    const stick = stickDir(pad);
    for (const dir of ['up', 'down', 'left', 'right']) {
      if (pressed(pad, PAD[dir]) || stick === dir) down.add(dir);
    }
    for (const name of ['a', 'b', 'x', 'y', 'lb', 'rb', 'lt', 'rt', 'start', 'back']) {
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
          fire(name, now, true, () => {
            // A field that owns a list (search's results): up and down go
            // through the list, as its arrow keys do.
            const el = doc.activeElement;
            if (ownsList(el) && (name === 'up' || name === 'down')) return press(el, name === 'up' ? 'ArrowUp' : 'ArrowDown');
            regain() || moveFocus(name, doc);
          });
          break;
        case 'a':
          fire(name, now, false, () => {
            if (regain()) return;
            const el = doc.activeElement;
            if (ownsList(el)) return press(el, 'Enter');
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
          fire(name, now, false, () => actions.palette?.());
          break;
        case 'start':
          fire(name, now, false, () => (actions.start ?? actions.palette)?.());
          break;
        case 'lb':
          fire(name, now, false, () => actions.page?.(-1));
          break;
        case 'rb':
          fire(name, now, false, () => actions.page?.(1));
          break;
        case 'lt':
          fire(name, now, true, () => actions.trigger?.(-1));
          break;
        case 'rt':
          fire(name, now, true, () => actions.trigger?.(1));
          break;
      }
    }
    for (const b of [...held.keys()]) if (!down.has(b)) held.delete(b);
    // The right stick: reading a long page without moving the selection.
    const ry = pad.axes[3] ?? 0;
    if (isOn() && Math.abs(ry) > SCROLL_DEAD) {
      const tilt = (Math.abs(ry) - SCROLL_DEAD) / (1 - SCROLL_DEAD);
      actions.scroll?.(Math.sign(ry) * Math.round(tilt * tilt * SCROLL_MAX + 2));
    }
  }
  const connect = () => {
    if (!frame && wanted()) frame = win.requestAnimationFrame(poll);
  };
  // Stopping the polling here is not all: the browser engine reads the pad on
  // its own for a page that has asked for one, and a page that has ever read
  // it is read again whenever it becomes visible, listener or not. What tells
  // it to stop is the page's last gamepad listener being removed — so when
  // there is none to remove, one is added and removed again.
  const nothing = () => {};
  function sleep() {
    if (listening) {
      win.removeEventListener('gamepadconnected', connect);
    } else if (readOnce) {
      win.addEventListener('gamepadconnected', nothing);
      win.removeEventListener('gamepadconnected', nothing);
    }
    listening = false;
    // What was down is forgotten too: the pad may come back through
    // gamepadconnected rather than wake(), and a press remembered from before
    // would swallow a new one, or repeat a direction at once.
    held.clear();
    if (frame) win.cancelAnimationFrame(frame);
    frame = 0;
  }
  function wake() {
    if (!wanted()) return sleep();
    if (!listening) win.addEventListener('gamepadconnected', connect);
    listening = true;
    readOnce = true;
    if (!frame && [...(win.navigator.getGamepads?.() ?? [])].some(Boolean)) {
      resumed = true;
      frame = win.requestAnimationFrame(poll);
    }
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

/** A text field that owns a list it moves through by the arrow keys. */
const ownsList = (el) => !!el?.matches?.('[role="combobox"], [aria-activedescendant]');

/** A key as the keyboard would send it, to what has the focus. */
function press(el, key) {
  el.dispatchEvent(new KeyboardEvent('keydown', { key, code: key, bubbles: true, cancelable: true }));
}

/** The page after (or before) the one showing, round the sidebar. */
export function pageStep(current, delta) {
  const ids = PAGES.map((p) => p.id);
  const i = Math.max(0, ids.indexOf(current));
  return ids[(i + delta + ids.length) % ids.length];
}
