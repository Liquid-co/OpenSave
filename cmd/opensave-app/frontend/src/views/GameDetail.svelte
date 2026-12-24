<script>
  import { tick } from 'svelte';
  // A game's page: its own art behind the top, the game and where its save
  // stands (GameHero), where the save has been over two weeks (SaveTimeline),
  // then four tabs: History, Branches, Devices, Settings.
  //
  // The tabs stay at the top once the page is scrolled past them, and there
  // the game's cover, name and Play join them. Not on the Steam Deck, whose
  // L1 and R1 reach the tabs from anywhere.
  //
  // The page can take its colours from the cover (Settings → Appearance,
  // lib/covertint.js): Play, the tab underline and the parts marked as this
  // game's carry --game-* variables, the accent where there are none.
  import { onDestroy } from 'svelte';
  import { t as i18n } from '../lib/i18n.js';
  import { slidingIndicator } from '../lib/motion.js';
  import { games, navigate, peers, settings, activityTick, toast } from '../lib/stores.js';
  import { api, gameCover } from '../lib/api.js';
  import { appearance } from '../lib/appearance.js';
  import { coverTint, tintVars } from '../lib/covertint.js';
  import { deviceSlots } from '../lib/activityview.js';
  import { createRunner } from '../lib/runner.js';
  import { splitMessage } from '../lib/toasts.js';
  import LibraryBackdrop from './home/LibraryBackdrop.svelte';
  import GameHero from './game/GameHero.svelte';
  import SaveTimeline from './game/SaveTimeline.svelte';
  import SnapshotsTab from './game/SnapshotsTab.svelte';
  import BranchesTab from './game/BranchesTab.svelte';
  import DevicesTab from './game/DevicesTab.svelte';
  import SettingsTab from './game/SettingsTab.svelte';
  import CoverImage from '../components/CoverImage.svelte';
  import Camera from 'lucide-svelte/icons/camera';
  import Play from 'lucide-svelte/icons/play';
  import { canLaunch } from '../lib/gameactions.js';
  import { boxOf } from '../lib/pagesize.js';
  import { keeps } from '../lib/place.js';
  import { gameTabStep, deckOn } from '../lib/decklayout.js';

  export let params = {};

  $: game = $games[params.gameId];

  // Untracked while its page is open: on another device, which takes it off
  // this one too, or from the terminal. The page said "Game not found" and
  // led nowhere.
  let was = null;
  $: if (game) was = { id: params.gameId, name: game.name };
  $: if (!game && was?.id === params.gameId) leave();
  function leave() {
    const { name } = was;
    was = null;
    navigate('home');
    toast('', 'info', { title: $i18n('game.gone', { name }), detail: $i18n('game.goneDetail') });
  }

  // One action at a time across the whole page — see lib/runner.js. Its
  // toasts carry the game: its cover, and its name under a title that does
  // not say it already.
  const runner = createRunner((message, kind, shown = {}) =>
    toast(message, kind, {
      game: params.gameId,
      ...(game && kind !== 'error' && !splitMessage(message).detail && !shown.detail ? { detail: game.name } : {}),
      ...shown
    })
  );
  const { busy, run } = runner;
  const launch = () => run($i18n('game.header.launching'), () => api.post(`/api/games/${game.id}/launch`));

  const tabs = [
    { id: 'history', label: 'game.tab.history', component: SnapshotsTab },
    { id: 'branches', label: 'game.tab.branches', component: BranchesTab },
    { id: 'devices', label: 'game.tab.devices', component: DevicesTab },
    { id: 'settings', label: 'game.tab.settings', component: SettingsTab }
  ];
  // A link can open a tab of its own (params.tab), as the toast for unsaved
  // settings does; otherwise the history.
  const tabFor = (p) => (tabs.some((x) => x.id === p?.tab) ? p.tab : 'history');
  let tab = tabFor(keeps('game', () => ({ tab })) ?? params);
  // L1 and R1 on the Steam Deck: this page's own tabs (lib/decklayout.js).
  let stepAt = Date.now();
  $: onStep($gameTabStep);
  function onStep(step) {
    if (!step || step.at <= stepAt) return;
    stepAt = step.at;
    const i = tabs.findIndex((x) => x.id === tab);
    pickTab(tabs[(i + step.delta + tabs.length) % tabs.length].id);
    // Into the tab just shown: its first control, so DOWN goes on from there
    // rather than back through the cover and the timeline.
    tick().then(() => {
      const panel = document.querySelector('main [role="tabpanel"]:not([hidden])');
      panel?.querySelector('button:not([disabled]), input:not([disabled]):not([type="hidden"]), [tabindex="0"]')?.focus();
    });
  }
  // Which way the last tab pick went, for the way the tab comes in: +18 from
  // the right, -18 from the left, 0 the first time.
  let from = 0;
  async function pickTab(id) {
    if (id === tab) return;
    const step = tabs.findIndex((x) => x.id === id) - tabs.findIndex((x) => x.id === tab);
    from = Math.sign(step) * 18;
    tab = id;
    room = stuck ? roomUnderBar() : 0;
    if (!stuck) return;
    // Far down one tab, the next one starts at its own top, under the bar.
    await tick();
    const main = stickFrom?.closest('main');
    if (main) main.scrollTop += boxOf(stickFrom).top - boxOf(main).top + 3;
  }
  // The least height of a tab picked from the held bar: a window's worth. In a
  // shorter page the bar would come down with it, from under the pointer.
  let room = 0;
  function roomUnderBar() {
    const main = bar.closest('main');
    const { paddingBottom } = getComputedStyle(main);
    return main.clientHeight - bar.offsetHeight - parseFloat(getComputedStyle(bar).marginBottom) - parseFloat(paddingBottom) + 4;
  }

  // ── The tabs at the top of the window ──
  // Told by a line just above the bar: once that has gone over the top edge,
  // the bar is held there. Everything below the edge counts as in sight, so a
  // jump from above it to below it is not missed.
  let stickFrom;
  let bar;
  let stuck = false;
  const CLEAR = 64; // what the keyboard goes to is not left under the bar
  function watchStick(line) {
    const main = line.closest('main');
    const watch = new IntersectionObserver(
      ([...seen]) => {
        const now = !seen[seen.length - 1].isIntersecting;
        // Play up there goes with the bar's hold: not with the focus on it.
        if (!now && bar?.querySelector('.now')?.contains(document.activeElement)) bar.querySelector('[aria-selected="true"]')?.focus({ preventScroll: true });
        stuck = now;
        main.style.scrollPaddingTop = now ? `${CLEAR}px` : '';
      },
      { root: main, rootMargin: '0px 0px 100000px 0px' }
    );
    watch.observe(line);
    return {
      destroy() {
        watch.disconnect();
        stuck = false;
        main.style.scrollPaddingTop = '';
      }
    };
  }
  // The snapshot to show, as {id}: a new one each time, so the same one can
  // be asked for again after scrolling away from it.
  let focusSnap = null;
  let takeRequest = 0;

  // A tab is built the first time it is opened and then kept, hidden, while
  // another is shown: half-typed settings should still be there after a look
  // at another tab. The page is reused when moving between games, so all of
  // it starts over when the game changes.
  let opened = new Set([tab]);
  $: if (params.snapshot) {
    tab = 'history';
    focusSnap = { id: params.snapshot };
  }
  let shownFor = params.gameId;
  $: if (params.gameId !== shownFor) {
    shownFor = params.gameId;
    tab = tabFor(params);
    from = 0;
    focusSnap = params.snapshot ? { id: params.snapshot } : null;
    opened = new Set([tab]);
    room = 0;
    report = null;
  }
  // A link to another tab of the game already on screen.
  let linked = params;
  $: if (params !== linked) {
    linked = params;
    if (params.tab) tab = tabFor(params);
  }
  $: if (!opened.has(tab)) opened = new Set(opened).add(tab);

  // ── What Activity knows of it: its sessions on every device ──
  let report = null;
  let timelineShown = true;
  async function readReport(id) {
    try {
      const r = await api.get(`/api/activity?game=${encodeURIComponent(id)}&limit=500`);
      if (id === params.gameId) report = r;
    } catch {
      // The page stands without it: the timeline shows only snapshots.
    }
  }
  $: if (params.gameId) readReport(params.gameId, $activityTick);
  $: played = report?.games?.find((g) => g.gameId === params.gameId) ?? null;
  $: here = report?.device || $settings?.deviceName || '';
  $: slots = deviceSlots(here, Object.values($peers), [...new Set((report?.items ?? []).map((i) => i.device).filter(Boolean))]);

  // ── Its colours ──
  let tint = null;
  $: coverUrl = game && $appearance.coverColours && !game.coverExplicit ? gameCover(game, true) : '';
  $: readTint(coverUrl);
  async function readTint(url) {
    if (!url) {
      tint = null;
      return;
    }
    const hex = await coverTint(url);
    if (url === coverUrl) tint = hex;
  }
  let theme = document.documentElement.getAttribute('data-theme') === 'light' ? 'light' : 'dark';
  const unsubTheme = appearance.subscribe(() => {
    queueMicrotask(() => (theme = document.documentElement.getAttribute('data-theme') === 'light' ? 'light' : 'dark'));
  });
  onDestroy(unsubTheme);
  $: vars = tint
    ? Object.entries(tintVars(tint, theme))
        .map(([k, v]) => `${k}: ${v}`)
        .join('; ')
    : '';

  $: snapCount = game ? Object.values(game.branches ?? {}).reduce((n, b) => n + (b.snapshots?.length ?? 0), 0) : 0;
  $: counts = { history: snapCount, branches: game ? Object.keys(game.branches ?? {}).length : 0 };

  function takeSnapshot() {
    pickTab('history');
    takeRequest = Date.now();
  }
</script>

{#if !game}
  <div class="empty"><h3>{$i18n('game.notFound')}</h3></div>
{:else}
  <div class="game" style={vars}>
    <LibraryBackdrop {game} height={560} />
    {#key params.gameId}
      <GameHero {game} {runner} {played} {timelineShown} renameRequest={params.rename} on:tab={(e) => pickTab(e.detail)} on:snapshot={takeSnapshot} />

      <div class="timeline-wrap">
        <SaveTimeline
          {game}
          items={report?.items ?? []}
          {here}
          {slots}
          known={!!report}
          paired={Object.keys($peers).length}
          bind:shown={timelineShown}
          on:snapshot={(e) => {
            pickTab('history');
            focusSnap = { id: e.detail };
          }}
          on:branches={() => pickTab('branches')}
        />
      </div>

      {#if !$deckOn}<div class="stick-from" data-stick-from bind:this={stickFrom} use:watchStick></div>{/if}
      <div class="tabbar" class:sticks={!$deckOn} class:stuck data-stuck={stuck ? '' : undefined} style="--clear: {CLEAR}px" bind:this={bar}>
        {#if $deckOn}<span class="glyph" aria-hidden="true">L1</span>{/if}
        {#if stuck}
          <span class="game-now" aria-hidden="true">
            <span class="thumb"><CoverImage src={gameCover(game, true)} alt="" /></span>
            <b>{game.name}</b>
          </span>
        {/if}
        <div class="tabs" role="tablist" use:slidingIndicator={{ mode: 'underline' }}>
          {#each tabs as tb (tb.id)}
            <button role="tab" aria-selected={tab === tb.id} class:active={tab === tb.id} on:click={() => pickTab(tb.id)}>
              {$i18n(tb.label)}{#if counts[tb.id] !== undefined}<span class="count">{counts[tb.id]}</span>{/if}
            </button>
          {/each}
        </div>
        {#if $deckOn}<span class="glyph" aria-hidden="true">R1</span>{/if}
        {#if tab === 'history'}
          <button class="btn small take" aria-label={$i18n('game.hero.takeSnapshot')} title={stuck ? $i18n('game.hero.takeSnapshot') : undefined} on:click={takeSnapshot}><Camera size={15} /><span class="words">{$i18n('game.hero.takeSnapshot')}</span></button>
        {/if}
        {#if stuck && canLaunch(game)}
          <span class="now"><button class="btn small play" disabled={$busy} on:click={launch}><Play size={13} />{$i18n('game.hero.play')}</button></span>
        {/if}
      </div>

      {#each tabs as tb (tb.id)}
        {#if opened.has(tb.id)}
          <div class="panel" class:sideways={from !== 0} hidden={tab !== tb.id} role="tabpanel" style="--from: {from}px; min-height: {room}px">
            <svelte:component
              this={tb.component}
              {game}
              {runner}
              {...tb.id === 'history' ? { focus: focusSnap, takeRequest, slots } : tb.id === 'branches' ? { here } : {}}
            />
          </div>
        {/if}
      {/each}
    {/key}
  </div>
{/if}

<style>
  /* As wide as the window, like the Library and Activity. A cap here left
     a full-screen window with an empty strip down the right, and the cover
     behind the header (LibraryBackdrop, sized to this box) cut off with it. */
  .game {
    position: relative;
  }
  .timeline-wrap {
    margin-top: 18px;
    animation: arrive 0.4s cubic-bezier(0.2, 0.7, 0.2, 1) 0.12s backwards;
  }
  .tabbar {
    display: flex;
    align-items: center;
    gap: 12px;
    margin: 12px 0;
    border-bottom: 1px solid var(--border);
    animation: arrive 0.4s cubic-bezier(0.2, 0.7, 0.2, 1) 0.18s backwards;
  }
  /* The line that tells when the bar is held (watchStick): it has the bar's
     own margin above it, and takes no room. */
  .stick-from {
    height: 1px;
    margin: 12px 0 -1px;
  }
  /* Held at the page's very top edge, over its padding, from side to side. */
  .tabbar.sticks {
    position: sticky;
    top: calc(-1 * var(--page-top));
    z-index: 6;
    margin: 0 calc(-1 * var(--page-side)) 12px;
    padding: 0 var(--page-side);
    container: tabbar / inline-size;
  }
  .tabbar.sticks:not(.stuck) {
    /* The line under it as wide as the page's own cards, not the window. */
    border-bottom-color: transparent;
    background: linear-gradient(var(--border), var(--border)) var(--page-side) 100% / calc(100% - 2 * var(--page-side)) 1px no-repeat;
    background-origin: border-box;
    background-clip: border-box;
  }
  .tabbar.stuck {
    background: var(--bg);
    animation: none;
  }
  .game-now {
    flex: 0 1 auto;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 10px;
    margin-right: 10px;
    animation: join 0.18s cubic-bezier(0.2, 0.7, 0.2, 1) backwards;
  }
  .thumb {
    position: relative;
    flex: none;
    width: 24px;
    height: 36px;
    border-radius: calc(4px * var(--round, 1));
    overflow: hidden;
    background: var(--bg-active);
  }
  .thumb :global(img) {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .game-now b {
    min-width: 0;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .now {
    flex: none;
    display: flex;
    margin-bottom: 4px;
    animation: join 0.18s cubic-bezier(0.2, 0.7, 0.2, 1) backwards;
  }
  .play {
    height: 32px;
    background: var(--game-fill, var(--accent-fill));
    border-color: var(--game-fill, var(--accent-fill));
    color: var(--game-on-fill, var(--on-accent));
  }
  .play:hover:not(:disabled) {
    background: var(--game-fill-hover, var(--accent-fill-hover));
    border-color: var(--game-fill-hover, var(--accent-fill-hover));
  }
  .play :global(svg) {
    fill: currentColor;
  }
  @keyframes join {
    from {
      transform: translateY(6px);
    }
  }
  /* Less room: Take snapshot goes down to its picture, then the name goes. */
  @container tabbar (max-width: 900px) {
    .stuck .words {
      display: none;
    }
  }
  @container tabbar (max-width: 640px) {
    .game-now b {
      display: none;
    }
  }
  /* The page keeps clear of the bar (watchStick), but not for the bar's own. */
  .tabbar.stuck :global(button:is(*, :focus-visible)) {
    scroll-margin-block: calc(-1 * var(--clear)) var(--clear);
  }
  .tabs {
    flex: 1 0 auto;
    display: flex;
    gap: 26px;
  }
  .tabs button {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    height: 44px;
    padding: 0 2px;
    border: 0;
    background: transparent;
    color: var(--text-dim);
    font: inherit;
    font-size: var(--text-base);
    cursor: pointer;
    transition: color 0.15s;
  }
  .tabs button:hover {
    color: var(--text);
  }
  .tabs button.active {
    color: var(--text);
    font-weight: 600;
  }
  /* The moving underline, in the game's colour. */
  .tabs :global(.slide-underline) {
    height: 2px;
    background: var(--game-accent, var(--accent));
  }
  .count {
    font-size: var(--text-sm);
    font-weight: 400;
    font-variant-numeric: tabular-nums;
    color: var(--text-faint);
  }
  .take {
    height: 32px;
    margin-bottom: 4px;
  }
  /* On the Steam Deck, L1 and R1 sit either side of the tabs. */
  :global([data-deck='on']) .tabs {
    flex: none;
  }
  :global([data-deck='on']) .take {
    margin-left: auto;
  }
  /* A tab arriving: in from the side of the tab it was picked from — from
     the right going right, from the left going back — or a short rise when
     the page opens on it. */
  .panel:not([hidden]) {
    animation: arrive 0.26s cubic-bezier(0.2, 0.7, 0.2, 1) backwards;
  }
  .panel.sideways:not([hidden]) {
    animation: tab-in 0.32s cubic-bezier(0.2, 0.8, 0.2, 1) backwards;
  }
  @keyframes tab-in {
    from {
      transform: translateX(var(--from));
    }
  }
  .glyph {
    display: inline-grid;
    place-items: center;
    align-self: center;
    min-width: 30px;
    height: 28px;
    padding: 0 7px;
    border-radius: calc(14px * var(--round, 1));
    background: var(--btn-bg-hover);
    color: var(--text);
    font-size: var(--text-sm);
    font-weight: 700;
  }
</style>
