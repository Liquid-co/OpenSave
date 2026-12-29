import { afterAll, beforeAll, describe, it, expect, vi } from 'vitest';
import { get } from 'svelte/store';
import { holdsDialog, openDialogs, toastRoom } from './dialogs.js';

const resized = new Set();
beforeAll(() => {
  vi.stubGlobal('window', { innerWidth: 1280, innerHeight: 800 });
  vi.stubGlobal('document', { documentElement: { style: { zoom: '' } } });
  vi.stubGlobal('addEventListener', () => {});
  vi.stubGlobal('removeEventListener', () => {});
  vi.stubGlobal('ResizeObserver', class {
    constructor(fn) { this.fn = fn; }
    observe() { resized.add(this.fn); }
    disconnect() { resized.delete(this.fn); }
  });
});
afterAll(() => vi.unstubAllGlobals());

const dialog = (offsetTop = 300) => ({ offsetTop, clientTop: 1, offsetParent: null, parentElement: new EventTarget() });
const now = () => [get(openDialogs), get(toastRoom)];
const FREE = [0, null];

describe('dialogs and the toasts kept clear of them', () => {
  it('sends toasts to the top, as far down as the dialog, until it starts to leave', () => {
    const node = dialog();
    const held = holdsDialog(node);
    expect(now()).toEqual([1, 300]);
    node.parentElement.dispatchEvent(new Event('outrostart'));
    expect(now()).toEqual(FREE);
    held.destroy();
    expect(now()).toEqual(FREE);
    expect(resized.size).toBe(0);
  });

  it('counts one again that comes back before it has gone', () => {
    const node = dialog();
    const held = holdsDialog(node);
    node.parentElement.dispatchEvent(new Event('dialogback')); // its leaving begins with one
    expect(now()).toEqual([1, 300]);
    node.parentElement.dispatchEvent(new Event('outrostart'));
    node.parentElement.dispatchEvent(new Event('dialogback'));
    expect(now()).toEqual([1, 300]);
    held.destroy();
    expect(now()).toEqual(FREE);
  });

  it('follows a dialog that grows', () => {
    const node = dialog(300);
    const held = holdsDialog(node);
    node.offsetTop = 180;
    resized.forEach((fn) => fn());
    expect(now()).toEqual([1, 180]);
    held.destroy();
  });

  it('stands them over Settings, and goes by the dialog in front of it', () => {
    const settings = holdsDialog(dialog(41), { fills: true });
    expect(now()).toEqual([1, 800]);
    const confirm = holdsDialog(dialog(335));
    expect(now()).toEqual([2, 335]);
    confirm.destroy();
    expect(now()).toEqual([1, 800]);
    settings.destroy();
    expect(now()).toEqual(FREE);
  });

  it('leaves them where they are for one that is at the top itself', () => {
    const search = holdsDialog(dialog(96), { atTop: true });
    expect(now()).toEqual([1, null]);
    search.destroy();
    expect(now()).toEqual(FREE);
  });
});
