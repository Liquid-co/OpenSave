<script>
  // The covers of your games going by. The one in the middle faces you, in the
  // light of its own colour, with its name and how long you have played it;
  // after a moment the row moves on by one.
  import { onDestroy } from 'svelte';
  import { fly } from 'svelte/transition';
  import { seatsAt, seatTransform, playedWords } from '../../../lib/aboutpage.js';
  import { coverTint } from '../../../lib/covertint.js';
  import { gated } from '../../../lib/motion.js';
  import { t } from '../../../lib/i18n.js';

  /** [{id, name, ms, src, url}], five or more. */
  export let covers = [];
  export let moving = true;

  let step = 0;
  let timer;
  $: run(moving);
  function run(on) {
    clearInterval(timer);
    if (on) timer = setInterval(() => (step += 1), 2600);
  }
  onDestroy(() => clearInterval(timer));

  $: seats = seatsAt(step, covers.length);
  $: middle = covers[seats.find((s) => !s.seat).i];

  let tints = {};
  $: covers.forEach(async (c) => (tints[c.id] = await coverTint(c.src)));

  const slide = gated(fly);
</script>

<div class="flow" role="img" aria-label={$t('settings.about.flowAlt')}>
  <div class="stage">
    {#each covers as c (c.id)}
      <i class="light" class:on={c === middle} style:--c={tints[c.id]}></i>
    {/each}
    <div class="row">
      {#each seats as s (s.at)}
        <div class="cover" class:unseen={s.unseen} style:transform={seatTransform(s.seat)}><img src={covers[s.i].url} alt="" draggable="false" /></div>
      {/each}
    </div>
  </div>
  <div class="shade"></div>
  {#key step}
    <p in:slide={{ y: 6, duration: 320, delay: 420 }} out:slide={{ y: -6, duration: 240 }}>
      <b>{middle.name}</b><span>{playedWords(middle.ms, $t)}</span>
    </p>
  {/key}
</div>

<style>
  .flow {
    position: absolute;
    inset: 0;
    overflow: hidden;
    /* The line the middle cover stands on, left of the QR code. */
    --middle: 41%;
  }
  /* Drawn 330 high, and as much smaller as the picture is. */
  .stage {
    position: absolute;
    left: var(--middle);
    top: calc(-1 * var(--lift));
    transform: scale(var(--u));
    transform-origin: 0 0;
  }
  .light {
    position: absolute;
    left: -430px;
    top: -150px;
    width: 860px;
    height: 560px;
    background: radial-gradient(closest-side, var(--c, #55555f), transparent);
    opacity: 0;
    transition: opacity 1s ease;
  }
  .light.on {
    opacity: 0.8;
  }
  .row {
    position: absolute;
    top: 158px;
    perspective: 900px;
    transform-style: preserve-3d;
  }
  .cover {
    position: absolute;
    left: -64px;
    top: -96px;
    width: 128px;
    height: 192px;
    border-radius: calc(7px * var(--round, 1));
    overflow: hidden;
    background: #1d1d24;
    box-shadow: 0 12px 26px rgba(0, 0, 0, 0.5);
    transition:
      transform 1s cubic-bezier(0.45, 0, 0.15, 1),
      opacity 0.7s ease;
  }
  .cover::after {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: inherit;
    box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.14);
  }
  .unseen {
    opacity: 0;
  }
  img {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .shade {
    position: absolute;
    inset: 0;
    background: linear-gradient(180deg, rgba(12, 12, 13, 0.5) 0, rgba(12, 12, 13, 0.2) 40%, rgba(12, 12, 13, 0.35) 70%, var(--picture-end) 100%);
  }
  p {
    position: absolute;
    left: 0;
    width: calc(2 * var(--middle));
    /* Under the covers, and short of the QR code beside it. */
    bottom: calc(28px * var(--u) - 0.5 * var(--lift));
    padding: 0 calc(2 * var(--middle) + var(--qr) + var(--side) + 14px - 100%);
    display: flex;
    align-items: baseline;
    justify-content: center;
    gap: 9px;
    white-space: nowrap;
  }
  b {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: var(--text-base);
    font-weight: 650;
  }
  span {
    flex: none;
    font-size: var(--text-md);
    color: #c9c8d2;
  }
</style>
