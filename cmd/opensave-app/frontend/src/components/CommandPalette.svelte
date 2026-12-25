<script>
  import { deckOn } from '../lib/decklayout.js';
  // Ctrl+K: type a few letters of a game, a page or an action and press
  // Enter. Everything in it is also somewhere on screen; this is the way to
  // it that does not need the mouse or knowing where it is.
  import { holdsDialog } from '../lib/dialogs.js';
  import { createEventDispatcher, onDestroy, onMount, tick } from 'svelte';
  import { giveFocusBack } from '../lib/focusback.js';
  import Search from 'lucide-svelte/icons/search';
  import CornerDownLeft from 'lucide-svelte/icons/corner-down-left';
  import LayoutGrid from 'lucide-svelte/icons/layout-grid';
  import Activity from 'lucide-svelte/icons/activity';
  import MonitorSmartphone from 'lucide-svelte/icons/monitor-smartphone';
  import Cloud from 'lucide-svelte/icons/cloud';
  import Settings from 'lucide-svelte/icons/settings';
  import Sparkles from 'lucide-svelte/icons/sparkles';
  import RefreshCw from 'lucide-svelte/icons/refresh-cw';
  import Camera from 'lucide-svelte/icons/camera';
  import ScanSearch from 'lucide-svelte/icons/scan-search';
  import FolderPlus from 'lucide-svelte/icons/folder-plus';
  import FolderOpen from 'lucide-svelte/icons/folder-open';
  import SunMoon from 'lucide-svelte/icons/sun-moon';
  import Keyboard from 'lucide-svelte/icons/keyboard';
  import ListChecks from 'lucide-svelte/icons/list-checks';
  import Pause from 'lucide-svelte/icons/pause';
  import Play from 'lucide-svelte/icons/play';
  import Pencil from 'lucide-svelte/icons/pencil';
  import Tags from 'lucide-svelte/icons/tags';
  import Star from 'lucide-svelte/icons/star';
  import History from 'lucide-svelte/icons/history';
  import { navigate, toast, syncPause } from '../lib/stores.js';
  import { PAUSE_CHOICES, pauseSync, resumeSync } from '../lib/syncpause.js';
  import { collections, collectionFilter } from '../lib/collections.js';
  import { api, coverURL } from '../lib/api.js';
  import { visibleGames, runGameAction, canLaunch, syncAllGames } from '../lib/gameactions.js';
  import { showSetupAgain } from '../lib/setup.js';
  import { appearance } from '../lib/appearance.js';
  import { PAGES, PAGE_LABEL_KEYS } from '../lib/shortcuts.js';
  import { t } from '../lib/i18n.js';
  import { rank, snapshotEntries } from '../lib/palette.js';

  // Page names, from the same keys the sidebar shows them by. PAGES in
  // lib/shortcuts.js carries its labels in English; the ids map here.

  const dispatch = createEventDispatcher();
  const close = () => dispatch('close');

  let query = '';
  let active = 0;
  let input;
  let listEl;

  // Closed, the focus goes back to where it was (or the page's start, if
  // what it ran went somewhere else), so the next key or button press lands.
  let opener = null;
  let panel;
  onMount(() => {
    opener = document.activeElement !== document.body ? document.activeElement : null;
    input?.focus();
  });
  onDestroy(() => giveFocusBack(opener, panel));

  const isDark = () => document.documentElement.dataset.theme !== 'light';

  // Each page by the icon the sidebar shows it with, and its Ctrl number.
  const PAGE_ICONS = { home: LayoutGrid, activity: Activity, devices: MonitorSmartphone, cloud: Cloud, settings: Settings, changelog: Sparkles };
  const isMac = /Mac/i.test(globalThis.navigator?.platform ?? '');
  const cover = (g) => coverURL(g.appId, true, g.name);

  $: entries = [
    ...PAGES.map((p, i) => ({ label: $t('palette.goTo', { page: $t(PAGE_LABEL_KEYS[p.id]) }), kind: 'Page', icon: PAGE_ICONS[p.id], keys: [isMac ? '⌘' : 'Ctrl', String(i + 1)], idle: true, keywords: [p.id], run: () => navigate(p.id) })),
    { label: $t('palette.syncAll'), kind: 'Action', icon: RefreshCw, idle: true, run: syncAll },
    { label: $t('palette.snapshotAll'), kind: 'Action', icon: Camera, idle: true, keywords: ['backup', 'save', 'all'], run: snapshotAll },
    { label: $t('home.welcome.scanForSaves'), kind: 'Action', icon: ScanSearch, idle: true, keywords: ['find', 'detect', 'auto-scan'], run: () => navigate('home', { scan: Date.now() }) },
    { label: $t('palette.trackFolder'), kind: 'Action', icon: FolderPlus, idle: true, keywords: ['add', 'game'], run: () => navigate('home', { add: true }) },
    {
      label: isDark() ? $t('palette.toLight') : $t('palette.toDark'),
      kind: 'Action',
      icon: SunMoon,
      idle: true,
      keywords: ['theme', 'appearance', 'mode'],
      run: () => appearance.update((a) => ({ ...a, theme: isDark() ? 'light' : 'dark' }))
    },
    { label: $t('shortcuts.title'), kind: 'Help', icon: Keyboard, keys: ['?'], idle: true, keywords: ['keys', 'help'], run: () => dispatch('help') },
    {
      label: $t('palette.showSetup'),
      kind: 'Help',
      icon: ListChecks,
      keywords: ['tutorial', 'getting started', 'onboarding', 'help', 'checklist'],
      run: () => {
        showSetupAgain();
        navigate('home');
      }
    },
    ...($syncPause.paused
      ? [{ label: $t('pause.resume'), kind: 'Action', icon: Play, idle: true, keywords: ['unpause', 'start'], run: resumeSync }]
      : PAUSE_CHOICES.map((c) => ({
          label: $t(c.key),
          kind: 'Action',
          icon: Pause,
          keywords: ['stop', 'hold', 'offline'],
          run: () => pauseSync(c.minutes)
        }))),
    ...$collections
      .filter((c) => c.gameIds.length)
      .map((c) => ({
        label: $t('palette.show', { name: c.name }),
        kind: 'Collection',
        icon: c.builtin ? Star : Tags,
        idle: c.builtin,
        keywords: ['collection', 'filter'],
        run: () => {
          collectionFilter.set(c.id);
          navigate('home');
        }
      })),
    // A game by its cover; what can be done to it by the cover with the
    // action's icon on its corner, so "Sync Hades" is found by eye as well.
    ...$visibleGames.flatMap((g) => [
      { label: g.name, kind: 'Game', cover: cover(g), idle: true, weight: 1, run: () => runGameAction('open', g) },
      { label: $t('palette.syncGame', { game: g.name }), kind: 'Action', cover: cover(g), icon: RefreshCw, weight: -1, run: () => runGameAction('sync', g) },
      { label: $t('palette.snapshotGame', { game: g.name }), kind: 'Action', cover: cover(g), icon: Camera, weight: -1, keywords: ['backup', 'save'], run: () => runGameAction('snapshot', g) },
      ...(canLaunch(g) ? [{ label: $t('palette.launchGame', { game: g.name }), kind: 'Action', cover: cover(g), icon: Play, weight: -1, keywords: ['play', 'start'], run: () => runGameAction('launch', g) }] : []),
      { label: $t('palette.openSaveFolder', { game: g.name }), kind: 'Action', cover: cover(g), icon: FolderOpen, weight: -1, keywords: ['explorer', 'files'], run: () => runGameAction('folder', g) },
      { label: $t('palette.renameGame', { game: g.name }), kind: 'Action', cover: cover(g), icon: Pencil, weight: -1, keywords: ['name', 'title'], run: () => runGameAction('rename', g) }
    ]),
    // Snapshots with words of their own — a note, or a comment someone typed
    // — found by those words: "boss" finds "Before the final boss".
    ...snapshotEntries($visibleGames).map((s) => {
      const g = $visibleGames.find((x) => x.id === s.gameId);
      return { ...s, cover: g ? cover(g) : '', icon: History, run: () => navigate('game', { gameId: s.gameId, snapshot: s.snapshotId }) };
    })
  ];

  // With nothing typed the list is what there is, so it is said in groups;
  // once something is typed it is best match first, and each row says what
  // it is instead.
  $: idle = !query.trim();
  const GROUP_KEYS = { Page: 'palette.group.pages', Action: 'palette.group.actions', Help: 'palette.group.help', Collection: 'palette.group.collections', Game: 'palette.group.games' };
  // Covers that did not load show the icon's tile instead.
  let broken = new Set();

  $: results = rank(entries, query);
  $: if (query !== undefined) active = 0;

  async function snapshotAll() {
    try {
      const res = await api.post('/api/snapshots/all', {});
      toast(
        res.failed?.length
          ? $t('palette.snapshotAllPartial', { n: res.taken, failed: res.failed.length })
          : $t('palette.snapshotAllDone', { n: res.taken }),
        res.failed?.length ? 'error' : 'success'
      );
    } catch (e) {
      toast(e.message, 'error');
    }
  }

  async function syncAll() {
    syncAllGames();
    toast($t('home.syncAllToast'));
  }

  function choose(entry) {
    if (!entry) return;
    close();
    entry.run();
  }

  async function move(delta) {
    if (results.length === 0) return;
    active = (active + delta + results.length) % results.length;
    await tick();
    listEl?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' });
  }

  function onKeydown(e) {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      move(1);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      move(-1);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      choose(results[active]);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      close();
    }
  }
</script>

<div class="scrim" role="presentation" on:mousedown|self={close}>
  <div class="palette" bind:this={panel} role="dialog" aria-modal="true" use:holdsDialog={{ atTop: true }} aria-label={$t('palette.ariaLabel')}>
    <div class="input-row">
      <Search size={18} />
      <input
        bind:this={input}
        bind:value={query}
        on:keydown={onKeydown}
        placeholder={$t('palette.placeholder')}
        aria-label={$t('palette.placeholder')}
        role="combobox"
        aria-expanded="true"
        aria-controls="palette-results"
        aria-activedescendant={results[active] ? `palette-${active}` : undefined}
        spellcheck="false"
        autocomplete="off"
      />
    </div>
    <ul id="palette-results" role="listbox" bind:this={listEl}>
      {#each results as entry, i}
        {#if idle && entry.kind !== results[i - 1]?.kind && GROUP_KEYS[entry.kind]}
          <li class="group" role="presentation">{$t(GROUP_KEYS[entry.kind])}</li>
        {/if}
        <li
          id="palette-{i}"
          role="option"
          aria-selected={i === active}
          class:active={i === active}
          on:mousemove={() => (active = i)}
          on:mousedown|preventDefault={() => choose(entry)}
        >
          {#if entry.cover && !broken.has(entry.cover)}
            <span class="art" aria-hidden="true">
              <img src={entry.cover} alt="" loading="lazy" on:error={() => (broken = new Set([...broken, entry.cover]))} />
              {#if entry.icon}<span class="badge"><svelte:component this={entry.icon} size={11} strokeWidth={2.4} /></span>{/if}
            </span>
          {:else}
            <span class="glyph" aria-hidden="true">{#if entry.icon}<svelte:component this={entry.icon} size={16} />{:else}{entry.label.slice(0, 1)}{/if}</span>
          {/if}
          <span class="label">{entry.label}</span>
          {#if entry.keys && !$deckOn && (idle || i === active)}
            <span class="keys" aria-hidden="true">{#each entry.keys as k}<kbd>{k}</kbd>{/each}</span>
          {:else if !idle}
            <span class="kind">{$t(`palette.kind.${entry.kind.toLowerCase()}`)}</span>
          {/if}
          <span class="enter" aria-hidden="true"><CornerDownLeft size={14} /></span>
        </li>
      {:else}
        <li class="none">{$t('palette.noMatches', { query })}</li>
      {/each}
    </ul>
    <!-- The keys, on a keyboard. The Steam Deck's own bar along the bottom
         already says what A and B do. -->
    {#if !$deckOn}
      <div class="foot" aria-hidden="true">
        <span><kbd>↑</kbd><kbd>↓</kbd>{$t('palette.foot.move')}</span>
        <span><kbd>↵</kbd>{$t('palette.foot.open')}</span>
        <span><kbd>Esc</kbd>{$t('palette.foot.close')}</span>
      </div>
    {/if}
  </div>
</div>

<style>
  .scrim {
    position: fixed;
    inset: 0;
    z-index: 150;
    background: var(--overlay);
    display: flex;
    justify-content: center;
    align-items: flex-start;
    padding: calc(12 * var(--vh)) 20px 20px;
  }
  .palette {
    width: min(620px, 100%);
    background: var(--bg-raised);
    border: 1px solid var(--border-strong);
    border-radius: calc(18px * var(--round, 1));
    box-shadow: var(--shadow);
    overflow: hidden;
    display: flex;
    flex-direction: column;
    /* In from just above: moving only, so it is there from the first frame. */
    animation: drop 0.16s cubic-bezier(0.2, 0.7, 0.2, 1);
  }
  @keyframes drop {
    from {
      transform: translateY(-8px);
    }
  }
  .input-row {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 0 18px;
    border-bottom: 1px solid var(--border);
    color: var(--text-faint);
  }
  /* The row is the field: none of the box every other input gets. */
  .input-row input,
  .input-row input:focus,
  .input-row input:focus-visible,
  .input-row input:hover {
    outline: none;
    flex: 1;
    min-height: 0;
    padding: 17px 0;
    border: none;
    border-radius: 0;
    background: transparent;
    box-shadow: none;
    color: var(--text);
    font-size: var(--text-lg);
  }
  ul {
    list-style: none;
    max-height: min(52 * var(--vh), 440px);
    overflow-y: auto;
    padding: 6px 8px 8px;
  }
  li {
    display: flex;
    align-items: center;
    gap: 12px;
    min-height: 44px;
    padding: 6px 10px;
    border-radius: calc(10px * var(--round, 1));
    font-size: var(--text-md);
    color: var(--text);
    cursor: pointer;
  }
  li.active {
    background: var(--accent-soft);
  }
  li.group {
    min-height: 0;
    padding: 12px 10px 4px;
    font-size: var(--text-xs);
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--text-faint);
    cursor: default;
  }
  li.group:first-child {
    padding-top: 6px;
  }
  /* What it is, in a tile: a page or an action by its icon, a game by its
     cover. */
  .glyph,
  .art {
    flex-shrink: 0;
    width: 30px;
    height: 30px;
    display: grid;
    place-items: center;
    border-radius: calc(8px * var(--round, 1));
    background: var(--btn-bg);
    color: var(--text-dim);
    font-weight: 700;
    font-size: var(--text-sm);
  }
  li.active .glyph {
    background: var(--bg-raised);
    color: var(--accent-text);
  }
  .art {
    position: relative;
    width: 24px;
    height: 32px;
    margin: 0 3px;
    border-radius: calc(5px * var(--round, 1));
    overflow: visible;
  }
  .art img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    border-radius: inherit;
    box-shadow: 0 1px 3px rgba(0, 0, 0, 0.35);
  }
  .badge {
    position: absolute;
    right: -7px;
    bottom: -5px;
    width: 18px;
    height: 18px;
    display: grid;
    place-items: center;
    border-radius: 50%;
    background: var(--bg-raised);
    color: var(--accent-text);
    box-shadow: 0 0 0 1.5px var(--bg-raised);
    border: 1px solid var(--border-strong);
  }
  .label {
    flex: 1;
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .kind {
    font-size: var(--text-xs);
    color: var(--text-faint);
  }
  .keys {
    display: flex;
    gap: 3px;
  }
  .enter {
    display: flex;
    width: 14px;
    color: var(--text-dim);
    visibility: hidden;
  }
  li.active .enter {
    visibility: visible;
  }
  li.none {
    color: var(--text-faint);
    cursor: default;
    justify-content: center;
    min-height: 64px;
  }
  .foot {
    display: flex;
    gap: 18px;
    padding: 9px 18px;
    border-top: 1px solid var(--border);
    background: var(--bg-sidebar);
    font-size: var(--text-xs);
    color: var(--text-faint);
  }
  .foot span {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .foot kbd + kbd {
    margin-left: -1px;
  }
  kbd {
    min-width: 20px;
    text-align: center;
    font: inherit;
    font-size: var(--text-xs);
    font-weight: 600;
    padding: 1px 6px;
    border: 1px solid var(--border-strong);
    border-bottom-width: 2px;
    border-radius: calc(5px * var(--round, 1));
    background: var(--bg);
    color: var(--text-dim);
  }
  .foot kbd {
    margin-right: 3px;
  }
</style>
