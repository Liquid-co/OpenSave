import { beforeEach, describe, expect, it, vi } from 'vitest';
import { get } from 'svelte/store';

vi.mock('svelte', async (real) => ({ ...(await real()), onDestroy: (fn) => destroys.push(fn) }));
const destroys = [];
const { trail, keeps, leave, takeBack, backFrom, returningTo, findMark, focusMark, putBack } = await import('./place.js');

const home = { name: 'home', params: {} };
const activity = { name: 'activity', params: {} };
const devices = { name: 'devices', params: {} };
const game = (gameId) => ({ name: 'game', params: { gameId } });
const games = { a: {}, b: {} };
const page = (scrollTop) => ({ activeElement: null, querySelector: () => ({ scrollTop, contains: () => false }) });
const names = () => get(trail).map((p) => p.name + (p.params.gameId ?? ''));

beforeEach(() => {
  leave(home, home, { on: false });
  destroys.splice(0).forEach((fn) => fn());
});

describe('going back', () => {
  it('goes to the page a game was opened from, as far down as it was', () => {
    leave(home, activity, { doc: page(300) });
    leave(activity, game('a'), { doc: page(940) });
    expect(backFrom(get(trail), game('a'), games)).toMatchObject({ name: 'activity', scroll: 940 });
    expect(takeBack(game('a'), games)).toEqual(activity);
    expect(returningTo()).toMatchObject({ name: 'activity', scroll: 940 });
    expect(takeBack(activity, games)).toEqual(home);
    expect(returningTo().scroll).toBe(300);
    expect(names()).toEqual([]);
  });

  it('is the Library when there is nowhere to go back to', () => {
    expect(backFrom([], game('a'), games)).toBe(null);
    expect(takeBack(game('a'), games)).toEqual(home);
    expect(returningTo()).toBe(null);
  });

  it('leads to where the games were picked, not from game to game', () => {
    leave(activity, game('a'), { doc: page(10) });
    leave(game('a'), game('b'), { doc: page(500) });
    expect(takeBack(game('b'), games)).toEqual(activity);
  });

  it('comes back to a game left for another page, unless it is no longer there', () => {
    leave(home, game('a'), { doc: page(0) });
    leave(game('a'), devices, { doc: page(700) });
    expect(backFrom(get(trail), devices, games)).toMatchObject({ params: { gameId: 'a' }, scroll: 700 });
    expect(takeBack(devices, { b: {} })).toEqual(home);
  });

  it('is what going to the page before is, by the sidebar too', () => {
    leave(home, game('a'), { doc: page(420) });
    expect(leave(game('a'), home, { doc: page(0) })).toEqual(home);
    expect(returningTo().scroll).toBe(420);
    expect(names()).toEqual([]);
  });

  it('is not, when the page is asked for something or was open longer ago', () => {
    leave(home, game('a'), { doc: page(420) });
    const scan = { name: 'home', params: { scan: 1 } };
    expect(leave(game('a'), scan, { doc: page(0) })).toBe(scan);
    expect(returningTo()).toBe(null);
    leave(home, home, { on: false });
    leave(home, activity, { doc: page(420) });
    leave(activity, devices, { doc: page(0) });
    leave(devices, home, { doc: page(0) });
    expect(returningTo()).toBe(null);
  });

  it('does not count opening the page that is open already', () => {
    leave(home, activity, { doc: page(300) });
    expect(leave(activity, activity, { doc: page(80) })).toBe(activity);
    leave(activity, game('a'), { doc: page(90) });
    leave(game('a'), game('a'), { doc: page(10) });
    expect(names()).toEqual(['home', 'activity']);
  });

  it('opening a game from Activity again still goes back to Activity', () => {
    leave(home, game('a'), { doc: page(0) });
    leave(game('a'), activity, { doc: page(0) });
    leave(activity, game('a'), { doc: page(50) });
    expect(takeBack(game('a'), games)).toEqual(activity);
    expect(takeBack(activity, games)).toEqual({ name: 'game', params: { gameId: 'a' } });
    expect(takeBack(game('a'), games)).toEqual(home);
  });

  it('forgets what a link asked of a page', () => {
    leave({ name: 'home', params: { add: true, path: 'C:/x' } }, game('a'), { doc: page(0) });
    leave({ name: 'game', params: { gameId: 'a', snapshot: 's1', rename: 3 } }, devices, { doc: page(0) });
    expect(get(trail).map((p) => p.params)).toEqual([{}, { gameId: 'a' }]);
  });

  it('keeps nothing when it is off', () => {
    leave(home, activity, { doc: page(300) });
    leave(activity, game('a'), { on: false, doc: page(300) });
    expect(names()).toEqual([]);
  });

  it('remembers a day of clicking about, not everything', () => {
    for (let i = 0; i < 60; i++) leave(i % 2 ? devices : { name: 'game', params: { gameId: 'g' + i } }, i % 2 ? { name: 'game', params: { gameId: 'g' + (i + 1) } } : { name: 'devices', params: { add: i } }, { doc: page(0) });
    expect(get(trail).length).toBe(20);
  });
});

describe('what a page keeps', () => {
  it('is handed back once, to the same part, only on going back', () => {
    let query = 'hol';
    expect(keeps('library', () => ({ query }))).toBe(null);
    leave(home, game('a'), { doc: page(0) });
    destroys.splice(0).forEach((fn) => fn());
    query = 'changed after it was left';
    takeBack(game('a'), games);
    expect(keeps('library', () => null)).toEqual({ query: 'hol' });
    expect(keeps('library', () => null)).toBe(null);
    leave(home, activity, { doc: page(0) });
    leave(activity, { name: 'home', params: { scan: 1 } }, { doc: page(0) });
    expect(keeps('library', () => null)).toBe(null);
  });

  it('of the page before is not dropped by the page after going', () => {
    keeps('home', () => 'new');
    const [first] = destroys.splice(0);
    keeps('home', () => 'newer'); // made before the one it takes over from is gone
    first();
    leave(home, devices, { doc: page(0) });
    expect(get(trail)[0].kept).toEqual({ home: 'newer' });
  });
});

describe('the focus', () => {
  const button = (title, on = false) => ({ tagName: 'BUTTON', title, textContent: '', getAttribute: (a) => (a === 'title' ? title : null), matches: (s) => (s === ':focus-visible' ? on : false) });
  const main = (els) => ({ contains: (e) => els.includes(e), querySelectorAll: () => els });
  const doc = (activeElement, input = 'pointer') => ({ activeElement, documentElement: { dataset: { input } } });

  it('is found again by name, and by place when the words have changed', () => {
    const els = [button('Hades'), button('Celeste'), button('Celeste', true)];
    const mark = focusMark(main(els), doc(els[2]));
    const again = [button('New'), button('Celeste'), button('Celeste')];
    expect(findMark(main(again), mark)).toBe(again[2]);
    const reworded = [button('x'), button('y'), button('z')];
    expect(findMark(main(reworded), mark)).toBe(reworded[2]);
    expect(findMark(main(reworded.slice(1)), mark)).toBe(null);
  });
  it('is left alone in a text field, where it would bring up a keyboard', () => {
    const search = { ...button('Search', true), matches: () => true };
    expect(focusMark(main([search]), doc(search))).toBe(null);
  });
  it('is left alone where a pointer put it, but not a controller', () => {
    const els = [button('Hades')];
    expect(focusMark(main(els), doc(els[0]))).toBe(null);
    expect(focusMark(main(els), doc(els[0], 'pad'))).toMatchObject({ label: 'Hades' });
  });
});

describe('putBack', () => {
  // A page that is not all there yet: it scrolls as far as it is long.
  function setUp(place) {
    let long = 200, top = 0, resized;
    const on = {};
    const main = { style: {}, children: [{}], querySelectorAll: () => [], get scrollTop() { return top; }, set scrollTop(v) { top = Math.min(v, long); } };
    const win = { ResizeObserver: class { constructor(fn) { resized = fn; } observe() {} disconnect() { resized = () => {}; } }, addEventListener: (t, f) => (on[t] = f), removeEventListener: (t) => delete on[t] };
    putBack(main, place, { win });
    return { main, on, grow: (n) => { long = n; resized(); } };
  }
  it('holds on until the page is long enough', () => {
    const { main, grow } = setUp({ scroll: 900, focus: null });
    expect(main.scrollTop).toBe(200);
    grow(600);
    grow(2000);
    expect(main.scrollTop).toBe(900);
  });
  it('does not give up on a page that is slow to fill in', () => {
    vi.useFakeTimers();
    const { main, grow } = setUp({ scroll: 900, focus: null });
    vi.advanceTimersByTime(1500);
    grow(2000);
    expect(main.scrollTop).toBe(900);
    vi.advanceTimersByTime(600); // there, and quiet: it is let go
    main.scrollTop = 40;
    grow(2100);
    expect(main.scrollTop).toBe(40);
    vi.useRealTimers();
  });
  it('gives up on a page that has become shorter', () => {
    vi.useFakeTimers();
    const { main, on, grow } = setUp({ scroll: 900, focus: null });
    vi.advanceTimersByTime(3100);
    grow(2000);
    expect(main.scrollTop).toBe(200);
    expect(on).toEqual({});
    vi.useRealTimers();
  });
  it('lets go as soon as someone scrolls', () => {
    const { main, on, grow } = setUp({ scroll: 900, focus: null });
    on.wheel();
    grow(2000);
    expect(main.scrollTop).toBe(200);
    expect(on).toEqual({});
  });
});
