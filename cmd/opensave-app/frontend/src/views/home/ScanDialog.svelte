<script>
  // The scan: every save folder the daemon can find, grouped per game,
  // with the ones already tracked set apart.
  //
  // Opened with start(). `scanning` is bindable so the page can disable the
  // buttons that open it while a scan runs.
  import { gameList, toast, settings } from '../../lib/stores.js';
  import { api, coverURL } from '../../lib/api.js';
  import Modal from '../../components/ui/Modal.svelte';
  import { withUndo, hiddenKeys } from '../../lib/undo.js';
  import { shownName } from '../../lib/gamename.js';
  import { t } from '../../lib/i18n.js';
  import Chevron from '../../components/ui/Chevron.svelte';
  import ScanSearch from 'lucide-svelte/icons/scan-search';
  import Gamepad2 from 'lucide-svelte/icons/gamepad-2';
  import Joystick from 'lucide-svelte/icons/joystick';
  import Package from 'lucide-svelte/icons/package';
  import ModalFoot from '../../components/ui/ModalFoot.svelte';
  import FilterTabs from '../../components/ui/FilterTabs.svelte';
  import SearchInput from '../../components/ui/SearchInput.svelte';
  import CoverTile from '../../components/ui/CoverTile.svelte';
  import ScanFolderList from './ScanFolderList.svelte';
  // The scan screen's decisions live in a plain module so they can be tested
  // without opening the app — see scan.test.js, where each case is a mistake
  // that actually reached a build.
  import {
    buildGroups,
    contentsLabel,
    fillMissingAppIds,
    isEmptyResult,
    normPath,
    plannedGames,
    rootNameFor
  } from '../../lib/scan.js';

  export let scanning = false;

  let open = false;
  let scanResults = null;
  let scanFilter = '';
  let scanType = 'all';
  let selected = new Set();
  let selectedCount = 0; // reactive mirror of selected.size
  let showTracked = false; // include saves already being tracked
  // Folders with nothing in them are hidden by default — a fifth of a real
  // machine's results, mostly userdata shells Steam creates for every game
  // you own. Kept reachable, since tracking a folder before the game's first
  // save is a legitimate thing to want.
  let showEmpty = false;
  // Which game's folder list is open. One at a time: the panel spans the grid
  // and several open at once turns the tiles into a wall of paths.
  let expandedGroup = null;

  export async function start() {
    scanning = true;
    open = true;
    scanResults = null;
    justTracked = [];
    selected = new Set();
    selectedCount = 0;
    try {
      const results = (await api.get('/api/presets/scan')) ?? [];
      // A list, always. Anything else is not a scan, and reading one as a
      // list failed with "i is not iterable" — which says nothing.
      if (!Array.isArray(results)) throw new Error($t('home.scan.badResponse'));
      fillMissingAppIds(results);
      // Tracked under the name the scan gave (trackAs): the game's id is made
      // from it, and the same folder on another device gives the same one.
      scanResults = results.map((r) => ({ ...r, trackAs: r.name, name: shownName(r.name) }));
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      scanning = false;
    }
  }

  function close() {
    open = false;
    scanResults = null;
  }

  function onKeydown(e) {
    if (e.key === 'Escape' && open) close();
  }

  // Dismissing a scan result. The exclude list already existed, but only as a
  // folder picker buried in Settings — which meant answering "stop offering
  // me this" required leaving the scan, then finding and re-typing a path you
  // were just looking at. The decision is made here, looking at the result,
  // so it should be actionable here.
  let excluding = null;
  function excludeResult(item) {
    selected.delete(item.id);
    selected = selected;
    withUndo({
      message: $t('home.scan.excludeToast', { name: item.name }),
      keys: [`scan:${item.savePath}`],
      stillThere: () => (scanResults ?? []).some((r) => r.id === item.id),
      run: async () => {
        excluding = item.id;
        try {
          // Read-modify-write against current settings rather than a stored copy:
          // the scan overlay can be open for a while, and clobbering a change
          // made elsewhere in the meantime would be a silent settings loss.
          const current = await api.get('/api/settings');
          const paths = current.excludePaths ?? [];
          if (!paths.includes(item.savePath)) {
            // The store has to take the result, not just the server. The Settings
            // view builds its form by cloning these settings and saves the whole
            // object back, so leaving a stale copy here means the next save from
            // that form writes the old exclusion list over this one — and the file
            // this was meant to keep out of sync quietly starts syncing again.
            settings.set(await api.post('/api/settings', { excludePaths: [...paths, item.savePath] }));
          }
          scanResults = (scanResults ?? []).filter((r) => r.id !== item.id);
        } finally {
          excluding = null;
        }
      }
    });
  }

  // Tracked from this window: counted at once, before the list of games has
  // caught up.
  let justTracked = [];
  $: trackedPaths = new Set([...$gameList.map((g) => g.savePath), ...justTracked].map(normPath));
  $: isTracked = (r) => trackedPaths.has(normPath(r.savePath));

  // Off means no empty folders. It said that before and did not do it: a game
  // whose folders are ALL empty was kept anyway, so the toggle hid some empty
  // tiles and left others sitting there. Keeping a title visible is worth less
  // than a control that behaves, and nothing is lost — the count beside the
  // toggle says how many are hidden and one click brings them back. Empty
  // folders are out of the pool entirely unless asked for, so the tab counts
  // match what the grid shows rather than counting rows nobody can see.
  // Less anything excluded in the last few seconds, which Undo can still bring back.
  $: visibleResults = (scanResults ?? []).filter((r) => !$hiddenKeys.has(`scan:${r.savePath}`));
  $: scanPool = showEmpty ? visibleResults : visibleResults.filter((r) => !isEmptyResult(r));
  $: emptyCount = visibleResults.filter(isEmptyResult).length;

  $: filteredResults = scanPool.filter((r) => {
    if (!showTracked && trackedPaths.has(normPath(r.savePath))) return false;
    if (scanType !== 'all' && r.type !== scanType) return false;
    if (scanFilter && !`${r.name} ${r.savePath}`.toLowerCase().includes(scanFilter.toLowerCase())) return false;
    return true;
  });
  // Keep the saves you can actually add at the top and push already-tracked
  // ones below a divider — with "Show tracked" on, interleaving them buries
  // the actionable entries in a wall of tiles.
  $: allGroups = buildGroups(filteredResults, trackedPaths);
  $: availableGroups = allGroups.filter((g) => !trackedPaths.has(normPath(g.primary.savePath)));
  $: trackedGroups = allGroups.filter((g) => trackedPaths.has(normPath(g.primary.savePath)));
  $: orderedGroups = [...availableGroups, ...trackedGroups];
  $: scanCounts = {
    all: scanPool.length,
    emulator: scanPool.filter((r) => r.type === 'emulator').length,
    repack: scanPool.filter((r) => r.type === 'repack').length,
    game: scanPool.filter((r) => r.type === 'game').length
  };

  function toggleSelect(id) {
    if (selected.has(id)) selected.delete(id);
    else selected.add(id);
    selected = selected; // trigger reactivity
    selectedCount = selected.size;
  }
  // Clicking a game picks the folders the daemon suggests for it — the save
  // folder plus anything sitting beside it that belongs to the same save.
  // Folders it flagged as already covered, or as another install's leftovers,
  // are left for you to tick yourself.
  function toggleGroup(group) {
    const on = group.suggested.every((m) => selected.has(m.id));
    for (const m of group.suggested) {
      if (on) selected.delete(m.id);
      else selected.add(m.id);
    }
    selected = selected;
    selectedCount = selected.size;
  }
  const groupSelected = (group, sel) => group.members.some((m) => sel.has(m.id));
  function selectAllVisible() {
    for (const g of availableGroups) for (const m of g.suggested) selected.add(m.id);
    selected = selected;
    selectedCount = selected.size;
  }
  function clearSelection() {
    selected = new Set();
    selectedCount = 0;
  }

  // Track one game from a set of folders: the first is the save folder and the
  // rest become its extra locations. Adding a location can legitimately fail —
  // the daemon refuses one that sits inside the save folder, because two
  // locations over the same files fight over them — so those are collected and
  // reported rather than swallowed.
  async function trackAsOneGame(primary, extras) {
    const created = await api.post('/api/games', {
      name: primary.trackAs,
      savePath: primary.savePath,
      appId: primary.appId ?? ''
    });
    const gameId = created?.id;
    const failed = [];
    if (gameId) {
      const taken = new Set();
      for (const e of extras) {
        try {
          await api.post(`/api/games/${gameId}/roots`, {
            name: rootNameFor(e.savePath, taken),
            path: e.savePath
          });
        } catch (err) {
          failed.push(`${e.savePath}: ${err.message}`);
        }
      }
    }
    return { gameId, failed };
  }

  // What was just tracked counts as tracked: hidden, or among the tracked ones
  // with "Show tracked" on. Taken out of the results instead, the only save
  // found left a window saying that nothing was detected.
  function consumeRows(ids) {
    justTracked = [...justTracked, ...(scanResults ?? []).filter((r) => ids.has(r.id)).map((r) => r.savePath)];
    for (const id of ids) selected.delete(id);
    selected = selected;
    selectedCount = selected.size;
  }

  async function trackGroup(group) {
    const [primary, ...extras] = group.suggested;
    try {
      const { failed } = await trackAsOneGame(primary, extras);
      consumeRows(new Set(group.suggested.map((m) => m.id)));
      if (failed.length > 0) {
        toast($t('home.scan.trackPartialFail', { name: primary.name, n: failed.length, detail: failed[0] }), 'error');
      } else if (extras.length > 0) {
        toast($t('home.scan.trackedAcrossFolders', { name: primary.name, n: extras.length + 1 }), 'success');
      } else {
        toast($t('common.nowTracking', { name: primary.name }), 'success');
      }
    } catch (e) {
      toast(e.message, 'error');
    }
  }

  async function trackSelected() {
    const items = (scanResults ?? []).filter((r) => selected.has(r.id));
    if (items.length === 0) return;

    // Folders of one game go in as one game with locations, not as several
    // games that happen to share a name. That is the whole point of grouping:
    // tracking Scores, Tracks and Profiles separately gives you three library
    // entries that each sync a third of a save.
    let games = 0;
    let locations = 0;
    const problems = [];
    for (const { primary, extras } of plannedGames(items)) {
      try {
        const { failed } = await trackAsOneGame(primary, extras);
        games++;
        locations += extras.length - failed.length;
        problems.push(...failed);
      } catch (e) {
        problems.push(`${primary.name}: ${e.message}`);
      }
    }

    consumeRows(new Set(items.map((i) => i.id)));
    clearSelection();
    toast(
      locations > 0 ? $t('home.scan.trackedGamesWithExtras', { n: games, m: locations }) : $t('home.scan.trackedGames', { n: games }),
      problems.length > 0 ? 'error' : 'success'
    );
    if (problems.length > 0) toast(problems[0], 'error');
    if (filteredResults.length === 0) close();
  }

  // The escape hatch: fold whatever is ticked into one game, whatever the
  // daemon decided. It gets the grouping right most of the time and cannot get
  // it right always — two folders of one game with unrelated names and no
  // AppID have nothing to match on.
  async function mergeSelectedIntoOneGame() {
    const items = (scanResults ?? []).filter((r) => selected.has(r.id));
    if (items.length < 2) return;
    // The most recently written folder leads, matching how the daemon picks a
    // group's primary — the freshest is the save actually being played.
    const ordered = [...items].sort((a, b) => (b.latestMtime ?? 0) - (a.latestMtime ?? 0));
    const [primary, ...extras] = ordered;
    try {
      const { failed } = await trackAsOneGame(primary, extras);
      consumeRows(new Set(items.map((i) => i.id)));
      clearSelection();
      if (failed.length > 0) toast($t('home.scan.mergedPartialFail', { name: primary.name, n: failed.length, detail: failed[0] }), 'error');
      else toast($t('home.scan.trackedAcrossFolders', { name: primary.name, n: items.length }), 'success');
      if (filteredResults.length === 0) close();
    } catch (e) {
      toast(e.message, 'error');
    }
  }

  $: typeLabels = { emulator: $t('home.scan.type.emulator'), repack: $t('home.scan.type.repack'), game: $t('home.scan.type.game') };
  const typeIcon = (t) => (t === 'emulator' ? Joystick : t === 'repack' ? Package : Gamepad2);
  $: typeTabs = [
    ['all', $t('home.scan.tab.all')],
    ['game', $t('home.scan.tab.games')],
    ['emulator', $t('home.scan.tab.emulators')],
    ['repack', $t('home.scan.tab.repacks')]
  ];
</script>

<svelte:window on:keydown={onKeydown} />

{#if open}
  <Modal title={$t('home.scan.title')} icon={ScanSearch} onClose={close} width={920} height="min(82 * var(--vh), 860px)">
    <svelte:fragment slot="sub">
      {#if scanning}{$t('home.scan.subScanning')}{:else if emptyCount > 0 && !showEmpty}{$t('home.scan.foundSummaryEmpty', { n: scanCounts.all, m: availableGroups.length, e: emptyCount })}{:else}{$t('home.scan.foundSummary', { n: scanCounts.all, m: availableGroups.length })}{/if}
    </svelte:fragment>

    {#if scanning}
      <div class="scanning" role="status">
        <span class="pulse" aria-hidden="true">
          <span class="ring"></span>
          <span class="ring second"></span>
          <span class="core"><ScanSearch size={26} /></span>
        </span>
        <p class="scan-title">{$t('home.scan.scanningDetail')}</p>
      </div>
    {:else}
      <div class="toolbar">
        <SearchInput placeholder={$t('home.scan.filterPlaceholder')} bind:value={scanFilter} />
        <FilterTabs options={typeTabs} counts={scanCounts} bind:value={scanType} />
        <label class="toggle" title={$t('home.scan.showTrackedTitle')}>
          <input type="checkbox" bind:checked={showTracked} />
          {$t('home.scan.showTracked')}
        </label>
        {#if emptyCount > 0}
          <label class="toggle" title={$t('home.scan.showEmptyTitle')}>
            <input type="checkbox" bind:checked={showEmpty} />
            {$t('home.scan.showEmpty', { n: emptyCount })}
          </label>
        {/if}
      </div>

      <div class="list">
        <div class="grid">
          {#each orderedGroups as group, i (group.id)}
            {@const item = group.primary}
            {@const tracked = isTracked(item)}
            {#if i === availableGroups.length && trackedGroups.length > 0}
              <div class="divider">
                {$t('home.scan.alreadyTracked', { n: trackedGroups.length })}
              </div>
            {/if}
            <!--
              Asked for whenever there is anything to ask about. Gating this on an
              App ID skipped exactly the games the name lookup exists to serve: a
              title sold only on GOG or itch has none, so no request was ever made.
              The daemon answers 404 when it finds nothing and the tile falls back
              to the name, so asking costs a cached miss and nothing more.
            -->
            <CoverTile
              name={item.name}
              title={item.savePath}
              src={coverURL(item.appId, true, item.name, item.titleId)}
              icon={typeIcon(item.type)}
              selected={groupSelected(group, selected)}
              badge={typeLabels[item.type] ?? item.type}
              stamp={tracked ? $t('home.scan.tracked') : ''}
              dimmed={tracked}
              faded={isEmptyResult(item)}
              meta={contentsLabel(item)}
              metaTitle={item.savePath}
              on:activate={() => toggleGroup(group)}
            >
              <svelte:fragment slot="hover">
                <button class="btn small primary" on:click|stopPropagation={() => trackGroup(group)}>
                  {group.suggested.length > 1 ? $t('home.scan.trackAll', { n: group.suggested.length }) : $t('home.scan.track')}
                </button>
                <button
                  class="btn small"
                  disabled={excluding === item.id}
                  title={$t('home.scan.excludeTitle')}
                  on:click|stopPropagation={() => excludeResult(item)}
                >
                  {excluding === item.id ? $t('home.scan.excluding') : $t('home.scan.exclude')}
                </button>
              </svelte:fragment>
              {#if group.extras.length > 0}
                <button
                  class="folders"
                  class:open={expandedGroup === group.id}
                  on:click|stopPropagation={() => (expandedGroup = expandedGroup === group.id ? null : group.id)}
                >
                  <Chevron open={expandedGroup === group.id} size={12} /> {$t('home.scan.foundInFolders', { n: group.members.length })}
                  {#if group.suggested.length > 1}<span class="folders-hint">{$t('home.scan.oneSave', { n: group.suggested.length })}</span>{/if}
                </button>
              {/if}
            </CoverTile>

            {#if expandedGroup === group.id}
              <ScanFolderList {group} {selected} {trackedPaths} on:toggle={(e) => toggleSelect(e.detail)} />
            {/if}
          {:else}
            <div class="empty-grid">
              {#if scanCounts.all === 0}{$t('home.scan.emptyNothingDetected')}
              {:else if scanFilter || scanType !== 'all'}{$t('home.scan.emptyNoMatches')}
              {:else}{$t('home.scan.emptyAllTracked')}{/if}
            </div>
          {/each}
        </div>
      </div>

      <ModalFoot>
        <div class="actions">
          <button class="btn small" on:click={selectAllVisible} disabled={availableGroups.length === 0}>{$t('home.scan.selectAll', { n: availableGroups.length })}</button>
          {#if selectedCount > 0}
            <button class="btn small" on:click={clearSelection}>{$t('home.scan.clear')}</button>
          {/if}
        </div>
        <!-- Both tracking actions sit together on the right: they are the
             two answers to the same question — one game or several — and
             splitting them across the bar made the merge read as a filter. -->
        <div class="actions">
          {#if selectedCount > 1}
            <button
              class="btn primary"
              title={$t('home.scan.trackAsOneTitle')}
              on:click={mergeSelectedIntoOneGame}
            >
              {$t('home.scan.trackAsOne')}
            </button>
          {/if}
          <button class="btn primary" disabled={selectedCount === 0} on:click={trackSelected}>
            {$t('home.scan.trackSelected', { n: selectedCount })}
          </button>
        </div>
      </ModalFoot>
    {/if}
  </Modal>
{/if}

<style>
  .toolbar {
    display: flex;
    gap: 10px 12px;
    padding: 14px 22px;
    align-items: center;
    flex-wrap: wrap;
  }
  .scanning {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 6px;
    padding: 40px 20px;
    text-align: center;
  }
  .pulse {
    position: relative;
    width: 120px;
    height: 120px;
    display: grid;
    place-items: center;
    margin-bottom: 10px;
  }
  .ring {
    position: absolute;
    inset: 0;
    border-radius: 50%;
    border: 1.5px solid rgba(var(--accent-rgb), 0.45);
    animation: spread 2.2s cubic-bezier(0.2, 0.7, 0.2, 1) infinite;
  }
  .ring.second {
    animation-delay: 1.1s;
  }
  @keyframes spread {
    from {
      transform: scale(0.45);
      opacity: 1;
    }
    to {
      transform: scale(1);
      opacity: 0;
    }
  }
  .core {
    width: 60px;
    height: 60px;
    border-radius: calc(18px * var(--round, 1));
    display: grid;
    place-items: center;
    background: var(--accent-fill);
    color: var(--on-accent);
    box-shadow: 0 0 0 6px rgba(var(--accent-rgb), 0.18);
  }
  .scan-title {
    font-size: var(--text-base);
    color: var(--text-dim);
  }
  .toggle {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 30px;
    padding: 0 12px 0 9px;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: transparent;
    font-size: var(--text-md);
    color: var(--text-dim);
    white-space: nowrap;
    cursor: pointer;
    transition:
      background 0.12s,
      border-color 0.12s,
      color 0.12s;
  }
  .toggle:hover {
    background: var(--bg-hover);
    color: var(--text);
  }
  .toggle:has(input:checked) {
    background: var(--bg-active);
    border-color: var(--border-strong);
    color: var(--text);
  }
  /* A notch smaller than the app-wide 17px: this one sits in a compact pill
     next to 0.85rem text, and the full-size circle makes the pill taller
     than the buttons beside it. */
  .toggle input {
    width: 15px;
    height: 15px;
  }
  .list {
    flex: 1;
    overflow-y: auto;
    padding: 4px 22px 8px;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(140px, 1fr));
    gap: 16px;
  }
  /* Full-width heading separating the already-tracked group from the saves
     you can still add. */
  .divider {
    grid-column: 1 / -1;
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 10px 0 2px;
    color: var(--text-faint);
    font-size: var(--text-md);
    font-weight: 600;
  }
  .divider::after {
    content: '';
    flex: 1;
    height: 1px;
    background: var(--border);
  }
  /* ── A game found in more than one place ───────────────────────── */
  .folders {
    margin-top: 4px;
    width: 100%;
    background: none;
    border: 0;
    padding: 2px 0;
    font-size: var(--text-xs);
    color: var(--accent-text);
    cursor: pointer;
    text-align: center;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .folders:hover,
  .folders.open {
    text-decoration: underline;
  }
  .folders-hint {
    color: var(--text-faint);
  }
  .empty-grid {
    grid-column: 1 / -1;
    text-align: center;
    color: var(--text-faint);
    padding: 50px 20px;
  }
  .actions {
    display: flex;
    gap: 8px;
    align-items: center;
  }
</style>
