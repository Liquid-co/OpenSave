<script>
  import { tick } from 'svelte';
  // A game's page: its own art behind the top, the game and where its save
  // stands (GameHero), where the save has been over two weeks (SaveTimeline),
  // then four tabs: History, Branches, Devices, Settings.
  //
  // The page can take its colours from the cover (Settings → Appearance,
  // lib/covertint.js): Play, the tab underline and the parts marked as this
  // game's carry --game-* variables, the accent where there are none.
  import { onDestroy } from 'svelte';
  import { t as i18n } from '../lib/i18n.js';
  import { slidingIndicator } from '../lib/motion.js';
  import { games, peers, settings, activityTick, toast } from '../lib/stores.js';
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
  import Camera from 'lucide-svelte/icons/camera';
  import { gameTabStep, deckOn } from '../lib/decklayout.js';

  export let params = {};

  $: game = $games[params.gameId];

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

  const tabs = [
    { id: 'history', label: 'game.tab.history', component: SnapshotsTab },
    { id: 'branches', label: 'game.tab.branches', component: BranchesTab },
    { id: 'devices', label: 'game.tab.devices', component: DevicesTab },
    { id: 'settings', label: 'game.tab.settings', component: SettingsTab }
  ];
  // A link can open a tab of its own (params.tab), as the toast for unsaved
  // settings does; otherwise the history.
  const tabFor = (p) => (tabs.some((x) => x.id === p?.tab) ? p.tab : 'history');
  let tab = tabFor(params);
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
  function pickTab(id) {
    const step = tabs.findIndex((x) => x.id === id) - tabs.findIndex((x) => x.id === tab);
    from = Math.sign(step) * 18;
    tab = id;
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
      <GameHero {game} {runner} {played} renameRequest={params.rename} on:tab={(e) => pickTab(e.detail)} on:snapshot={takeSnapshot} />

      <div class="timeline-wrap">
        <SaveTimeline
          {game}
          items={report?.items ?? []}
          {here}
          {slots}
          on:snapshot={(e) => {
            pickTab('history');
            focusSnap = { id: e.detail };
          }}
          on:branches={() => pickTab('branches')}
        />
      </div>

      <div class="tabbar">
        {#if $deckOn}<span class="glyph" aria-hidden="true">L1</span>{/if}
        <div class="tabs" role="tablist" use:slidingIndicator={{ mode: 'underline' }}>
          {#each tabs as tb (tb.id)}
            <button role="tab" aria-selected={tab === tb.id} class:active={tab === tb.id} on:click={() => pickTab(tb.id)}>
              {$i18n(tb.label)}{#if counts[tb.id] !== undefined}<span class="count">{counts[tb.id]}</span>{/if}
            </button>
          {/each}
        </div>
        {#if $deckOn}<span class="glyph" aria-hidden="true">R1</span>{/if}
        {#if tab === 'history'}
          <button class="btn small take" on:click={takeSnapshot}><Camera size={15} />{$i18n('game.hero.takeSnapshot')}</button>
        {/if}
      </div>

      {#each tabs as tb (tb.id)}
        {#if opened.has(tb.id)}
          <div class="panel" class:sideways={from !== 0} hidden={tab !== tb.id} role="tabpanel" style="--from: {from}px">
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
  .tabs {
    flex: 1;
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
