// The brick game over the About page. The OpenSave logo is the level: a ball
// breaks it, the ball is missed, and a save disk falls in and brings it all
// back. It plays itself, a little differently each time.
//
// Everything is counted in cells, as on an old console: COLS across and ROWS
// down, the top left one at 0, 0. What the game looks like at a moment is
// plain data; views/settings/about/BrickGame.svelte draws it.

export const COLS = 76;
export const ROWS = 48;
/** The row the ceiling is in; the walls go down from it, out of sight. */
export const CEILING = 9;
/** The row the paddle is in. */
export const FLOOR = 44;
const RIGHT = COLS - 1; // the walls stand at 0 and here
const MIDDLE = 37;

const LOGO = `
.######.....######..
.######....########.
##....##...##....##.
##....##...##.......
##....##...##.......
##....##...######...
##....##.....######.
##....##.........##.
##....##.........##.
##....##...##....##.
.######....########.
.######.....######..`.trim().split('\n');
export const DISK = `
vvvvwwwwwwwvvv..
vvvvwwwdwwwvvvv.
vvvvwwwdwwwvvvvv
vvvvwwwdwwwvvvvv
vvvvwwwwwwwvvvvv
vvvvvvvvvvvvvvvv
vvvvvvvvvvvvvvvv
vvllllllllllllvv
vvlaaaaaaaaallvv
vvllllllllllllvv
vvlaaaaaalllllvv
vvllllllllllllvv
vvlaaaaaaaalllvv
vvllllllllllllvv`.trim().split('\n');
/** Where the disk comes to rest. */
export const DISK_AT = { x: MIDDLE - 8, y: 19 };

/** A brick is two cells wide and two high. */
export const BRICK = 2;
export const LOGO_ROWS = LOGO.length;
const LOGO_AT = { x: 18, y: 13 };
const LOGO_COLS = 20;
const key = (bx, by) => by * LOGO_COLS + bx;
/** Every brick of the level: its number, and the cell its top left is in. */
export const BRICKS = LOGO.flatMap((row, by) => [...row].flatMap((c, bx) => (c === '#' ? [{ id: key(bx, by), row: by, x: LOGO_AT.x + bx * BRICK, y: LOGO_AT.y + by * BRICK, bx, by }] : [])));
const byId = new Map(BRICKS.map((b) => [b.id, b]));

const TICK = 30;
const RETURNS = 7; // how often the paddle meets the ball before it misses
const LONG = 400; // ticks after which it misses the next one in any case
const LONGEST = 2000; // ticks a round may take, should a ball ever get caught

/** The brick at a place, if it is still there. */
function brickAt(live, x, y) {
  const bx = Math.floor((Math.round(x) - LOGO_AT.x) / BRICK);
  const by = Math.floor((Math.round(y) - LOGO_AT.y) / BRICK);
  if (bx < 0 || bx >= LOGO_COLS || by < 0) return null;
  const id = key(bx, by);
  return live.has(id) ? byId.get(id) : null;
}

const clamp = (v, least, most) => Math.max(least, Math.min(most, v));

/**
 * A game: `live` the bricks standing, `ball` and where it has just been
 * (`trail`), the `paddle`'s middle, the `dust` of broken bricks, and the
 * `disk` while it is there ({up, glow, left}). tick() moves it on and says
 * for how many milliseconds that is how it looks.
 */
export function createBrickGame(random = Math.random) {
  const g = { live: new Set(byId.keys()), ball: { x: MIDDLE, y: FLOOR - 1 }, trail: [], paddle: MIDDLE, dust: [], disk: null };

  function* round() {
    // Served from the middle of the paddle, to one side or the other.
    const side = random() < 0.5 ? -1 : 1;
    let angle = -Math.PI / 2 + side * (0.3 + random() * 0.2);
    let speed = 1.7;
    let vx = speed * Math.cos(angle);
    let vy = speed * Math.sin(angle);
    let { x, y } = g.ball;
    let returns = 0;
    const hit = (b) => {
      // The brick, and those beside it.
      for (const [i, j] of [[0, 0], [1, 0], [-1, 0], [0, 1], [0, -1]]) {
        const q = byId.get(key(b.bx + i, b.by + j));
        if (!q || Math.abs(q.bx - b.bx) > 1 || !g.live.delete(q.id)) continue;
        for (let n = 0; n < BRICK * BRICK; n++) g.dust.push({ x: q.x + (n % BRICK), y: q.y + Math.floor(n / BRICK), row: q.row, vx: random() * 1.2 - 0.6, vy: random() * 0.9 - 0.8, age: 0 });
      }
    };
    for (let n = 0; n < LONGEST && y <= ROWS + 1; n++) {
      const missing = returns >= RETURNS || n > LONG;
      // In thirds, so it never steps over a brick.
      for (let third = 0; third < 3; third++) {
        let nx = x + vx / 3;
        if (nx <= 1 || nx >= RIGHT - 1) {
          vx = -vx;
          nx = x;
        }
        const beside = brickAt(g.live, nx, y);
        if (beside) {
          vx = -vx;
          nx = x;
          hit(beside);
        }
        x = nx;
        let ny = y + vy / 3;
        if (ny <= CEILING + 1) {
          vy = Math.abs(vy);
          ny = y;
        }
        const above = brickAt(g.live, x, ny);
        if (above) {
          vy = -vy;
          ny = y;
          hit(above);
        }
        y = ny;
        if (vy > 0 && y >= FLOOR - 1 && y < FLOOR + 0.6 && Math.abs(x - g.paddle) <= 6 && !missing) {
          // Sent back at a brick still standing, a little faster.
          returns++;
          const left = [...g.live];
          const aim = left.length ? byId.get(left[Math.floor(random() * left.length)]).x : MIDDLE;
          angle = Math.atan2(-9, clamp(aim - x, -26, 26));
          speed = Math.min(2.3, speed + 0.06);
          vx = speed * Math.cos(angle);
          vy = speed * Math.sin(angle);
          y = FLOOR - 1;
        }
      }
      // The paddle is under the ball, until the one it goes the wrong way for.
      const goal = missing ? x + (x < MIDDLE ? 13 : -13) : x;
      const quick = missing ? 0.8 : 1.6;
      g.paddle = clamp(g.paddle + clamp(goal - g.paddle, -quick, quick), 6, RIGHT - 6);
      g.trail = [...g.trail, g.ball].slice(-3);
      g.ball = { x, y };
      for (const d of g.dust) {
        d.x += d.vx;
        d.vy += 0.09;
        d.y += d.vy;
        d.age += 0.055;
      }
      g.dust = g.dust.filter((d) => d.age < 1);
      yield TICK;
    }
  }

  function* bringBack() {
    g.ball = null;
    g.trail = [];
    g.dust = [];
    yield 420;
    const eased = (p) => p * p * (3 - 2 * p);
    for (let n = 0; n < 9; n++) {
      g.disk = { up: Math.floor(34 * (1 - eased(n / 8))), glow: 0, left: 1 };
      yield TICK;
    }
    yield 260;
    for (const glow of [0.75, 0.3, 0]) {
      g.disk = { up: 0, glow, left: 1 };
      yield 60;
    }
    // The level is back, from the middle out.
    const from = g.paddle;
    for (let n = 0; n < 20; n++) {
      for (const b of BRICKS) if (Math.hypot(b.bx - 9.5, (b.by - 5.5) * 1.2) < n * 0.72) g.live.add(b.id);
      g.paddle = from + (MIDDLE - from) * eased(n / 19);
      g.disk = n < 11 ? { up: 0, glow: n / 14, left: 1 - n / 11 } : null;
      yield 34;
    }
    for (const b of BRICKS) g.live.add(b.id);
    g.paddle = MIDDLE;
    g.ball = { x: MIDDLE, y: FLOOR - 1 };
  }

  function* play() {
    for (;;) {
      yield 700;
      yield* round();
      yield* bringBack();
    }
  }
  const playing = play();
  g.tick = () => playing.next().value;
  return g;
}
