import { describe, expect, it } from 'vitest';
import { dayLabel, daysBack, groupByDay, historyFilters, historyOrder, humanizeComment, inHistoryFilter, kindIcon, newestSave, snapIdTime, snapshotKind, titleOf, whenLabel } from './snapshots.js';
import { translate } from './i18n.js';
import zhHans from '../locales/zh-Hans.json';

// Local time throughout: these format for the person looking at them.
const now = new Date(2026, 8, 24, 16, 0, 0);
const at = (d, h, m = 0) => new Date(2026, 8, d, h, m, 0);

describe('snapIdTime', () => {
  it('reads the time out of an ID', () => {
    const t = at(24, 13, 5);
    expect(snapIdTime(`snap_${t.getTime()}`).getTime()).toBe(t.getTime());
  });
  it('is null for anything else', () => {
    expect(snapIdTime('current')).toBe(null);
    expect(snapIdTime('snap_12')).toBe(null);
    expect(snapIdTime(undefined)).toBe(null);
  });
});

describe('whenLabel and dayLabel', () => {
  it('gives only the time for today, and the date too otherwise', () => {
    expect(whenLabel(at(24, 9, 30), now)).toBe(at(24, 9, 30).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' }));
    expect(whenLabel(at(20, 9, 30), now)).toContain(at(20, 9, 30).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' }));
    expect(whenLabel(at(20, 9, 30), now)).not.toBe(whenLabel(at(24, 9, 30), now));
  });
  it('names today and yesterday, and dates the rest', () => {
    expect(dayLabel(at(24, 1), now)).toBe('Today');
    expect(dayLabel(at(23, 23), now)).toBe('Yesterday');
    expect(dayLabel(at(20, 12), now)).not.toMatch(/Today|Yesterday/);
    // By the calendar, whatever the hour.
    expect([at(24, 1), at(23, 23), at(20, 12)].map((d) => daysBack(d, now))).toEqual([0, 1, 4]);
  });
});

describe('humanizeComment', () => {
  it('replaces snapshot IDs with the time they name', () => {
    const id = `snap_${at(24, 13, 5).getTime()}`;
    const out = humanizeComment(`Pre-rollback safety restore point (before restoring ${id})`, now);
    expect(out).not.toContain('snap_');
    expect(out).toContain(`the ${whenLabel(at(24, 13, 5), now)} snapshot`);
  });
  it('leaves other text alone', () => {
    expect(humanizeComment('before the boss', now)).toBe('before the boss');
    expect(humanizeComment(undefined, now)).toBe('');
  });
});

describe('snapshotKind', () => {
  const auto = (comment) => ({ isSystemAuto: true, comment });

  it('names the copy a sync keeps by the device it came from', () => {
    expect(snapshotKind(auto('Synced from peer: Steam Deck (Auto backup)'))).toMatchObject({ kind: 'other', title: 'Synced from Steam Deck' });
    expect(snapshotKind(auto('Synced from peer: Living Room PC')).title).toBe('Synced from Living Room PC');
    // A device's own brackets are part of its name.
    expect(snapshotKind(auto('Synced from peer: Steam Deck (docked) (Auto backup)')).title).toBe('Synced from Steam Deck (docked)');
    expect(snapshotKind(auto('Synced from peer: Steam Deck (docked) (boss (hard mode))')).title).toBe('Synced from Steam Deck (docked)');
    expect(snapshotKind(auto('Synced from peer: Steam Deck (lost :()')).title).toBe('Synced from Steam Deck');
  });

  it('calls one the person took theirs, titled by their comment', () => {
    expect(snapshotKind({ isSystemAuto: false, comment: 'before the boss' })).toMatchObject({
      kind: 'manual',
      title: 'before the boss'
    });
    expect(snapshotKind({ isSystemAuto: false, comment: '' }).title).toBe('Snapshot');
    // What the daemon stores when no comment was given.
    expect(snapshotKind({ isSystemAuto: false, comment: 'Manual snapshot' }).title).toBe('Snapshot');
  });

  it('marks the save as a play session left it', () => {
    expect(snapshotKind(auto('After playing (1 h 12 min)'))).toMatchObject({
      kind: 'session',
      label: 'After playing',
      title: 'After playing (1 h 12 min)'
    });
  });

  it('says a save changed for the watcher’s own snapshots', () => {
    expect(snapshotKind(auto(''))).toMatchObject({ kind: 'auto', title: 'Save changed' });
    expect(snapshotKind(auto('Auto backup'))).toMatchObject({ kind: 'auto', title: 'Save changed' });
  });

  it('recognises the first snapshot', () => {
    expect(snapshotKind(auto('Initial snapshot')).kind).toBe('start');
  });

  it('marks every copy kept before the save was replaced as a safety copy', () => {
    for (const c of [
      'before sync replaced local files',
      "This device's version (before keeping Deck's)",
      'Pre-rollback safety restore point (before restoring snap_1790235804433)',
      'Safety snapshot before restoring file "a.sav" from snap_1790235804433',
      'Auto backup before switching to branch "ng"',
      'Before resolving the "config" save location with Deck'
    ]) {
      const k = snapshotKind(auto(c), now);
      expect(k.kind, c).toBe('safety');
      expect(k.title[0]).toBe(k.title[0].toUpperCase());
      expect(k.title).not.toContain('snap_');
    }
  });

  it('says the daemon’s own reasons plainly', () => {
    const id = `snap_${at(24, 13, 5).getTime()}`;
    const t = whenLabel(at(24, 13, 5), now);
    const title = (c) => snapshotKind(auto(c), now).title;
    expect(title(`Pre-rollback safety restore point (before restoring ${id})`)).toBe(`Before restoring the ${t} snapshot`);
    expect(title('before sync replaced local files')).toBe('Before a sync replaced it');
    expect(title(`Safety snapshot before restoring file "a.sav" from ${id}`)).toBe(`Before putting back a.sav from the ${t} snapshot`);
    expect(title('Auto backup before switching to branch "ng"')).toBe('Before switching to ng');
    expect(title('Branch "ng" created from "main"')).toBe('Start of ng, copied from main');
  });

  it('keeps any other automatic reason as it was written', () => {
    expect(snapshotKind(auto('Imported from backup'))).toMatchObject({ kind: 'other', title: 'Imported from backup' });
  });
});

describe('groupByDay', () => {
  it('runs consecutive snapshots of one day together, newest first', () => {
    const snaps = [
      { id: 'a', timestamp: at(24, 15).toISOString() },
      { id: 'b', timestamp: at(24, 9).toISOString() },
      { id: 'c', timestamp: at(23, 20).toISOString() },
      { id: 'd', timestamp: at(20, 8).toISOString() }
    ];
    const g = groupByDay(snaps, now);
    expect(g.map((x) => [x.day === 'Today' || x.day === 'Yesterday' ? x.day : 'date', x.snaps.map((s) => s.id)])).toEqual([
      ['Today', ['a', 'b']],
      ['Yesterday', ['c']],
      ['date', ['d']]
    ]);
  });
});

describe('kindIcon', () => {
  const icon = (comment, isSystemAuto = true) => kindIcon(snapshotKind({ comment, isSystemAuto }));
  it('shows why each was taken', () => {
    expect(icon('')).toBe('save');
    expect(icon('Auto backup')).toBe('save');
    expect(icon('Initial snapshot')).toBe('flag');
    expect(icon('After playing (1h 5m)')).toBe('gamepad');
    expect(icon('Before sync replaced local files')).toBe('shield');
    expect(icon('Synced from peer: Steam Deck (Auto backup)')).toBe('arrived');
    expect(icon('Branch "ng" created from "main"')).toBe('branch');
    expect(icon('before the boss', false)).toBe('camera');
  });
  it('falls back to the plain one for words no version here knows', () => {
    expect(icon('something a later version writes')).toBe('save');
  });
});

describe('historyFilters', () => {
  const auto = { comment: 'Auto backup', isSystemAuto: true };
  const mine = { comment: 'before the boss', isSystemAuto: false };
  const safety = { comment: 'Before sync replaced local files', isSystemAuto: true };

  it('offers what there is, with how many', () => {
    const f = historyFilters([auto, { ...auto, pinned: true }, { ...mine, note: 'act 3' }, safety]);
    expect(f.ids).toEqual(['all', 'pinned', 'note', 'safety', 'mine']);
    expect(f.counts).toEqual({ all: 4, pinned: 1, note: 1, safety: 1, mine: 1 });
    expect(f.useful).toBe(true);
  });
  it('leaves out what there is none of', () => {
    expect(historyFilters([auto, safety]).ids).toEqual(['all', 'safety']);
  });
  it('is no use where every filter shows the same', () => {
    expect(historyFilters([]).useful).toBe(false);
    expect(historyFilters([auto, auto]).useful).toBe(false);
    expect(historyFilters([mine, mine]).useful).toBe(false);
  });
  it('shows what the row says it is', () => {
    expect(inHistoryFilter('safety', safety)).toBe(true);
    expect(inHistoryFilter('mine', mine)).toBe(true);
    expect(inHistoryFilter('mine', safety)).toBe(false);
    expect(inHistoryFilter('note', { ...auto, note: '' })).toBe(false);
    expect(inHistoryFilter('all', auto)).toBe(true);
  });
});

describe('the copies kept of an extra save folder', () => {
  const title = (comment) => snapshotKind({ comment, isSystemAuto: true }).title;
  it('are named in plain words, whichever version wrote them', () => {
    for (const c of ['before sync replaced the "mods" save location', 'Before replace local files during sync for the "mods" save location'])
      expect(title(c)).toBe('Before a sync replaced “mods”');
    for (const c of ['before choosing which "mods" save location to keep', 'Before resolve the conflict with Steam Deck for the "mods" save location'])
      expect(title(c)).toBe('Before choosing which “mods” to keep');
    expect(snapshotKind({ comment: 'before sync replaced the "mods" save location', isSystemAuto: true }).kind).toBe('safety');
  });
});

describe('historyOrder', () => {
  const s = (id, time, more) => ({ id, branch: 'main', timestamp: `2026-12-24T18:${time}Z`, ...more });
  const arrived = { comment: 'Synced from peer: Laptop (Auto backup)' };
  const ids = (list) => historyOrder(list).map((x) => x.id);
  it('puts what a sync replaced below the save it brought', () => {
    expect(ids([s('old', '05:00.000'), s('arrived', '20:46.636', arrived), s('kept', '20:46.766', { safety: true }), s('folder', '20:47.027', { safety: true })])).toEqual([
      'arrived',
      'folder',
      'kept',
      'old'
    ]);
  });
  it('leaves the others in the order they were made', () => {
    expect(ids([s('arrived', '20:00.000', arrived), s('before a restore', '25:00.000', { safety: true })])).toEqual(['before a restore', 'arrived']);
    expect(ids([s('own', '20:00.000', { comment: 'Auto backup' }), s('before a restore', '20:01.000', { safety: true })])).toEqual(['before a restore', 'own']);
    expect(ids([s('arrived', '20:00.000', { ...arrived, branch: 'other' }), s('kept', '20:01.000', { safety: true })])).toEqual(['kept', 'arrived']);
  });
});

describe('newestSave', () => {
  const at = (id, hour, extra = {}) => ({ id, timestamp: `2026-12-15T${hour}:00:00.000Z`, ...extra });
  it('is the newest snapshot', () => {
    expect(newestSave([at('a', '08'), at('c', '10'), at('b', '09')]).id).toBe('c');
    expect(newestSave([])).toBe(null);
    expect(newestSave(undefined)).toBe(null);
  });
  it('is not the copy kept of the save a sync has just replaced', () => {
    // Restoring that one, as "latest", would undo the sync.
    expect(newestSave([at('synced', '09'), at('replaced', '10', { safety: true })]).id).toBe('synced');
  });
  it('is a safety copy only where there is nothing else', () => {
    expect(newestSave([at('x', '08', { safety: true }), at('y', '09', { safety: true })]).id).toBe('y');
  });
});

describe('titleOf', () => {
  // The daemon writes these in English on whichever device took them; the
  // reader gets them in their own language, whole.
  const zh = (key, params) => translate(zhHans, key, params, new Intl.PluralRules('zh'));
  const kept = (comment) => titleOf({ comment, isSystemAuto: true }, zh);
  it('says what the daemon wrote in the reader\'s language', () => {
    expect(kept('before sync replaced local files')).toBe('被同步替换之前');
    expect(kept('Synced from peer: Steam Deck (Auto backup)')).toBe('同步自 Steam Deck');
    expect(kept("This device's version (before keeping Steam Deck's)")).toBe('保留 Steam Deck 的版本之前');
    expect(kept('After playing (45 min)')).toBe('游玩之后（45 min）');
    expect(kept('Auto backup')).toBe('存档已更改');
  });
  it('leaves what a person wrote alone', () => {
    expect(titleOf({ comment: 'before the last boss' }, zh)).toBe('before the last boss');
  });
});
