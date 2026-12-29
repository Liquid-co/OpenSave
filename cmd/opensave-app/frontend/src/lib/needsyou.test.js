import { beforeEach, describe, expect, it, vi } from 'vitest';
import { get } from 'svelte/store';

vi.mock('./api.js', async (real) => ({ ...(await real()), api: { get: vi.fn(async () => ({})), post: vi.fn(async () => ({})) } }));

import { api } from './api.js';
import { conflicts, cloudOffers, games, newGames, pairingRequests, view, waitingThere } from './stores.js';
import { notifyPrefs } from './notifyprefs.js';
import { dismissOne } from './notifications.js';
import { act, actionKey, answer, cleared, needsYou, putOff, waiting } from './needsyou.js';

const offer = { gameId: 'celeste', snapshotId: 's9', gameName: 'Celeste', deviceName: 'Laptop', savedAt: '2026-12-01T10:00:00Z' };
const kinds = () => get(needsYou).map((x) => x.kind);

beforeEach(() => {
  games.set({ hades: { id: 'hades', name: 'Hades', branches: {} }, celeste: { id: 'celeste', name: 'Celeste', branches: {} } });
  conflicts.set({ hades: { peer: { name: 'Steam Deck' } } });
  cloudOffers.set([offer]);
  newGames.set([{ name: 'Balatro' }]);
  pairingRequests.set([]);
  waitingThere.set([]);
  cleared.set({ before: 0, ids: [] });
  notifyPrefs.update((p) => ({ ...p, newGames: true }));
  api.post.mockClear();
});

describe('what needs you', () => {
  it('is one list, whichever screen asks', () => {
    expect(kinds()).toEqual(['conflict', 'offer', 'new']);
    expect(get(needsYou)[0].title).toBe('Hades: choose a save');
  });

  it('leaves new games out when being told of them is turned off', () => {
    notifyPrefs.update((p) => ({ ...p, newGames: false }));
    expect(kinds()).toEqual(['conflict', 'offer']);
  });

  it('leaves out what was put away before, and still knows of it', () => {
    const listed = new Set(get(waiting).map((x) => x.id));
    cleared.set(dismissOne(get(cleared), 'new:Balatro', listed));
    expect(kinds()).toEqual(['conflict', 'offer']);
    expect(get(waiting).map((x) => x.kind)).toEqual(['conflict', 'offer', 'new']);
  });
});

describe('dealing with it', () => {
  const item = (kind) => get(needsYou).find((x) => x.kind === kind);

  it('has nothing to press for what is answered on the other device', () => {
    waitingThere.set([{ gameId: 'celeste', root: '', peer: { id: 'd', name: 'Steam Deck' } }]);
    expect(kinds()).toEqual(['conflict', 'there', 'offer', 'new']);
    expect(actionKey(item('there'))).toBe('');
    waitingThere.set([]);
    expect(kinds()).toEqual(['conflict', 'offer', 'new']);
  });

  it('opens the choice between two saves', () => {
    expect(actionKey(item('conflict'))).toBe('conflictDialog.chooseSave');
    act(item('conflict'));
    expect(api.post).not.toHaveBeenCalled();
  });

  it('brings a save on offer without going anywhere', async () => {
    const before = get(view);
    expect(actionKey(item('offer'))).toBe('cloudOffer.bring');
    await act(item('offer'));
    expect(api.post).toHaveBeenCalledWith('/api/cloud/offers/accept', { gameId: 'celeste', snapshotId: 's9' });
    expect(get(view)).toBe(before);
  });

  it('starts a scan for new games once per asking, and is done with them', () => {
    answer(item('new'));
    const first = get(view);
    expect(first.name).toBe('home');
    expect(first.params.scan).toBeGreaterThan(1);
    expect(api.post).toHaveBeenCalledWith('/api/presets/new/dismiss', {});
  });

  it('puts off what can wait where it is kept, so it is gone from every screen', async () => {
    expect(await putOff(item('new'))).toBe(true);
    expect(await putOff(item('offer'))).toBe(true);
    expect(api.post.mock.calls).toEqual([
      ['/api/presets/new/dismiss', {}],
      ['/api/cloud/offers/dismiss', { gameId: 'celeste', snapshotId: 's9' }]
    ]);
  });

  it('says so when that did not work', async () => {
    api.post.mockRejectedValueOnce(new Error('no'));
    expect(await putOff(item('offer'))).toBe(false);
  });
});
