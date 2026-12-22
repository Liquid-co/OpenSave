<script>
  // The top of Backups: where backups go, and how many games have the save
  // they are at now in the cloud, on a calm left half; a slanted wall of your
  // own covers fades in from there to the right.
  // "Safe" means exactly that: the snapshot this PC's save is at is up there
  // (lib/backupsview.js, gameState).
  //
  // Motion: the wall slides in from the right and drifts, the words arrive
  // when what they say changes, the count of safe games counts as uploads
  // finish, and a line along the bottom fills while Back up now runs.
  import { createEventDispatcher, onDestroy } from 'svelte';
  import { tweened } from 'svelte/motion';
  import { cubicOut } from 'svelte/easing';
  import { fade } from 'svelte/transition';
  import { get } from 'svelte/store';
  import { arrive, gated, motionOn } from '../../lib/motion.js';
  import ArrowUp from 'lucide-svelte/icons/arrow-up';
  import RotateCw from 'lucide-svelte/icons/rotate-cw';
  import Power from 'lucide-svelte/icons/power';
  import { providerById, isEmail, isOAuth } from '../../lib/cloudproviders.js';
  import { backupSummary, coverWall } from '../../lib/backupsview.js';
  import { timeAgoParts } from '../../lib/timeago.js';
  import { gameCover } from '../../lib/api.js';
  import { t } from '../../lib/i18n.js';
  import ProviderIcon from '../cloud/ProviderIcon.svelte';
  import CoverImage from '../../components/CoverImage.svelte';
  import DefaultCover from '../../components/ui/DefaultCover.svelte';

  export let config;
  export let games = [];
  /** The tracked games, for the wall of covers. */
  export let tracked = [];
  export let on = true;
  export let reading = false;
  export let readError = '';
  /** { gameId, name, done, total } while uploads run. */
  export let uploading = null;
  /** The cloud has been read at least once. */
  export let loaded = false;
  /** False for a web address, which takes copies but cannot list them. */
  export let listable = true;

  const dispatch = createEventDispatcher();

  $: provider = providerById(config.provider);
  $: where = isOAuth(config.provider)
    ? isEmail(config.tokens?.userEmail)
      ? config.tokens.userEmail
      : ''
    : config.url;
  $: sum = backupSummary(games);
  const leave = gated(fade);

  // The count of safe games, counting to its new value when it changes. The
  // first value is shown as it is: a count is news only when it moves.
  const safeShown = tweened(0, { duration: 0 });
  let counted = false;
  $: if (loaded) {
    safeShown.set(sum.safe, { duration: counted && get(motionOn) ? 650 : 0, easing: cubicOut });
    counted = true;
  }
  $: safeNow = Math.round($safeShown);

  let now = Date.now();
  const tick = setInterval(() => (now = Date.now()), 60_000);
  onDestroy(() => clearInterval(tick));
  $: ago = (ms) => {
    const p = timeAgoParts(new Date(ms).toISOString(), now);
    if (p.kind === 'invalid') return p.text;
    const { kind, ...params } = p;
    return $t('timeAgo.' + kind, params);
  };

  $: headline = !on
    ? $t('backups.hero.off')
    : !listable
      ? $t('backups.hero.webhook')
      : readError
      ? $t('backups.hero.cantReach', { provider: $t('cloud.provider.' + config.provider) })
      : !loaded
        ? $t('backups.hero.reading')
        : sum.tracked === 0
          ? $t('backups.hero.noneTracked')
          : safeNow >= sum.tracked
            ? $t('backups.hero.allSafe', { n: sum.tracked })
            : $t('backups.hero.someSafe', { safe: safeNow, n: sum.tracked });

  // What the words are about; they arrive again only when this changes.
  $: phase = !on ? 'off' : !listable ? 'hook' : readError ? 'error' : !loaded ? 'reading' : 'ready';

  $: sub = !on
    ? $t('backups.hero.offSub')
    : !listable
      ? $t('backups.hero.webhookSub')
      : readError
      ? readError
      : !loaded
        ? ''
        : [
            sum.lastMs ? $t('backups.hero.last', { ago: ago(sum.lastMs) }) : sum.tracked ? $t('backups.hero.nothingYet') : '',
            sum.waiting.length === 1
              ? $t('backups.hero.oneWaiting', { game: sum.waiting[0] })
              : sum.waiting.length > 1
                ? $t('backups.hero.manyWaiting', { n: sum.waiting.length })
                : ''
          ]
            .filter(Boolean)
            .join(' ');

  // The wall: as many covers across as its part of the header has room for,
  // and enough rows to reach the bottom wherever its tilt and drift take it.
  const GAP = 12;
  let room = 0;
  let tall = 0;
  $: wide = room * 0.62;
  $: across = Math.min(8, Math.max(4, Math.floor(wide / 130)));
  $: rowTall = ((wide - GAP * (across - 1)) / across) * 1.5 + GAP;
  $: rows = rowTall > GAP ? Math.ceil((tall + 60 + wide * 0.053) / rowTall) : 2;
  $: wall = coverWall(tracked, across, rows);
</script>

<section class="hero" aria-labelledby="backups-hero" bind:clientWidth={room} bind:clientHeight={tall}>
  {#if wall.length}
    <div class="wall-in" aria-hidden="true">
      <div class="wall" style="--across: {across}">
        {#each wall as g, i (i)}
          <span class="tile"><DefaultCover name={g.name} /><CoverImage src={gameCover(g, true)} alt="" /></span>
        {/each}
      </div>
    </div>
    <span class="calm" aria-hidden="true"></span>
  {/if}
  <div class="body">
    <div class="where">
      <span class="logo" class:brand={!!provider?.img}><ProviderIcon {provider} size={16} /></span>
      <span class="pname">{$t('cloud.provider.' + config.provider)}</span>
      {#if where}<span class="addr" class:mono={!isOAuth(config.provider)} title={where}>{where}</span>{/if}
    </div>
    {#key phase}
      <div in:arrive={{ y: 6 }}>
        <h1 id="backups-hero">{headline}</h1>
        {#if uploading}
          <p class="sub" aria-live="polite">{$t('backups.hero.uploading', { game: uploading.name, done: Math.min(uploading.done + 1, uploading.total), total: uploading.total })}</p>
        {:else if sub}
          <p class="sub">{sub}</p>
        {/if}
      </div>
    {/key}
    <div class="actions">
      {#if !on}
        <button class="btn primary" on:click={() => dispatch('turnOn')}><Power size={15} />{$t('backups.hero.turnOn')}</button>
      {:else if !listable}
        <!-- Nothing to compare against, so nothing to send on demand. -->
      {:else if readError}
        <button class="btn primary" disabled={reading} on:click={() => dispatch('retry')}><RotateCw size={15} />{$t('backups.hero.retry')}</button>
      {:else}
        <button class="btn primary" class:busy={!!uploading} disabled={!!uploading || !loaded || sum.tracked === 0} on:click={() => dispatch('backup')}><span class="arrow"><ArrowUp size={15} /></span>{uploading ? $t('backups.hero.backingUp') : $t('backups.hero.backUpNow')}</button>
      {/if}
      <button class="btn" on:click={() => dispatch('change')}>{$t('backups.hero.changeWhere')}</button>
    </div>
  </div>
  {#if uploading}
    <span class="progress" role="progressbar" aria-valuemin="0" aria-valuemax={uploading.total} aria-valuenow={uploading.done} out:leave={{ duration: 400, delay: 300 }}>
      <span style="transform: scaleX({Math.max(0.04, uploading.done / uploading.total)})"></span>
    </span>
  {/if}
</section>

<style>
  .hero {
    /* How much of it, from the left, is kept for the words. */
    --words: 52%;
    position: relative;
    min-height: 252px;
    border-radius: var(--radius-xl);
    overflow: hidden;
    border: 1px solid var(--border);
    background: var(--bg-raised);
  }
  /* The wall slides in from the right as the page arrives: movement only. */
  .wall-in {
    position: absolute;
    inset: 0;
    pointer-events: none;
    animation: wall-in 0.7s cubic-bezier(0.2, 0.7, 0.2, 1) backwards;
  }
  @keyframes wall-in {
    from {
      transform: translateX(70px);
    }
  }
  /* Your covers, slanted, running off the top, the right and the bottom. The
     tilt lowers the left end by a twentieth of the wall's own width, so the
     wider it is, the higher it starts. */
  .wall {
    position: absolute;
    right: -36px;
    top: -4px;
    margin-top: -3.3%;
    width: 62%;
    display: grid;
    grid-template-columns: repeat(var(--across), minmax(0, 1fr));
    gap: 12px;
    transform: rotate(-6deg);
    animation: drift 40s linear infinite alternate;
  }
  @keyframes drift {
    to {
      transform: rotate(-6deg) translateY(-26px);
    }
  }
  /* The panel's own colour over them: whole behind the words, gone by the
     right edge. */
  .calm {
    position: absolute;
    inset: 0;
    background: linear-gradient(
      90deg,
      var(--bg-raised) calc(var(--words) - 10%),
      color-mix(in srgb, var(--bg-raised) 86%, transparent) calc(var(--words) + 4%),
      color-mix(in srgb, var(--bg-raised) 25%, transparent) calc(var(--words) + 26%),
      transparent
    );
  }
  .tile {
    position: relative;
    aspect-ratio: 2 / 3;
    border-radius: calc(8px * var(--round, 1));
    overflow: hidden;
    background: var(--bg-active);
    box-shadow: 0 10px 24px rgba(0, 0, 0, 0.45);
  }
  .tile :global(img) {
    position: relative;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .body {
    position: relative;
    width: var(--words);
    min-height: 250px;
    padding: 24px 0 24px 28px;
    display: flex;
    flex-direction: column;
    gap: 20px;
  }
  .where {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    font-size: var(--text-md);
  }
  .logo {
    width: 26px;
    height: 26px;
    flex: none;
    border-radius: calc(6px * var(--round, 1));
    display: grid;
    place-items: center;
    background: var(--bg-active);
    color: var(--text-dim);
  }
  .logo.brand {
    background: #fff;
  }
  .pname {
    font-weight: 600;
    white-space: nowrap;
  }
  .addr {
    min-width: 0;
    color: var(--text-faint);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .addr.mono {
    font-family: 'Cascadia Mono', Consolas, monospace;
    font-size: var(--text-sm);
  }
  h1 {
    font-size: var(--text-2xl);
    font-weight: 650;
    letter-spacing: -0.01em;
    line-height: 1.15;
    text-wrap: balance;
  }
  .sub {
    margin-top: 8px;
    color: var(--text-dim);
    max-width: 480px;
    /* An error can hold an address with nowhere of its own to break. */
    overflow-wrap: anywhere;
  }
  .actions {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
    margin-top: auto;
  }
  /* While uploads run, the arrow rises out of the button and comes back. */
  .arrow {
    display: grid;
    overflow: hidden;
  }
  .busy .arrow :global(svg) {
    animation: send 0.9s cubic-bezier(0.5, 0, 0.5, 1) infinite;
  }
  @keyframes send {
    45% {
      transform: translateY(-18px);
    }
    46% {
      transform: translateY(18px);
    }
  }
  .progress {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 3px;
    background: rgba(var(--accent-rgb), 0.18);
  }
  .progress span {
    display: block;
    height: 100%;
    background: var(--accent);
    transform-origin: left;
    transition: transform 0.5s cubic-bezier(0.2, 0.7, 0.2, 1);
  }
  /* Windows high contrast drops gradients, and with it what keeps the words
     off the covers. */
  @media (forced-colors: active) {
    .calm {
      forced-color-adjust: none;
      background: linear-gradient(90deg, Canvas calc(var(--words) + 2%), transparent calc(var(--words) + 26%));
    }
  }
  /* Narrow: more of it for the words, and the covers a glimpse beside them. */
  @container app (max-width: 900px) {
    .hero {
      --words: 66%;
    }
  }
</style>
