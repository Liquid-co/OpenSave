// Where each toast sits in the stack (components/Toasts.svelte).
//
// Collapsed, the newest is in front and each older one is a step behind it:
// a little smaller, a little further back, so only its edge shows past the
// one in front. Past the third, they wait out of sight.
//
// Open, they stand in a column, newest nearest the edge: all of them, or only
// the first `column`, with the older ones a step behind the last of those as
// they are behind the front one in a stack (which is a column of one).
//
// Toasts are all one height (STACK.height); `heights` (id -> px) can say
// otherwise for one, which the tests use. `order` is newest first. y grows away from the edge the toasts sit on: up
// from the bottom of the page, or down from the top of the window.

export const STACK = Object.freeze({ peek: 15, shrink: 0.05, layers: 3, gap: 8, height: 60, column: 3 });

export function stackPlaces(order, heights, { column = 1, opt = STACK } = {}) {
  const h = (id) => heights[id] ?? opt.height;
  const places = {};
  if (!order.length) return { places, height: 0 };
  const last = Math.min(Math.max(column, 1), order.length) - 1;
  let y = 0;
  order.slice(0, last + 1).forEach((t, i) => {
    if (i) y += h(order[i - 1].id) + opt.gap;
    places[t.id] = { y, scale: 1, shown: true, height: h(t.id), depth: 0 };
  });
  const front = h(order[last].id);
  order.slice(last + 1).forEach((t, i) => {
    const depth = Math.min(i + 1, opt.layers);
    places[t.id] = {
      y: y + opt.peek * depth,
      scale: 1 - opt.shrink * depth,
      shown: i + 1 < opt.layers,
      height: front,
      depth
    };
  });
  return { places, height: y + front + opt.peek * Math.min(order.length - 1 - last, opt.layers - 1) };
}

/** How many of `count` toasts can stand in a column in `room` px, the rest
 *  behind the last of them: no more than STACK.column, and always one. */
export function columnFor(count, room, opt = STACK) {
  const order = Array.from({ length: count }, (_, id) => ({ id }));
  let n = Math.min(count, opt.column);
  while (n > 1 && stackPlaces(order, {}, { column: n, opt }).height > room) n--;
  return Math.max(n, 1);
}
