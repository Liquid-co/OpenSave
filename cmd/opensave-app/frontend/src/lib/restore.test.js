import { describe, expect, it } from 'vitest';
import { get } from 'svelte/store';
import { answerRestore, askRestore, describeSummary, leftOutNames, restoreRequest, summarize } from './restore.js';
import { translate } from './i18n.js';
import en from '../locales/en.json';

const t = (key, params) => translate(en, key, params, new Intl.PluralRules('en'));

describe('summarize', () => {
  const preview = {
    unchanged: 3,
    changes: [
      { path: 'z.sav', change: 'removed' },
      { path: 'b.sav', change: 'changed' },
      { location: 'config', path: 'settings.ini', change: 'changed' },
      { path: 'a.sav', change: 'restored' },
      { path: 'a.sav', change: 'changed' }
    ]
  };

  it('counts each kind and orders by location, then what happens, then path', () => {
    const s = summarize(preview);
    expect([s.changed, s.restored, s.removed, s.unchanged]).toEqual([3, 1, 1, 3]);
    expect(s.changes.map((c) => `${c.location ?? ''}:${c.change}:${c.path}`)).toEqual([
      ':changed:a.sav',
      ':changed:b.sav',
      ':restored:a.sav',
      ':removed:z.sav',
      'config:changed:settings.ini'
    ]);
    expect(s.identical).toBe(false);
  });

  it('knows when a restore would change nothing', () => {
    expect(summarize({ changes: [], unchanged: 4 }).identical).toBe(true);
    // A restore that leaves a missing file out does not leave the save as the
    // snapshot had it, so it is not "would change nothing".
    expect(summarize({ changes: [], kept: 2, notWritten: 1 }).identical).toBe(false);
    expect(summarize({ changes: [], kept: 2 }).identical).toBe(true);
    expect(summarize({ changes: [], kept: 2, notWritten: 1 }).notWritten).toBe(1);
    expect(summarize(null).identical).toBe(true);
  });
});

describe('describeSummary', () => {
  it('says only what applies, in the singular or plural', () => {
    expect(describeSummary({ changed: 2, restored: 1, removed: 1 }, t)).toBe('2 files change, 1 comes back, 1 is removed');
    expect(describeSummary({ changed: 1, restored: 0, removed: 3 }, t)).toBe('1 file changes, 3 are removed');
    expect(describeSummary({ changed: 0, restored: 2, removed: 0 }, t)).toBe('2 come back');
  });
});

describe('askRestore', () => {
  it('resolves with the answer and closes', async () => {
    const pending = askRestore({ id: 'g' }, { id: 's' });
    expect(get(restoreRequest).snap.id).toBe('s');
    answerRestore(true);
    expect(await pending).toBe(true);
    expect(get(restoreRequest)).toBe(null);
  });
});

describe('leftOutNames', () => {
  it('names up to three files, with their location, and counts the rest', () => {
    expect(leftOutNames([])).toBe('');
    expect(leftOutNames(undefined)).toBe('');
    expect(leftOutNames([{ path: 'profile/user.cfg' }])).toBe('profile/user.cfg');
    expect(
      leftOutNames([{ path: 'a.ini' }, { location: 'cfg', path: 'gpu.ini' }, { path: 'b.ini' }, { path: 'c.ini' }, { path: 'd.ini' }])
    ).toBe('a.ini, cfg: gpu.ini, b.ini (+2)');
  });
});
