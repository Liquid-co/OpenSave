// The toasts the daemon's messages raise (lib/stores.js).
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { get } from 'svelte/store';
import { answerConfirm, applyMessage, confirmRequest, toasts, toast, view } from './stores.js';
import { restoreKey } from './toasts.js';

const shown = () => get(toasts);
const byKey = (key) => shown().find((t) => t.key === key);

describe('toasts from the daemon', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    for (const t of shown()) toasts.remove(t.id);
    vi.useRealTimers();
  });

  it("follows a restore in one toast, which the request's answer finishes", () => {
    const game = { id: 'hades', name: 'Hades', restoring: { phase: 'writing', done: 1, total: 4 } };
    applyMessage({ type: 'games-update', data: { hades: game } });
    const first = byKey(restoreKey('hades'));
    expect(first).toMatchObject({ kind: 'progress', title: 'Restoring Hades', progress: { done: 1, total: 4 } });

    applyMessage({ type: 'games-update', data: { hades: { ...game, restoring: { phase: 'writing', done: 3, total: 4 } } } });
    expect(shown().filter((t) => t.key === restoreKey('hades'))).toHaveLength(1);
    expect(byKey(restoreKey('hades')).progress).toEqual({ done: 3, total: 4 });

    // Done: the daemon stops reporting it, and the answer says so.
    applyMessage({ type: 'games-update', data: { hades: { ...game, restoring: null } } });
    toast('Snapshot restored', 'success', { key: restoreKey('hades'), progress: null });
    const done = byKey(restoreKey('hades'));
    expect(done).toMatchObject({ id: first.id, kind: 'success', title: 'Snapshot restored', progress: null });
  });

  it('finishes a restore toast whose answer never comes here', () => {
    const game = { id: 'celeste', name: 'Celeste', restoring: { phase: 'writing', done: 1, total: 2 } };
    applyMessage({ type: 'games-update', data: { celeste: game } });
    applyMessage({ type: 'games-update', data: { celeste: { ...game, restoring: null } } });
    expect(byKey(restoreKey('celeste')).kind).toBe('progress');
    vi.advanceTimersByTime(3001);
    expect(byKey(restoreKey('celeste'))).toMatchObject({ kind: 'success', title: 'Celeste restored' });
  });

  it('takes back "syncing is paused" once it is resumed', () => {
    applyMessage({ type: 'sync-pause', data: { paused: true, untilRestart: true } });
    toast('syncing is paused on this device', 'error');
    toast('The disk is full', 'error');
    applyMessage({ type: 'sync-pause', data: { paused: true, untilRestart: true } });
    expect(shown()).toHaveLength(2);
    applyMessage({ type: 'sync-pause', data: { paused: false } });
    expect(shown().map((x) => x.title)).toEqual(['The disk is full']);
  });

  it('leaves a failed restore as the failure', () => {
    const game = { id: 'cuphead', name: 'Cuphead', restoring: { phase: 'writing', done: 1, total: 2 } };
    applyMessage({ type: 'games-update', data: { cuphead: game } });
    applyMessage({ type: 'games-update', data: { cuphead: { ...game, restoring: null } } });
    toast('the disk is full', 'error', { key: restoreKey('cuphead') });
    vi.advanceTimersByTime(3001);
    expect(byKey(restoreKey('cuphead'))).toMatchObject({ kind: 'error', title: 'The disk is full' });
  });

  it('says a failed sync once per game, offers to try now, and takes it back when a sync works', () => {
    applyMessage({ type: 'games-update', data: { tunic: { id: 'tunic', name: 'Tunic' } } });
    applyMessage({ type: 'sync-error', data: { gameId: 'tunic', data: { error: 'connection reset' } } });
    const failed = byKey('sync-error:tunic');
    expect(failed).toMatchObject({ kind: 'error', title: "Couldn't sync Tunic", game: 'tunic' });
    expect(failed.detail).toMatch(/^The connection to the other device dropped\. It tries again on its own\.$/);
    expect(typeof failed.retry).toBe('function');

    // The retry loop fails again: the same toast, not another.
    applyMessage({ type: 'sync-error', data: { gameId: 'tunic', data: { error: 'connection reset' } } });
    expect(shown().filter((t) => t.key === 'sync-error:tunic')).toHaveLength(1);

    applyMessage({ type: 'sync-complete', data: { gameId: 'tunic', data: {} } });
    expect(byKey('sync-error:tunic')).toMatchObject({ id: failed.id, kind: 'success', title: 'Tunic synced', retry: null });
  });

  it('promises no retry for a save that is one file here and a folder there, and says what to do', async () => {
    applyMessage({ type: 'games-update', data: { zelda: { id: 'zelda', name: 'Zelda' } } });
    applyMessage({ type: 'sync-error', data: { gameId: 'zelda', data: { reason: 'shape', error: 'it is one file on one device and a folder of other files on the other' } } });
    const refused = byKey('sync-error:zelda');
    expect(refused).toMatchObject({ kind: 'error', title: "Couldn't sync Zelda", detail: 'One is a file, one a folder', retry: null });
    expect(refused.action.label).toBe('What to do');

    refused.action.run();
    expect(get(confirmRequest)).toMatchObject({ title: "Why Zelda isn't synced", confirmText: 'Open its settings', cancelText: 'Close' });
    answerConfirm(true);
    await Promise.resolve();
    await Promise.resolve();
    expect(get(view)).toEqual({ name: 'game', params: { gameId: 'zelda', tab: 'settings' } });
  });

  it('says automatic sync turned off on another device once, however many games', () => {
    applyMessage({ type: 'games-update', data: { hk: { id: 'hk', name: 'Hollow Knight' }, tunic: { id: 'tunic', name: 'Tunic' } } });
    applyMessage({ type: 'activity', data: { kind: 'auto-sync-off', gameId: 'hk' } }); // turned here
    expect(shown()).toHaveLength(0);
    applyMessage({ type: 'activity', data: { kind: 'auto-sync-off', gameId: 'hk', device: 'Steam Deck' } });
    expect(shown().at(-1)).toMatchObject({ title: 'Automatic sync is off for Hollow Knight', detail: 'Steam Deck turned it off for all your devices', game: 'hk' });
    applyMessage({ type: 'activity', data: { kind: 'auto-sync-off', gameId: 'tunic', device: 'Steam Deck' } });
    expect(shown()).toHaveLength(1);
    expect(shown()[0]).toMatchObject({ title: 'Automatic sync is off for 2 games', game: null });
  });

  it('shows files that came in as what came, over the game', () => {
    applyMessage({ type: 'games-update', data: { hk: { id: 'hk', name: 'Hollow Knight' } } });
    applyMessage({ type: 'activity', data: { kind: 'received', gameId: 'hk', files: 3, device: 'Steam Deck' } });
    expect(shown().at(-1)).toMatchObject({ kind: 'received', title: 'Got 3 files from Steam Deck', detail: 'Hollow Knight', game: 'hk' });
  });
});
