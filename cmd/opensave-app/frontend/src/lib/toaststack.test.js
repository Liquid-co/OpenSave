import { describe, it, expect } from 'vitest';
import { stackPlaces, columnFor, STACK } from './toaststack.js';

const order = (...ids) => ids.map((id) => ({ id }));

describe('stackPlaces', () => {
  it('puts each older toast a step behind the newest, cut to its height', () => {
    const { places, height } = stackPlaces(order('c', 'b', 'a'), { c: 60, b: 90, a: 40 });
    expect(places.c).toMatchObject({ y: 0, scale: 1, shown: true, height: 60, depth: 0 });
    expect(places.b).toMatchObject({ y: STACK.peek, shown: true, height: 60, depth: 1 });
    expect(places.a).toMatchObject({ y: STACK.peek * 2, shown: true, height: 60, depth: 2 });
    expect(places.b.scale).toBeLessThan(1);
    expect(places.a.scale).toBeLessThan(places.b.scale);
    expect(height).toBe(60 + STACK.peek * 2);
  });

  it('keeps those past the third out of sight, without growing the stack', () => {
    const { places, height } = stackPlaces(order('e', 'd', 'c', 'b', 'a'), {});
    expect(['e', 'd', 'c', 'b', 'a'].map((id) => places[id].shown)).toEqual([true, true, true, false, false]);
    expect(height).toBe(STACK.height + STACK.peek * 2);
  });

  it('stands them in a column when open, each at its own height', () => {
    const { places, height } = stackPlaces(order('c', 'b', 'a'), { c: 60, b: 90, a: 40 }, { column: 3 });
    expect(places.c).toMatchObject({ y: 0, scale: 1, height: 60 });
    expect(places.b).toMatchObject({ y: 60 + STACK.gap, scale: 1, height: 90 });
    expect(places.a).toMatchObject({ y: 60 + 90 + 2 * STACK.gap, height: 40 });
    expect(height).toBe(60 + 90 + 40 + 2 * STACK.gap);
  });

  it('has nothing to open with one toast, and no height with none', () => {
    expect(stackPlaces(order('a'), { a: 70 }, { column: 3 })).toEqual({
      places: { a: { y: 0, scale: 1, shown: true, height: 70, depth: 0 } },
      height: 70
    });
    expect(stackPlaces([], {})).toEqual({ places: {}, height: 0 });
  });

  it('stands the newest few in a column, the older ones behind the last of them', () => {
    const { places, height } = stackPlaces(order('e', 'd', 'c', 'b', 'a'), {}, { column: 2 });
    const second = STACK.height + STACK.gap;
    expect(places.e).toMatchObject({ y: 0, scale: 1, shown: true, depth: 0 });
    expect(places.d).toMatchObject({ y: second, scale: 1, shown: true, depth: 0 });
    expect(places.c).toMatchObject({ y: second + STACK.peek, shown: true, depth: 1 });
    expect(places.b).toMatchObject({ y: second + STACK.peek * 2, shown: true, depth: 2 });
    expect(places.a).toMatchObject({ shown: false });
    expect(height).toBe(second + STACK.height + STACK.peek * 2);
  });
});

describe('columnFor', () => {
  it('stands as many as there is room for, up to three', () => {
    expect([0, 1, 2, 3, 4, 9].map((n) => columnFor(n, 2000))).toEqual([1, 1, 2, 3, 3, 3]);
    expect(columnFor(2, 128)).toBe(2);
    expect(columnFor(2, 127)).toBe(1);
    expect(columnFor(3, 196)).toBe(3);
    // Two, and the edge of the third behind the second.
    expect(columnFor(3, 195)).toBe(2);
    expect(columnFor(3, 142)).toBe(1);
  });
  it('always has one, however little room there is', () => {
    expect(columnFor(3, 0)).toBe(1);
    expect(columnFor(3, -200)).toBe(1);
  });
});
