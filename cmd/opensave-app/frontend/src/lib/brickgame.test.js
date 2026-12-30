import { describe, it, expect } from 'vitest';
import { createBrickGame, BRICKS, BRICK, COLS, ROWS, CEILING, FLOOR } from './brickgame.js';

/** The same numbers every time: a game that can be looked at again. */
function seeded(seed) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/** One round, from the ball on the paddle to the level being back. */
function round(seed) {
  const g = createBrickGame(seeded(seed));
  const seen = { ms: g.tick(), fewest: g.live.size, out: 0, ticks: 0, missed: false };
  while (seen.ticks < 2000) {
    const wait = g.tick();
    if (wait === 700) break;
    seen.ms += wait;
    seen.ticks++;
    seen.fewest = Math.min(seen.fewest, g.live.size);
    if (g.ball && g.ball.y > FLOOR + 1) seen.missed = true;
    const inside = (p) => p.x > 0 && p.x < COLS - 1 && p.y > CEILING;
    if (g.ball && !inside(g.ball)) seen.out++;
    if (g.paddle < 6 || g.paddle > COLS - 7) seen.out++;
  }
  return { g, ...seen };
}

describe('the brick game', () => {
  it('starts with the whole logo, inside the walls', () => {
    expect(BRICKS.length).toBe(112);
    expect(new Set(BRICKS.map((b) => b.id)).size).toBe(BRICKS.length);
    for (const b of BRICKS) {
      expect(b.x).toBeGreaterThan(1);
      expect(b.x + BRICK).toBeLessThan(COLS - 1);
      expect(b.y).toBeGreaterThan(CEILING);
      expect(b.y + BRICK).toBeLessThan(FLOOR);
    }
    const g = createBrickGame(seeded(1));
    expect(g.live.size).toBe(BRICKS.length);
    expect(g.ball).toEqual({ x: 37, y: FLOOR - 1 });
  });

  it('breaks the logo, loses the ball and brings the logo back, every time', () => {
    for (let seed = 1; seed <= 300; seed++) {
      const r = round(seed);
      expect(r.ticks, `seed ${seed} never ends`).toBeLessThan(2000);
      expect(r.out, `seed ${seed} leaves the field`).toBe(0);
      expect(r.missed, `seed ${seed} never loses the ball`).toBe(true);
      expect(r.g.live.size).toBe(BRICKS.length);
      expect(r.g.ball).toEqual({ x: 37, y: FLOOR - 1 });
      expect(r.g.disk).toBe(null);
      expect(r.g.dust).toEqual([]);
    }
  });

  it('breaks enough of it to be worth watching, in a round of 5 to 25 seconds', () => {
    const rounds = Array.from({ length: 300 }, (_, n) => round(n + 1));
    const broken = rounds.map((r) => BRICKS.length - r.fewest).sort((a, b) => a - b);
    expect(broken[0]).toBeGreaterThan(8);
    expect(broken[150]).toBeGreaterThan(30);
    for (const r of rounds) {
      expect(r.ms).toBeGreaterThan(5000);
      expect(r.ms).toBeLessThan(25000);
    }
  });

  it('is another game each time', () => {
    const path = (seed) => {
      const g = createBrickGame(seeded(seed));
      for (let n = 0; n < 200; n++) g.tick();
      return [...g.live].join();
    };
    expect(path(1)).toBe(path(1));
    expect(new Set([1, 2, 3, 4, 5].map(path)).size).toBe(5);
  });

  it('goes on round after round', () => {
    const g = createBrickGame(seeded(7));
    let rounds = 0;
    for (let n = 0; n < 5000; n++) if (g.tick() === 700) rounds++;
    expect(rounds).toBeGreaterThan(5);
    expect(g.live.size).toBeLessThanOrEqual(BRICKS.length);
  });
});
