<script>
  // The bell in the title bar, and what is behind it: everything waiting on
  // you, and what happened lately, with a count of both on the bell. See
  // lib/notifications.js for what goes in and when it counts as read.
  import { onDestroy } from 'svelte';
  import Bell from 'lucide-svelte/icons/bell';
  import TriangleAlert from 'lucide-svelte/icons/triangle-alert';
  import Heart from 'lucide-svelte/icons/heart';
  import Info from 'lucide-svelte/icons/info';
  import X from 'lucide-svelte/icons/x';
  import CoverImage from './CoverImage.svelte';
  import { unfold } from '../lib/motion.js';
  import { api, gameCover } from '../lib/api.js';
  import { stateLoaded, games, conflicts, locationConflicts, waitingThere, pairingRequests, cloudOffers, newGames, navigate, activityTick, availableUpdate } from '../lib/stores.js';
  import {
    waitingOnYou,
    waitingText,
    happened,
    badgeCount,
    loadSeenAt,
    saveSeenAt,
    exampleEvents,
    loadCleared,
    saveCleared,
    canDismiss,
    notCleared,
    dismissOne,
    clearAllHappened
  } from '../lib/notifications.js';
  import { whenLabel } from '../lib/snapshots.js';
  import { fmtSize } from '../lib/format.js';
  import { loadAsked, saveAsked, hoursPlayed, timeToAsk, supportLine } from '../lib/support.js';
  import { timeAgoParts } from '../lib/timeago.js';
  import { t } from '../lib/i18n.js';

  // timeAgo's facts as a catalog key and its params, ready for $t.
  const agoKey = (at, now = Date.now()) => {
    const p = timeAgoParts(at, now);
    if (p.kind === 'invalid') return { text: p.text };
    const { kind, ...params } = p;
    return { key: 'timeAgo.' + kind, params };
  };

  // A say-piece ({key, params} or {text}) in the reader's words. Only ever
  // called from the reactive statements below, so a language switch
  // re-renders the panel.
  const said = (s) => (s ? (s.key ? $t(s.key, s.params) : s.text) : '');

  // The bell's happened-entries are built in lib/notifications.js's happened()
  // out of describe() (lib/timeline.js), in English; the same kinds, in the
  // same order, are mapped here to the catalog Timeline uses (see
  // locales/en.json, "activity.event."), so the bell says them in the
  // reader's language too. icon and tone stay the entry's.
  function happenedSay(it, now, say) {
    const loc = it.detail && it.kind !== 'restored' ? /^in its "(.+)" location$/.exec(it.detail) : null;
    const where = !it.detail || it.kind === 'restored' ? '' : loc ? say('activity.event.inLocation', { root: loc[1] }) : ` ${it.detail}`;
    const device = it.device ?? '';
    switch (it.kind) {
      case 'received':
        return {
          title: it.files ? { key: 'activity.event.received', params: { n: it.files, device, where } } : { key: 'activity.event.receivedAny', params: { device, where } },
          detail: it.bytes ? { text: fmtSize(it.bytes) } : null
        };
      case 'deleted':
        return { title: it.files ? { key: 'activity.event.deleted', params: { n: it.files, device, where } } : { key: 'activity.event.deletedAny', params: { device, where } }, detail: null };
      case 'restored': {
        const at = (it.detail ?? '').split('|')[1];
        return { title: at ? { key: 'activity.event.restoredWhen', params: { when: whenLabel(at, new Date(now)) } } : { key: 'activity.event.restored', params: {} }, detail: null };
      }
      case 'cloud-pulled':
        return { title: { key: 'activity.event.cloudPulled', params: { device } }, detail: null };
      case 'emptied':
        return { title: { key: 'activity.event.emptied', params: { where } }, detail: it.files ? { key: 'activity.event.keptElsewhere', params: { n: it.files } } : null };
      case 'conflict':
        return { title: { key: 'activity.event.conflict', params: { device, where } }, detail: { key: 'activity.event.neededDecision', params: {} } };
      case 'auto-sync-off':
        return { title: { key: 'activity.event.autoSyncOff', params: { device } }, detail: { key: 'activity.event.onAllDevices', params: {} } };
      case 'auto-sync-on':
        return { title: { key: 'activity.event.autoSyncOn', params: { device } }, detail: { key: 'activity.event.onAllDevices', params: {} } };
      default:
        return null;
    }
  }

  // happened() keeps a sentence that opens with a device's name as it is,
  // and lowercases any other first word after the game's name — same here.
  const lead = (text, device) => (device && text.startsWith(device) ? text : text[0].toLowerCase() + text.slice(1));

  let open = false;
  let items = [];
  let report = []; // how long each game was played, and where
  let seenAt = loadSeenAt();
  let cleared = loadCleared();
  let bell;
  let panel;

  async function load() {
    try {
      const activity = await api.get('/api/activity?limit=120');
      items = activity.items ?? [];
      report = activity.games ?? [];
    } catch {
      // Nothing to add: the questions still show.
    }
  }
  // Asked once the app has its state: the bell is drawn before the daemon
  // is reached, and a request then would fail and leave the list empty.
  const stopLoaded = stateLoaded.subscribe((ready) => ready && load());
  let pending = null;
  const stop = activityTick.subscribe((n) => {
    if (!n) return;
    clearTimeout(pending);
    pending = setTimeout(load, 700);
  });
  let now = Date.now();
  const tick = setInterval(() => (now = Date.now()), 60_000);
  onDestroy(() => {
    stopLoaded();
    stop();
    clearTimeout(pending);
    clearInterval(tick);
  });

  $: allWaiting = waitingOnYou({
    games: $games,
    conflicts: $conflicts,
    locationConflicts: $locationConflicts,
    waitingThere: $waitingThere,
    pairingRequests: $pairingRequests,
    cloudOffers: $cloudOffers,
    newGames: $newGames,
    update: $availableUpdate
  });
  // Support, asked for now and then (lib/support.js). An update waits on
  // nobody, so it does not hold it up.
  let asked = loadAsked();
  $: hours = hoursPlayed($games, report);
  $: {
    const step = timeToAsk(hours, asked, allWaiting.filter((w) => !w.id.startsWith('update:')).length);
    if (step) asked = saveAsked({ at: Date.now(), step });
  }
  $: support = supportLine({ hours, asked, seenAt, now }, $t, { view: 'settings', params: { tab: 'support' } });
  $: allEvents = [...$exampleEvents, ...happened(items, $games, seenAt, now), ...support].sort((a, b) => b.atMs - a.atMs);
  // The same cases, said in the reader's language (lib/notifications.js's
  // waitingText returns them in waitingOnYou's order). Bind each item's words
  // BEFORE filtering, so clearing one cannot shift the pairs out of step.
  $: waitingWords = waitingText(
    {
      games: $games,
      conflicts: $conflicts,
      locationConflicts: $locationConflicts,
      waitingThere: $waitingThere,
      pairingRequests: $pairingRequests,
      cloudOffers: $cloudOffers,
      newGames: $newGames,
      update: $availableUpdate
    },
    $t
  );
  $: waitingAll = allWaiting.map((w, i) => ({ ...w, line: said(waitingWords[i]?.title), dline: said(waitingWords[i]?.detail) }));
  // What is shown, and counted on the bell: what has not been cleared.
  $: waiting = notCleared(waitingAll, cleared);
  $: events = notCleared(allEvents, cleared);
  // The raw activity items the bell's entries were built from, by their id
  // (kind:gameId:atMs), so each entry's words can be said again localized.
  $: rawById = new Map(items.map((it) => [`${it.kind}:${it.gameId}:${it.atMs}`, it]));
  $: eventsShown = events.map((e) => {
    if (e.example) {
      const what = lead($t('activity.event.received', { n: 3, device: 'Steam Deck', where: '' }), 'Steam Deck');
      return { ...e, line: $t('notifications.event.gameLine', { game: 'Hades', what }), detail: $t('notifications.example.detail') };
    }
    if (e.kind === 'support') return { ...e, line: e.title };
    const it = rawById.get(e.id);
    const s = it ? happenedSay(it, now, $t) : null;
    const game = $games[e.gameId]?.name;
    return {
      ...e,
      line: s && game ? $t('notifications.event.gameLine', { game, what: lead(said(s.title), it.device) }) : e.title,
      detail: s ? (s.detail ? said(s.detail) : '') : e.detail
    };
  });
  $: count = badgeCount(waiting, events);
  $: listed = new Set([...allWaiting, ...allEvents].map((it) => it.id));

  function dismiss(item) {
    cleared = dismissOne(cleared, item.id, listed);
    saveCleared(cleared);
  }
  function clearAll() {
    cleared = clearAllHappened(cleared, Date.now(), listed);
    saveCleared(cleared);
    exampleEvents.set([]);
  }

  // Opened and then closed, everything shown has been seen. Marked on
  // closing, so the dots are still there to read while the panel is open.
  function toggle() {
    if (open) close();
    else open = true;
  }
  function close() {
    open = false;
    seenAt = Date.now();
    saveSeenAt(seenAt);
    exampleEvents.set([]); // seen, and only ever an example
  }
  function markAllRead() {
    seenAt = Date.now();
    saveSeenAt(seenAt);
  }
  function go(item) {
    close();
    if (item.go) navigate(item.go.view, item.go.params ?? {});
  }
  function outside(e) {
    if (open && !panel?.contains(e.target) && !bell?.contains(e.target)) close();
  }
  const initials = (name = '') => name.split(/\s+/).map((w) => w[0]).join('').slice(0, 2).toUpperCase();
  const iso = (ms) => (ms == null ? '' : new Date(ms).toISOString());
</script>

<svelte:window on:mousedown={outside} on:keydown={(e) => open && e.key === 'Escape' && close()} />

<div class="hub" style="--wails-draggable: no-drag">
  <button
    bind:this={bell}
    class="bell"
    class:has={count > 0}
    on:click={toggle}
    title={count ? $t('notifications.countTitle', { n: count }) : $t('notifications.title')}
    aria-label={count ? $t('notifications.countAria', { n: count }) : $t('notifications.title')}
    aria-expanded={open}
  >
    <Bell size={14} />
    {#if count}{#key count}<span class="badge">{count > 9 ? '9+' : count}</span>{/key}{/if}
  </button>

  {#if open}
    <!-- Unfolds out of the bell and folds back into it (lib/motion.js). -->
    <div class="panel" bind:this={panel} role="dialog" aria-label={$t('notifications.title')} transition:unfold>
      <div class="head">
        <span class="title">{$t('notifications.title')}</span>
        {#if events.some((e) => e.unread)}
          <button class="linklike" on:click={markAllRead}>{$t('notifications.markAllRead')}</button>
        {/if}
      </div>
      <div class="scroll">
        {#if waiting.length}
          <div class="section">{$t('notifications.needsYou')}</div>
          {#each waiting as w, i (w.id)}
            <div class="row">
            <button class="item tone-{w.tone}" class:dismissable={canDismiss(w)} style="--i: {i}" on:click={() => go(w)}>
              {#if w.gameId && $games[w.gameId]}
                <span class="thumb"><span class="initials">{initials($games[w.gameId].name)}</span><CoverImage src={gameCover($games[w.gameId])} alt="" /></span>
              {:else}
                <span class="thumb icon"><svelte:component this={w.tone === 'warn' ? TriangleAlert : Info} size={15} /></span>
              {/if}
              <span class="text"><span class="t">{w.line}</span><span class="d">{w.dline}</span></span>
            </button>
            {#if canDismiss(w)}
              <button class="dismiss" title={$t('common.dismiss')} aria-label="{$t('common.dismiss')}: {w.title}" on:click={() => dismiss(w)}><X size={13} /></button>
            {/if}
            </div>
          {/each}
        {/if}
        {#if events.length}
          <div class="section section-row">
            <span>{$t('notifications.earlier')}</span>
            <button class="linklike" on:click={clearAll} title={$t('notifications.clearAllTitle')}>{$t('notifications.clearAll')}</button>
          </div>
          {#each eventsShown as e, i (e.id)}
            {@const w = agoKey(iso(e.atMs), now)}
            <div class="row">
            <button class="item dismissable" class:unread={e.unread} class:support={e.kind === 'support'} style="--i: {Math.min(waiting.length + i, 10)}" on:click={() => go(e)}>
              {#if e.example}
                <span class="thumb icon"><Info size={15} /></span>
              {:else if e.kind === 'support'}
                <span class="thumb icon"><Heart size={15} /></span>
              {:else}
                <span class="thumb"><span class="initials">{initials($games[e.gameId]?.name)}</span><CoverImage src={gameCover($games[e.gameId])} alt="" /></span>
              {/if}
              <span class="text">
                <span class="t">{e.line}</span>
                <span class="d">{e.detail ? `${e.detail} · ` : ''}{w.text ?? $t(w.key, w.params)}</span>
              </span>
              {#if e.unread}<span class="dot" aria-label={$t('notifications.unread')}></span>{/if}
            </button>
            <button class="dismiss" title={$t('common.dismiss')} aria-label="{$t('common.dismiss')}: {e.title}" on:click={() => dismiss(e)}><X size={13} /></button>
            </div>
          {/each}
        {/if}
        {#if !waiting.length && !events.length}
          <div class="empty">{$t('notifications.empty')}</div>
        {/if}
      </div>
      <div class="foot">
        <button class="linklike" on:click={() => go({ go: { view: 'activity' } })}>{$t('notifications.seeAll')}</button>
      </div>
    </div>
  {/if}
</div>

<style>
  .hub {
    position: relative;
    height: 100%;
    display: flex;
    align-items: center;
  }
  .bell {
    position: relative;
    width: 34px;
    height: 26px;
    margin-right: 6px;
    border: none;
    border-radius: 6px;
    background: transparent;
    color: var(--text-dim);
    display: grid;
    place-items: center;
    cursor: pointer;
    transition:
      background 0.12s,
      color 0.12s,
      transform 0.16s cubic-bezier(0.2, 0.7, 0.2, 1.4);
  }
  .bell:active {
    transform: scale(0.9);
    transition-duration: 0.06s;
  }
  .bell:hover,
  .bell[aria-expanded='true'] {
    background: var(--bg-hover);
    color: var(--text);
  }
  .badge {
    position: absolute;
    top: 1px;
    right: 3px;
    min-width: 15px;
    height: 15px;
    padding: 0 4px;
    border-radius: 8px;
    background: var(--accent);
    color: var(--on-accent);
    font-size: 0.62rem;
    font-weight: 700;
    line-height: 15px;
    text-align: center;
    /* Keyed on the count, so it pops each time the number changes. */
    animation: badge-pop 0.3s cubic-bezier(0.2, 0.7, 0.2, 1.5) backwards;
  }
  @keyframes badge-pop {
    from {
      transform: scale(0.4);
    }
  }
  .panel {
    position: absolute;
    top: calc(100% + 4px);
    right: 0;
    z-index: 60;
    width: 380px;
    max-height: min(560px, 75vh);
    display: flex;
    flex-direction: column;
    background: var(--bg-raised);
    border: 1px solid var(--border-strong);
    border-radius: 12px;
    box-shadow: 0 16px 40px rgba(0, 0, 0, 0.45);
    overflow: hidden;
  }
  .head,
  .foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 10px 14px;
  }
  .head {
    border-bottom: 1px solid var(--border);
  }
  .foot {
    border-top: 1px solid var(--border);
  }
  .title {
    font-weight: 600;
    font-size: 0.9rem;
  }
  .scroll {
    overflow-y: auto;
    padding: 4px 6px 8px;
  }
  .section {
    margin: 10px 8px 4px;
    font-size: 0.7rem;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--text-faint);
  }
  .item {
    position: relative;
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    padding: 8px;
    border: none;
    border-radius: 8px;
    background: transparent;
    color: var(--text);
    font: inherit;
    text-align: left;
    cursor: pointer;
    /* One after another as the panel opens, and a new one as it arrives. */
    animation: item-in 0.22s cubic-bezier(0.2, 0.7, 0.2, 1) backwards;
    animation-delay: calc(40ms + var(--i, 0) * 24ms);
  }
  @keyframes item-in {
    from {
      opacity: 0;
      transform: translateY(5px);
    }
  }
  .item:hover {
    background: var(--bg-hover);
  }
  .thumb {
    position: relative;
    flex: none;
    width: 32px;
    height: 32px;
    border-radius: 7px;
    overflow: hidden;
    background: var(--bg-hover);
    display: grid;
    place-items: center;
  }
  .thumb :global(img) {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .thumb.icon {
    color: var(--text-dim);
  }
  .tone-warn .thumb.icon {
    color: var(--warn);
  }
  /* The line about supporting OpenSave stands out a little, in the heart's
     red. */
  .item.support {
    background: rgba(var(--heart-rgb), 0.1);
  }
  .item.support:hover {
    background: rgba(var(--heart-rgb), 0.16);
  }
  .support .thumb.icon {
    background: rgba(var(--heart-rgb), 0.18);
    color: rgb(var(--heart-rgb));
  }
  .support .thumb :global(svg) {
    fill: currentColor;
  }
  .support .d {
    color: var(--text-dim);
  }
  .initials {
    font-size: 0.66rem;
    font-weight: 700;
    color: var(--text-faint);
  }
  .text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .t {
    font-size: 0.84rem;
    color: var(--text-dim);
  }
  .unread .t,
  .tone-warn .t {
    color: var(--text);
    font-weight: 600;
  }
  .d {
    font-size: 0.75rem;
    color: var(--text-faint);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dot {
    flex: none;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--accent);
  }
  .empty {
    padding: 28px 16px;
    text-align: center;
    font-size: 0.84rem;
    color: var(--text-faint);
  }
  .linklike {
    border: none;
    background: none;
    padding: 0;
    color: var(--accent-text);
    font: inherit;
    font-size: 0.8rem;
    cursor: pointer;
  }
  .linklike:hover {
    text-decoration: underline;
  }
  .section-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .section-row .linklike {
    text-transform: none;
    letter-spacing: normal;
    font-weight: normal;
  }
  .row {
    position: relative;
  }
  .item.dismissable {
    padding-right: 34px;
  }
  /* Shown on pointing at the row or reaching it by keyboard, so the list
     stays as quiet as it was. */
  .dismiss {
    position: absolute;
    right: 6px;
    top: 50%;
    transform: translateY(-50%);
    display: grid;
    place-items: center;
    width: 24px;
    height: 24px;
    border: none;
    border-radius: 6px;
    background: none;
    color: var(--text-dim);
    cursor: pointer;
    opacity: 0;
  }
  .row:hover .dismiss,
  .row:focus-within .dismiss {
    opacity: 1;
  }
  .dismiss:hover {
    background: var(--bg-hover);
    color: var(--text);
  }
</style>
