<script>
  // A slanted wall of your games' covers, its rows drifting past each other.
  // One cover after another lights up, with its name and how long you have
  // played it.
  import { onDestroy, onMount } from 'svelte';
  import { cubicOut } from 'svelte/easing';
  import { fade } from 'svelte/transition';
  import { wallRows, nextLit, playedWords, PITCH, DRIFT, LIT_FOR } from '../../../lib/aboutpage.js';
  import { gated } from '../../../lib/motion.js';
  import { t } from '../../../lib/i18n.js';

  /** [{id, name, ms, url}], five or more. */
  export let covers = [];
  export let moving = true;

  $: count = covers.length;
  $: rows = wallRows(count);

  // The row that is seen whole is the one whose covers light up.
  const LIT_ROW = 1;
  let row;
  let lit = null; // {i, spots, turn}
  const before = [];
  function light() {
    const drifted = -new DOMMatrixReadOnly(getComputedStyle(row).transform).m41;
    const { first, copies } = rows[LIT_ROW];
    const next = nextLit({ offset: drifted, count, copies, first, lit: before });
    before.push(next.i);
    lit = { ...next, turn: before.length };
  }

  let timers = [];
  function run(on) {
    timers.forEach(clearTimeout);
    timers = [];
    if (!on) return;
    // Lit for a while, then a breath with none lit.
    const turn = () => {
      light();
      timers = [setTimeout(() => (lit = null), LIT_FOR * 1000), setTimeout(turn, LIT_FOR * 1000 + 400)];
    };
    timers = [setTimeout(turn, lit ? 600 : 300)];
  }
  let mounted = false;
  $: if (mounted) run(moving);
  onMount(() => {
    mounted = true;
    if (!moving) light();
  });
  onDestroy(() => run(false));

  const come = gated((node, { duration }) => ({ duration, easing: cubicOut, css: (p) => `opacity: ${p}; transform: scale(${1 + 0.22 * p});` }));
  const show = gated(fade);
</script>

<div class="wall" class:held={!moving} role="img" aria-label={$t('settings.about.wallAlt')}>
  <div class="stage">
    <div class="plane">
      {#each rows as r, n}
        <div class="row" class:back={r.back} class:above={n === LIT_ROW} style="top: {n * 158 - 40}px; --long: {count * PITCH}px; --time: {(count * PITCH) / DRIFT}s">
          {#if n === LIT_ROW}
            <span bind:this={row} class="drift">
              <span class="covers">{#each Array(count * r.copies) as _, k}<img src={covers[(r.first + k) % count].url} alt="" draggable="false" />{/each}</span>
              {#each lit ? lit.spots : [] as spot (lit.turn + ':' + spot)}
                <img class="lit" style:left="{spot * PITCH}px" src={covers[lit.i].url} alt="" draggable="false" in:come={{ duration: 600 }} out:come={{ duration: 450 }} />
              {/each}
            </span>
          {:else}
            <span class="drift">
              <span class="covers">{#each Array(count * r.copies) as _, k}<img src={covers[(r.first + k) % count].url} alt="" draggable="false" />{/each}</span>
            </span>
          {/if}
        </div>
      {/each}
    </div>
  </div>
  <div class="shade"></div>
  {#each lit ? [lit] : [] as l (l.turn)}
    <p in:show={{ duration: 300, delay: 200 }} out:show={{ duration: 300 }}>
      <b>{covers[l.i].name}</b><span>{playedWords(covers[l.i].ms, $t)}</span>
    </p>
  {/each}
</div>

<style>
  .wall {
    position: absolute;
    inset: 0;
    overflow: hidden;
    background: #0a0a0c;
  }
  /* Drawn 330 high, and as much smaller as the picture is. */
  .stage {
    position: absolute;
    left: 0;
    top: 0;
    width: calc(100% / var(--u));
    height: 330px;
    transform: scale(var(--u));
    transform-origin: 0 0;
  }
  .plane {
    position: absolute;
    left: -130px;
    top: -52px;
    width: max(1100px, calc(100% + 274px));
    height: 560px;
    transform: rotate(-11deg) skewX(-9deg);
  }
  .row {
    position: absolute;
    left: 0;
    height: 144px;
  }
  .above {
    z-index: 1;
  }
  .drift {
    position: absolute;
    left: 0;
    top: 0;
    animation: drift var(--time) linear infinite;
  }
  .back .drift {
    animation-direction: reverse;
  }
  .held .drift {
    animation-play-state: paused;
  }
  @keyframes drift {
    to {
      transform: translateX(calc(-1 * var(--long)));
    }
  }
  .covers {
    display: flex;
    gap: 14px;
    opacity: 0.42;
  }
  img {
    display: block;
    flex: none;
    width: 96px;
    height: 144px;
    object-fit: cover;
    border-radius: calc(7px * var(--round, 1));
    background: #1d1d24;
  }
  .lit {
    position: absolute;
    top: 0;
    transform: scale(1.22);
    box-shadow:
      0 0 0 2px rgba(255, 255, 255, 0.75),
      0 14px 34px rgba(0, 0, 0, 0.7);
  }
  .shade {
    position: absolute;
    inset: 0;
    background: linear-gradient(180deg, rgba(10, 10, 12, 0.72) 0, transparent 32%, transparent 58%, var(--picture-end) 100%);
  }
  p {
    position: absolute;
    left: var(--side);
    right: calc(var(--qr) + var(--side) + 14px);
    bottom: calc(18px * var(--u));
    display: flex;
    align-items: baseline;
    gap: 9px;
    white-space: nowrap;
  }
  b {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: var(--text-lg);
    font-weight: 650;
  }
  p span {
    flex: none;
    font-size: var(--text-md);
    color: #c9c8d2;
  }
</style>
