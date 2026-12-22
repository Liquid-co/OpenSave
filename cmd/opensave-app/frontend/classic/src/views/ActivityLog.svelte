<script>
  import { slidingIndicator } from '../lib/motion.js';
  import { onDestroy } from 'svelte';
  import Check from 'lucide-svelte/icons/check';
  import Dot from 'lucide-svelte/icons/dot';
  import Exclamation from 'lucide-svelte/icons/triangle-alert';
  import X from 'lucide-svelte/icons/x';
  import { logEntries, gameList, navigate, toast } from '../lib/stores.js';
  import { asText, feedByDay, filterEntries, linkGames } from '../lib/activity.js';
  import { t as i18n, dateLocale } from '../lib/i18n.js';
  import SearchInput from '../components/ui/SearchInput.svelte';
  import FilterTabs from '../components/ui/FilterTabs.svelte';
  import Timeline from './activity/Timeline.svelte';

  // Timeline: what happened to the saves, game by game. Log: every line the
  // app wrote, for when something needs looking into.
  // The new interface keeps its own views under the same name ('games',
  // 'events'). This page shows the timeline for those, and keeps them until a
  // view is chosen here.
  const VIEW_KEY = 'opensave.activityView';
  const viewOf = (saved) => (saved === 'log' ? 'log' : 'timeline');
  let view = 'timeline';
  try {
    view = viewOf(localStorage.getItem(VIEW_KEY));
  } catch {}
  $: try {
    if (viewOf(localStorage.getItem(VIEW_KEY)) !== view) localStorage.setItem(VIEW_KEY, view);
  } catch {}

  // Remembered on this device only; nothing depends on them.
  const MODE_KEY = 'opensave.activityMode';
  let technical = false;
  try {
    technical = localStorage.getItem(MODE_KEY) === 'technical';
  } catch {}
  $: try {
    localStorage.setItem(MODE_KEY, technical ? 'technical' : 'feed');
  } catch {}

  let show = 'highlights';
  let query = '';
  $: problemCount = filterEntries($logEntries, { show: 'problems' }).length;
  $: shown = filterEntries($logEntries, { show, query });
  $: groups = feedByDay(shown, now);

  let now = new Date();
  const tick = setInterval(() => (now = new Date()), 60_000);
  onDestroy(() => clearInterval(tick));

  const icons = { success: Check, info: Dot, warn: Exclamation, error: X };
  const fmtClock = (t) => new Date(t).toLocaleTimeString(dateLocale(), { hour: 'numeric', minute: '2-digit' });
  const fmtStamp = (t) => new Date(t).toLocaleTimeString(dateLocale());

  async function copyShown() {
    try {
      await navigator.clipboard.writeText(asText(shown));
      toast($i18n('activity.copiedEntries', { n: shown.length }), 'success');
    } catch (e) {
      toast($i18n('activity.copyFailed', { error: e.message }), 'error');
    }
  }

  // The technical log sticks to the bottom as new entries arrive, like a
  // terminal. Implemented as an action (node is a local, uninstrumented
  // reference): assigning scrollTop on a bind:this variable would
  // $$invalidate it and loop the reactive flush forever, freezing the app.
  function autoscroll(node, _count) {
    const toBottom = () => queueMicrotask(() => (node.scrollTop = node.scrollHeight));
    toBottom();
    return { update: toBottom };
  }
</script>

<div class="head">
  <div class="title-row">
    <h2 class="page-title">{$i18n('sidebar.nav.activity')}</h2>
    <div class="segmented" role="tablist" aria-label={$i18n('activity.viewAria')} use:slidingIndicator={{ mode: 'fill' }}>
      <button role="tab" aria-selected={view === 'timeline'} class:on={view === 'timeline'} on:click={() => (view = 'timeline')}>{$i18n('activity.tabTimeline')}</button>
      <button role="tab" aria-selected={view === 'log'} class:on={view === 'log'} on:click={() => (view = 'log')}>{$i18n('activity.tabLog')}</button>
    </div>
  </div>
  {#if view === 'log'}
  <div class="controls">
    <FilterTabs
      options={[['highlights', $i18n('activity.filterHighlights')], ['all', $i18n('activity.filterAll')], ['problems', $i18n('activity.filterProblems')]]}
      counts={{ problems: problemCount }}
      bind:value={show}
    />
    <SearchInput placeholder={$i18n('activity.searchPlaceholder')} bind:value={query} />
    <label class="toggle" title={$i18n('activity.technicalTitle')}>
      <input type="checkbox" bind:checked={technical} />
      {$i18n('activity.technicalLog')}
    </label>
    <button class="btn small" disabled={shown.length === 0} on:click={copyShown} title={$i18n('activity.copyTitle')}>
      {$i18n('common.copy')}
    </button>
  </div>
  {/if}
</div>

{#if view === 'timeline'}
  <Timeline />
{:else if $logEntries.length === 0}
  <div class="card"><div class="empty"><h3>{$i18n('activity.emptyTitle')}</h3><p>{$i18n('activity.emptyBody')}</p></div></div>
{:else if shown.length === 0}
  <div class="card"><div class="empty"><h3>{$i18n('activity.noMatchTitle')}</h3><p>
        {#if query}{$i18n('activity.tryAnotherSearch')}{:else if show === 'problems'}{$i18n('activity.allQuiet')}{:else}{$i18n('activity.routineBefore')}<button class="linklike" on:click={() => (show = 'all')}>{$i18n('activity.routineLink')}</button>{$i18n('activity.routineAfter')}{/if}
      </p></div></div>
{:else if technical}
  <div class="card log" use:autoscroll={shown.length}>
    {#each shown as entry}
      <div class="line">
        <span class="stamp">{fmtStamp(entry.timestamp)}</span>
        <span class="level lvl-{entry.level}">{entry.level}</span>
        <span class="raw">{entry.message}</span>
      </div>
    {/each}
  </div>
{:else}
  <div class="feed">
    {#each groups as group (group.day)}
      <h4 class="day">{group.day}</h4>
      <div class="card entries">
        {#each group.entries as entry}
          <div class="entry lvl-{entry.level}">
            <span class="icon" aria-label={entry.level}><svelte:component this={icons[entry.level] ?? Dot} size={entry.level === 'info' ? 18 : 11} strokeWidth={entry.level === 'info' ? 3 : 3.2} /></span>
            <span class="msg">
              {#each linkGames(entry.message, $gameList) as part}
                {#if part.gameId}
                  <button class="game" on:click={() => navigate('game', { gameId: part.gameId })}>{part.text}</button>
                {:else}{part.text}{/if}
              {/each}
            </span>
            <span class="clock" title={new Date(entry.timestamp).toLocaleString(dateLocale())}>{fmtClock(entry.timestamp)}</span>
          </div>
        {/each}
      </div>
    {/each}
  </div>
{/if}

<style>
  .title-row {
    display: flex;
    align-items: center;
    gap: 14px;
  }
  .segmented {
    display: inline-flex;
    border: 1px solid var(--border-strong);
    border-radius: 9px;
    overflow: hidden;
  }
  .segmented button {
    padding: 6px 14px;
    background: var(--bg);
    border: none;
    border-left: 1px solid var(--border-strong);
    color: var(--text-dim);
    font: inherit;
    font-size: 0.84rem;
    cursor: pointer;
  }
  .segmented button:first-child {
    border-left: none;
  }
  .segmented button.on {
    background: var(--accent-soft);
    color: var(--text);
    font-weight: 600;
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
    margin-bottom: 18px;
  }
  .controls {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
  }
  .toggle {
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: 0.85rem;
    color: var(--text-dim);
    cursor: pointer;
    white-space: nowrap;
  }
  .toggle input {
    width: 15px;
    height: 15px;
  }
  .linklike {
    background: none;
    border: none;
    padding: 0;
    font: inherit;
    color: var(--accent-text);
    cursor: pointer;
  }

  /* Feed */
  .feed {
    display: flex;
    flex-direction: column;
  }
  .day {
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-faint);
    margin: 18px 0 8px;
  }
  .day:first-child {
    margin-top: 0;
  }
  .entries {
    padding: 4px 0;
  }
  .entry {
    --tone: var(--text-faint);
    --tone-bg: rgba(158, 158, 168, 0.12);
    display: flex;
    align-items: baseline;
    gap: 12px;
    padding: 8px 16px;
    font-size: 0.88rem;
    line-height: 1.45;
  }
  .entry + .entry {
    border-top: 1px solid var(--border);
  }
  .entry.lvl-success {
    --tone: var(--success);
    --tone-bg: rgba(var(--success-rgb), 0.13);
  }
  .entry.lvl-warn {
    --tone: var(--warn);
    --tone-bg: rgba(var(--warn-rgb), 0.13);
  }
  .entry.lvl-error {
    --tone: var(--danger);
    --tone-bg: rgba(var(--danger-rgb), 0.16);
  }
  .icon {
    width: 18px;
    height: 18px;
    flex-shrink: 0;
    align-self: center;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border-radius: 50%;
    font-size: 0.7rem;
    font-weight: 800;
    color: var(--tone);
    background: var(--tone-bg);
  }
  .msg {
    flex: 1;
    min-width: 0;
    color: var(--text);
    word-break: break-word;
    user-select: text;
  }
  .lvl-warn .msg,
  .lvl-error .msg {
    color: var(--tone);
  }
  .game {
    background: none;
    border: none;
    padding: 0;
    font: inherit;
    font-weight: 600;
    color: inherit;
    cursor: pointer;
    text-decoration: underline;
    text-decoration-color: var(--border-strong);
    text-underline-offset: 2px;
  }
  .game:hover {
    color: var(--accent-text);
    text-decoration-color: currentColor;
  }
  .clock {
    flex-shrink: 0;
    font-size: 0.75rem;
    color: var(--text-faint);
    font-variant-numeric: tabular-nums;
  }

  /* Technical log: the entries exactly as written, oldest first. */
  .log {
    height: calc(100vh - var(--titlebar-h) - var(--statusbar-h) - 130px);
    overflow-y: auto;
    font-family: 'Cascadia Code', 'Consolas', monospace;
    font-size: 0.8rem;
    padding: 14px;
  }
  .line {
    display: flex;
    gap: 10px;
    padding: 2px 0;
    align-items: baseline;
  }
  .stamp {
    color: var(--text-faint);
    flex-shrink: 0;
  }
  .level {
    width: 56px;
    flex-shrink: 0;
    font-weight: 600;
    color: var(--text-dim);
  }
  .level.lvl-success {
    color: var(--success);
  }
  .level.lvl-warn {
    color: var(--warn);
  }
  .level.lvl-error {
    color: var(--danger);
  }
  .raw {
    color: var(--text);
    word-break: break-word;
    user-select: text;
  }
</style>
