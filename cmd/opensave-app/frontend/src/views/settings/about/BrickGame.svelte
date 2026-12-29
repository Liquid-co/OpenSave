<script>
  // The brick game (lib/brickgame.js), drawn: every cell a square of whole
  // screen pixels, so it stays sharp at any size. It takes the app's accent
  // colour, whichever it is.
  import { onMount } from 'svelte';
  import { createBrickGame, BRICKS, BRICK, COLS, ROWS, CEILING, FLOOR, LOGO_ROWS, DISK, DISK_AT } from '../../../lib/brickgame.js';
  import { pageZoom } from '../../../lib/pagesize.js';
  import { t } from '../../../lib/i18n.js';

  export let moving = true;

  const game = createBrickGame();
  let canvas;
  let height = 0; // the picture's
  let cell = 0; // of screen pixels

  // How many screen pixels a cell is: the whole number nearest a 47th of the
  // picture's height, as long as the paddle, near the bottom, is still in it.
  function fit() {
    if (!canvas || !height) return;
    const scale = (globalThis.devicePixelRatio || 1) * pageZoom();
    let c = Math.max(2, Math.round((height * scale) / 47));
    if ((FLOOR + 2) * c > height * scale) c = Math.max(2, c - 1);
    if (c !== cell) {
      cell = c;
      canvas.width = COLS * c;
      canvas.height = ROWS * c;
    }
    canvas.style.width = `${(COLS * c) / scale}px`;
    canvas.style.height = `${(ROWS * c) / scale}px`;
    draw();
  }
  $: height, canvas, fit();

  const mix = (a, b, p) => `rgb(${a.map((v, i) => Math.round(v + (b[i] - v) * p)).join(', ')})`;
  const WHITE = [255, 255, 255];
  function coloursOf(accent) {
    const pale = accent.map((v) => v + (255 - v) * 0.26);
    return {
      wall: mix([40, 40, 44], accent, 0.18),
      ball: '#ffd23f',
      rows: Array.from({ length: LOGO_ROWS }, (_, y) => mix(WHITE, pale, y / (LOGO_ROWS + 1))),
      paddle: mix(accent, WHITE, 0.55),
      ends: mix(accent, WHITE, 0),
      disk: (c, glow) => mix({ v: accent, w: WHITE, d: accent.map((v) => v * 0.42), l: accent.map((v) => v + (255 - v) * 0.87), a: accent.map((v) => v + (225 - v) * 0.5) }[c], WHITE, glow)
    };
  }
  let colours = coloursOf([138, 99, 244]);

  function draw() {
    const pen = canvas?.getContext('2d');
    if (!pen || !cell) return;
    const size = cell - Math.max(1, Math.round(cell / 8));
    const put = (x, y) => pen.fillRect(Math.round(x) * cell, Math.round(y) * cell, size, size);
    pen.globalAlpha = 1;
    pen.clearRect(0, 0, canvas.width, canvas.height);
    pen.fillStyle = colours.wall;
    for (let x = 0; x < COLS; x++) put(x, CEILING);
    for (let y = CEILING + 1; y < ROWS; y++) {
      put(0, y);
      put(COLS - 1, y);
    }
    for (const b of BRICKS) {
      if (!game.live.has(b.id)) continue;
      pen.fillStyle = colours.rows[b.row];
      for (let n = 0; n < BRICK * BRICK; n++) put(b.x + (n % BRICK), b.y + Math.floor(n / BRICK));
    }
    for (const d of game.dust) {
      pen.globalAlpha = 1 - d.age;
      pen.fillStyle = colours.rows[d.row];
      put(d.x, d.y);
    }
    pen.fillStyle = colours.ball;
    game.trail.forEach((p, n) => {
      pen.globalAlpha = (0.6 * (n + 1)) / 4;
      put(p.x, p.y);
    });
    pen.globalAlpha = 1;
    for (let i = -5; i <= 5; i++) {
      pen.fillStyle = Math.abs(i) > 3 ? colours.ends : colours.paddle;
      put(Math.round(game.paddle) + i, FLOOR);
    }
    if (game.ball) {
      pen.fillStyle = colours.ball;
      put(game.ball.x, game.ball.y);
    }
    if (game.disk) {
      const { up, glow, left } = game.disk;
      pen.globalAlpha = left;
      DISK.forEach((line, y) => {
        for (let x = 0; x < line.length; x++) {
          if (line[x] === '.') continue;
          pen.fillStyle = colours.disk(line[x], glow);
          put(DISK_AT.x + x, DISK_AT.y + y - up);
        }
      });
      pen.globalAlpha = 1;
    }
  }

  // Each moment stays for as long as the game says, and is drawn once.
  let timer;
  let frame;
  let due = 0;
  function run(on) {
    clearTimeout(timer);
    cancelAnimationFrame(frame);
    if (!on) return;
    due = performance.now();
    const next = () => {
      const now = performance.now();
      if (now - due > 200) due = now; // the window was hidden: on from here
      due += game.tick();
      draw();
      timer = setTimeout(() => (frame = requestAnimationFrame(next)), Math.max(0, due - performance.now() - 8));
    };
    next();
  }
  let mounted = false;
  $: if (mounted) run(moving);
  onMount(() => {
    const accent = getComputedStyle(document.documentElement).getPropertyValue('--accent-rgb').split(',').map(Number);
    if (accent.length === 3 && accent.every((v) => v >= 0)) colours = coloursOf(accent);
    mounted = true;
    draw();
    return () => run(false);
  });
</script>

<svelte:window on:resize={fit} />

<div class="game" role="img" aria-label={$t('settings.about.bricksAlt')} bind:clientHeight={height}>
  <canvas bind:this={canvas}></canvas>
</div>

<style>
  .game {
    position: absolute;
    inset: 0;
    overflow: hidden;
    background:
      radial-gradient(calc(560px * var(--u)) calc(260px * var(--u)) at calc(var(--side) + 266px * var(--u)) 100%, rgba(var(--accent-rgb), 0.13), transparent 72%),
      #0f0e15;
  }
  canvas {
    position: absolute;
    left: var(--side);
    top: 0;
  }
</style>
