// Where lib/controller.js gets the controllers from.
//
// A browser hands them to the page itself, and on Linux and macOS so does the
// one the app runs in, but for Valve's on Linux, which it leaves out and the
// app reads (cmd/opensave-app/pads_linux.go).
//
// On Windows the page must not ask it. From the first
// time a page asks for controllers, or only listens for one to arrive, the
// browser engine holds on to them until OpenSave quits, and an Xbox controller
// on the Xbox Wireless Adapter then went off by itself a moment after
// connecting (GitHub #191). There the app reads them instead and says what is
// pressed (cmd/opensave-app/pads.go), and the engine is asked only for a kind
// of controller the app says it does not read.
//
// Both ways are {start(arrived), read(), stop()}. start() begins reading and
// calls arrived() once there is a controller, with true for one that already
// was there; read() gives what navigator.getGamepads() does; stop() ends it.

/** The controllers from the browser. */
export function browserPads(win) {
  let listener = null;
  let asked = false; // whether the engine has been asked for them at all
  const nothing = () => {};
  const read = () => {
    asked = true;
    return [...(win.navigator.getGamepads?.() ?? [])];
  };
  return {
    read,
    start(arrived) {
      if (!listener) {
        listener = () => arrived(false);
        win.addEventListener('gamepadconnected', listener);
      }
      if (read().some(Boolean)) arrived(true);
    },
    // Not asking any more is not all: the engine reads the pad on its own for
    // a page that has asked for one, and a page that has ever read it is read
    // again whenever it becomes visible, listener or not. What tells it to
    // stop is the page's last gamepad listener being removed, so when there is
    // none to remove, one is added and removed again.
    stop() {
      if (listener) {
        win.removeEventListener('gamepadconnected', listener);
      } else if (asked) {
        win.addEventListener('gamepadconnected', nothing);
        win.removeEventListener('gamepadconnected', nothing);
      }
      listener = null;
    }
  };
}

/** A report from the app as a browser's Gamepad, in the standard mapping. */
const gamepad = ({ buttons, axes }) => ({
  connected: true,
  buttons: Array.from({ length: 16 }, (_, i) => ({ pressed: !!((buttons >> i) & 1) })),
  axes
});

/**
 * The controllers from the app. `watch(on)` tells it to read them or to stop,
 * and resolves to whether it reads them on this system at all; `hear(fn)`
 * passes on each report, {from, buttons, axes}. `browser` stands in where the
 * app does not read them.
 */
export function appPads({ watch, hear }, browser) {
  let arrived = null; // set from start() to stop()
  let first = false; // the next report is the first since start()
  let pad = null;
  let viaBrowser = false;
  let appReads = true;

  function useBrowser(use) {
    if (use === viaBrowser) return;
    viaBrowser = use;
    if (use) browser.start(arrived);
    else browser.stop();
  }

  // The app is told one thing at a time, and the latest last: two calls under
  // way could reach it in either order, and leave it reading in the background.
  let want = false;
  let asked = 0;
  let told = 0;
  let telling = false;
  async function tell(on) {
    want = on;
    asked++;
    if (telling) return;
    telling = true;
    while (appReads && told !== asked) {
      told = asked;
      try {
        appReads = !!(await watch(want));
      } catch {
        appReads = false;
      }
    }
    telling = false;
    if (arrived && !appReads) useBrowser(true);
  }

  hear((report) => {
    if (!arrived) return;
    const already = first;
    first = false;
    useBrowser(report.from === 'browser');
    const before = pad;
    pad = report.from === 'app' ? gamepad(report) : null;
    if (pad && !before) arrived(already);
  });

  return {
    read: () => (viaBrowser ? browser.read() : [pad]),
    start(fn) {
      if (arrived) return;
      arrived = fn;
      first = true;
      if (appReads) tell(true);
      else useBrowser(true);
    },
    stop() {
      const was = arrived;
      arrived = pad = null;
      viaBrowser = false;
      browser.stop();
      // Told once in any case: the page before this one, loaded again, may
      // have left it reading.
      if (was || !asked) tell(false);
    }
  };
}

/** Where this page gets them: from the app where there is one (native.controller). */
export const padSource = (app, win = globalThis.window) => (app ? appPads(app, browserPads(win)) : browserPads(win));
