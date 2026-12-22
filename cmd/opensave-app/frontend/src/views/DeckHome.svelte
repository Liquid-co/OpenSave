<script>
  // The Library on the Steam Deck (DeckHomeV3): the game played last fills
  // the top with its cover behind it and what is true of its save, then a row
  // of the ones played recently and a row of every game. Arrows or the stick
  // move between them; A opens; X gives a game's menu.
  import { onDestroy, onMount, tick } from 'svelte';
  import { peers, syncActivity, conflicts, locationConflicts, navigate, stateLoaded } from '../lib/stores.js';
  import { visibleGames, canLaunch, runGameAction } from '../lib/gameactions.js';
  import { recentlyPlayed, playedFromReport } from '../lib/libraryhome.js';
  import { recentHidden } from '../lib/recenthidden.js';
  import { heroStatus, heroStatusText } from '../lib/gamepage.js';
  import { timeAgoParts } from '../lib/timeago.js';
  import { openGameMenu } from '../lib/contextmenu.js';
  import { api, gameCover } from '../lib/api.js';
  import { t } from '../lib/i18n.js';
  import LibraryBackdrop from './home/LibraryBackdrop.svelte';
  import ScanDialog from './home/ScanDialog.svelte';
  import TrackGameDialog from './home/TrackGameDialog.svelte';
  import ScanSearch from 'lucide-svelte/icons/scan-search';
  import Plus from 'lucide-svelte/icons/plus';
  import CoverImage from '../components/CoverImage.svelte';
  import DefaultCover from '../components/ui/DefaultCover.svelte';
  import Play from 'lucide-svelte/icons/play';
  import CircleCheck from 'lucide-svelte/icons/circle-check';
  import TriangleAlert from 'lucide-svelte/icons/triangle-alert';

  export let params = {};

  // Finding games on this device, from the end of the grid (or the empty page).
  let scanner;
  let scanning = false;
  let showTrack = false;
  // Asked for from what needs you: new games found, looked at in the scan. A
  // token, as in Home: a flag still set would start it again and again.
  let handledScan = null;
  $: if (scanner && params.scan && params.scan !== handledScan) {
    handledScan = params.scan;
    scanner.start();
  }

  let played = {};
  onMount(async () => {
    try {
      played = playedFromReport(await api.get('/api/activity?limit=1'));
    } catch {}
  });

  let now = Date.now();
  const clock = setInterval(() => (now = Date.now()), 30_000);
  onDestroy(() => clearInterval(clock));
  $: ago = (ms) => {
    const p = timeAgoParts(new Date(ms).toISOString(), now);
    if (p.kind === 'invalid') return p.text;
    const { kind, ...rest } = p;
    return $t('timeAgo.' + kind, rest);
  };

  $: recent = recentlyPlayed($visibleGames, played, 8, $recentHidden);
  $: spot = recent[0] ?? ($visibleGames[0] ? { game: $visibleGames[0], playing: false, at: 0, on: '' } : null);
  $: game = spot?.game;
  $: conflict = !!game && (!!$conflicts[game.id] || $locationConflicts.some((c) => c.gameId === game.id));
  $: status = game ? heroStatus({ game, peers: $peers, activity: $syncActivity[game.id], conflict }) : null;
  $: kicker = !spot
    ? ''
    : spot.playing
      ? $t('deck.home.playingNow')
      : !spot.at
        ? ''
        : spot.on
          ? $t('deck.home.playedOn', { device: spot.on, when: ago(spot.at) })
          : $t('deck.home.playedHere', { when: ago(spot.at) });

  // Focus starts on Play, so A plays the game you were playing.
  // The games arrive after the page does, so this waits for the first button.
  let actionsEl;
  let focused = false;
  $: if (actionsEl && !focused) {
    focused = true;
    tick().then(() => {
      const here = document.activeElement;
      if (!here?.closest?.('input, textarea, [role=dialog], .deck-home')) actionsEl?.querySelector('button')?.focus();
    });
  }
  // A row scrolls to keep the one in focus in view.
  const keepInView = (e) => e.currentTarget.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: 'smooth' });
</script>

<div class="deck-home">
  <LibraryBackdrop game={game ?? null} games={$visibleGames} height={520} />
  {#if game}
    <section class="spot" aria-label={game.name}>
      {#if kicker}<div class="kicker">{kicker}</div>{/if}
      <h1>{game.name}</h1>
      {#if status}
        <div class="state s-{status.kind}">
          {#if status.kind === 'conflict'}<TriangleAlert size={20} />{:else}<CircleCheck size={20} />{/if}
          {heroStatusText(status, $t, ago)}
        </div>
      {/if}
      <div class="actions" data-deck-start bind:this={actionsEl}>
        {#if conflict}
          <button class="btn primary big" on:click={() => navigate('conflict', { gameId: game.id })}>{$t('conflictDialog.chooseSave')}</button>
        {/if}
        {#if canLaunch(game)}
          <button class="btn big" class:primary={!conflict} on:click={() => runGameAction('launch', game)}><Play size={20} fill="currentColor" />{$t('deck.home.play')}</button>
        {/if}
        <button class="btn big" on:click={() => navigate('game', { gameId: game.id })}>{$t('deck.home.open')}</button>
      </div>
    </section>

    {#if recent.length}
      <section class="row" aria-labelledby="deck-recent">
        <h2 id="deck-recent">{$t('deck.home.recent')}</h2>
        <div class="strip">
          {#each recent as r, i (r.game.id)}
            <button class="tile wide" class:first={i === 0} title={r.game.name} on:focus={keepInView} on:click={() => navigate('game', { gameId: r.game.id })} on:contextmenu={(e) => openGameMenu(e, r.game)}>
              <DefaultCover name={r.game.name} />
              <CoverImage src={gameCover(r.game, false)} alt="" />
              <span class="name">{r.game.name}</span>
            </button>
          {/each}
        </div>
      </section>
    {/if}

    <!-- Every game, as a grid: a long library is a few presses down, not
         dozens along. The name shows on the one selected. -->
    <section class="row" aria-labelledby="deck-all">
      <h2 id="deck-all">{$t('deck.home.all')} <span class="n">{$visibleGames.length}</span></h2>
      <div class="grid">
        {#each $visibleGames as g (g.id)}
          <button class="tile tall" title={g.name} on:focus={keepInView} on:click={() => navigate('game', { gameId: g.id })} on:contextmenu={(e) => openGameMenu(e, g)}>
            <DefaultCover name={g.name} />
            <CoverImage src={gameCover(g, true)} alt="" />
            <span class="name">{g.name}</span>
          </button>
        {/each}
        <button class="tile tall add" on:focus={keepInView} disabled={scanning} on:click={() => scanner.start()}>
          <ScanSearch size={30} /><span>{$t('deck.home.findGames')}</span>
        </button>
        <button class="tile tall add" on:focus={keepInView} on:click={() => (showTrack = true)}>
          <Plus size={30} /><span>{$t('deck.home.trackGame')}</span>
        </button>
      </div>
    </section>
  {:else if $stateLoaded}
    <section class="spot empty">
      <h1>{$t('deck.home.welcome')}</h1>
      <p class="kicker">{$t('deck.home.none')}</p>
      <div class="actions" bind:this={actionsEl}>
        <button class="btn primary big" disabled={scanning} on:click={() => scanner.start()}><ScanSearch size={20} />{$t('deck.home.findGames')}</button>
        <button class="btn big" on:click={() => (showTrack = true)}><Plus size={20} />{$t('deck.home.trackGame')}</button>
      </div>
    </section>
  {/if}
</div>

<ScanDialog bind:this={scanner} bind:scanning />
{#if showTrack}
  <TrackGameDialog on:close={() => (showTrack = false)} />
{/if}
<style>
  .deck-home {
    position: relative;
    /* Edge to edge: the page's own padding is the Deck layout's 48px here. */
    margin: -24px -28px 0;
    min-height: calc(100% + 24px);
    overflow-x: clip;
    padding: 0 48px 12px;
    display: flex;
    flex-direction: column;
    gap: 16px;
  }
  .spot {
    position: relative;
    margin-top: 20px;
    max-width: 680px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .kicker {
    font-size: var(--text-base);
    font-weight: 600;
    color: var(--text-dim);
  }
  h1 {
    font-size: 42px;
    font-weight: 700;
    line-height: 1.04;
    text-shadow: 0 2px 18px rgba(0, 0, 0, 0.5);
  }
  .state {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: var(--text-lg);
  }
  .state :global(svg) {
    color: var(--success);
  }
  .s-conflict :global(svg) {
    color: var(--warn);
  }
  .actions {
    display: flex;
    gap: 12px;
    margin-top: 8px;
  }
  .big {
    height: 52px;
    padding: 0 26px;
    font-size: var(--text-lg);
    gap: 10px;
  }
  .row {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-width: 0;
  }
  h2 {
    font-size: var(--text-lg);
    font-weight: 600;
  }
  .n {
    font-size: var(--text-base);
    font-weight: 400;
    color: var(--text-faint);
  }
  .strip {
    display: flex;
    align-items: flex-end;
    gap: 16px;
    overflow-x: auto;
    padding: 8px 6px 10px;
    margin: -8px -6px -10px;
    scrollbar-width: none;
  }
  .tile {
    position: relative;
    flex: none;
    overflow: hidden;
    padding: 0;
    border: 0;
    border-radius: calc(10px * var(--round, 1));
    background: var(--bg-active);
    box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.08);
    cursor: pointer;
  }
  .tile :global(img) {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .wide {
    width: 228px;
    height: 128px;
  }
  .wide.first {
    width: 282px;
    height: 159px;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, 124px);
    gap: 16px 14px;
    padding: 6px;
    margin: -6px;
  }
  .tall {
    width: 124px;
    height: 186px;
  }
  /* The name of the one selected, over the foot of its cover. */
  .tall .name {
    opacity: 0;
    transition: opacity 0.12s;
  }
  .tall:focus .name,
  .tall:hover .name {
    opacity: 1;
  }
  .add {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 10px;
    padding: 12px;
    border: 2px dashed var(--border-strong);
    background: transparent;
    box-shadow: none;
    color: var(--text-dim);
    font: inherit;
    font-size: var(--text-base);
    font-weight: 600;
    text-align: center;
  }
  .add:focus,
  .add:hover {
    color: var(--text);
    border-color: var(--accent);
  }
  .empty {
    margin-top: 90px;
  }
  .name {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    padding: 18px 12px 8px;
    text-align: left;
    font-weight: 700;
    color: #fff;
    background: linear-gradient(transparent, rgba(0, 0, 0, 0.75));
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .tile:focus-visible {
    outline: 3px solid var(--accent);
    outline-offset: 3px;
  }

</style>
