import { describe, expect, it } from 'vitest';
import { libraryHeadline } from './headline.js';
import { translate } from './i18n.js';
import en from '../locales/en.json';

const t = (key, params) => translate(en, key, params, new Intl.PluralRules('en'));
const snap = { id: 's', timestamp: '2026-11-20T10:00:00Z' };
const game = (name, extra = {}) => ({ id: name, name, activeBranch: 'main', branches: { main: { snapshots: [snap] } }, ...extra });
const row = (name, state, extra) => ({ game: game(name, extra), status: { state } });
const none = { branches: { main: { snapshots: [] } } };

describe('libraryHeadline', () => {
  it('says everything is backed up when nothing needs saying', () => {
    expect(libraryHeadline([row('A', 'synced'), row('B', 'synced')], [], t)).toBe('All 2 games are backed up');
    expect(libraryHeadline([row('A', 'synced')], [], t)).toBe('Your game is backed up');
  });

  it('counts what needs you, and speaks for the rest', () => {
    const rows = [row('A', 'conflict'), row('B', 'synced'), row('C', 'synced')];
    expect(libraryHeadline(rows, [{ gameId: 'A' }, { kind: 'new' }], t)).toBe('2 things need you. Everything else is backed up.');
    expect(libraryHeadline(rows, [{ gameId: 'A' }], t)).toBe('1 thing needs you. Everything else is backed up.');
  });

  it('never says the rest is backed up when it is not', () => {
    const rows = [row('A', 'conflict'), row('B', 'synced', none), row('C', 'synced')];
    expect(libraryHeadline(rows, [{ gameId: 'A' }], t)).toBe('1 thing needs you. 1 game has no snapshot yet.');
    expect(libraryHeadline([row('A', 'conflict'), row('B', 'error')], [{ gameId: 'A' }], t)).toBe('1 thing needs you. The last sync of B failed — it will try again.');
    // One that waits is not said twice, whatever else is true of it.
    expect(libraryHeadline([row('A', 'conflict', none), row('B', 'synced')], [{ gameId: 'A' }], t)).toBe('1 thing needs you. Everything else is backed up.');
  });

  it('promises a retry only for the syncs that get one', () => {
    const refused = (name) => ({ game: game(name), status: { state: 'error', refused: true } });
    const say = (...rows) => libraryHeadline(rows, [], t);
    expect(say(row('A', 'error'), refused('B'))).toBe('The last sync of A failed — it will try again');
    expect(say(row('A', 'error'), row('C', 'error'), refused('B'))).toBe('2 syncs failed — they will try again');
    expect(say(refused('B'), row('C', 'synced'))).toBe("B wasn't synced: a file on one device, a folder on the other");
    expect(say(refused('B'), refused('C'))).toBe("2 games weren't synced: a file on one device, a folder on the other");
  });

  it('says nothing about a rest that is not there', () => {
    expect(libraryHeadline([row('A', 'conflict')], [{ gameId: 'A' }], t)).toBe('1 thing needs you');
  });

  it('puts a sync running ahead of the quieter things', () => {
    const rows = [row('A', 'syncing'), row('B', 'synced', none)];
    expect(libraryHeadline(rows, [], t)).toBe('Syncing A…');
    expect(libraryHeadline(rows, [{ kind: 'new' }], t)).toBe('1 thing needs you. Syncing A…');
  });

  it('notices games with no snapshot yet', () => {
    expect(libraryHeadline([row('A', 'synced', none), row('B', 'synced')], [], t)).toBe('1 game has no snapshot yet');
  });
});
