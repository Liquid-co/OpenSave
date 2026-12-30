<script>
  // The bell in the title bar, and what is behind it: everything that needs
  // you (lib/needsyou.js), and what happened lately. The number on the bell is
  // how many things need you, the same one the Library says; what happened is
  // there to read, and asks for nothing. See lib/notifications.js for what
  // goes in and when it counts as read.
  import { onDestroy, tick as settled } from 'svelte';
  import Bell from 'lucide-svelte/icons/bell';
  import Heart from 'lucide-svelte/icons/heart';
  import Info from 'lucide-svelte/icons/info';
  import Sparkles from 'lucide-svelte/icons/sparkles';
  import X from 'lucide-svelte/icons/x';
  import WaitingCover from './WaitingCover.svelte';
  import { unfold } from '../lib/motion.js';
  import { api } from '../lib/api.js';
  import { stateLoaded, games, navigate, activityTick, availableUpdate } from '../lib/stores.js';
  import { needsYou, waiting as everyWaiting, cleared, setCleared, actionKey, act, answer, putOff } from '../lib/needsyou.js';
  import {
    updateNews,
    happened,
    stillAsked,
    newsLines,
    loadSeenAt,
    saveSeenAt,
    exampleEvents,
    canDismiss,
    notCleared,
    dismissOne,
    clearAllHappened,
    openBell
  } from '../lib/notifications.js';
  import { loadAsked, saveAsked, hoursPlayed, timeToAsk, supportLine } from '../lib/support.js';
  import { timeAgoParts } from '../lib/timeago.js';
  import { t } from '../lib/i18n.js';

  let open = false;
  let items = [];
  let report = []; // how long each game was played, and where
  let seenAt = loadSeenAt();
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

  $: ago = (ms) => {
    const { kind, ...params } = timeAgoParts(new Date(ms).toISOString(), now);
    return $t('timeAgo.' + kind, params);
  };
  // An update heads what happened: it is news, and waits on nobody.
  $: update = [updateNews($availableUpdate, $t)].filter(Boolean);
  $: past = [...$exampleEvents, ...happened(items, $games, seenAt, now)];
  // Support, asked for now and then (lib/support.js).
  let asked = loadAsked();
  $: hours = hoursPlayed($games, report);
  $: {
    const step = timeToAsk(hours, asked, $needsYou.length);
    if (step) asked = saveAsked({ at: Date.now(), step });
  }
  $: support = supportLine({ hours, asked, seenAt, now }, $t, { view: 'settings', params: { section: 'about' } });
  $: listed = new Set([...$everyWaiting, ...update, ...past, ...support].map((it) => it.id));
  $: events = notCleared(past, $cleared).filter((e) => !stillAsked(e, $needsYou));
  $: asking = notCleared(support, $cleared);
  $: news = [...notCleared(update, $cleared), ...[...newsLines(events, $t, ago, now), ...asking].sort((a, b) => b.atMs - a.atMs)];
  $: unread = [...events, ...asking].filter((e) => e.unread).length;
  $: count = $needsYou.length;
  // The bell swings when something new comes in, to do or to read — not when
  // there is less, nor when the page first learns what was already there.
  let rang = 0;
  let lastNew = null;
  $: fresh = count + unread;
  $: {
    if (lastNew !== null && fresh > lastNew) rang++;
    lastNew = fresh;
  }

  // A line is every time the same thing happened, and goes as one.
  const dismiss = (line) => setCleared((line.ids ?? [line.id]).reduce((c, id) => dismissOne(c, id, listed), $cleared));
  function clearAll() {
    setCleared(update.reduce((c, u) => dismissOne(c, u.id, listed), clearAllHappened($cleared, Date.now(), listed)));
    exampleEvents.set([]);
  }

  // Opened and then closed, everything shown has been seen. Marked on
  // closing, so the dots are still there to read while the panel is open.
  function toggle() {
    if (open) close();
    else open = true;
  }
  // Opened from elsewhere: the sync panel's "Review". That button goes with its
  // panel, so the keyboard comes here with it, as if the bell had been pressed.
  $: if ($openBell) {
    open = true;
    openBell.set(false);
    settled().then(() => bell?.focus());
  }
  function close() {
    open = false;
    markAllRead();
    exampleEvents.set([]); // seen, and only ever an example
  }
  function markAllRead() {
    seenAt = Date.now();
    saveSeenAt(seenAt);
  }
  function go(to) {
    close();
    if (to) navigate(to.view, to.params ?? {});
  }

  // A save on offer is taken right here, and only by its own button. The rest
  // are answered elsewhere, and the whole row leads there.
  const leads = (item) => item.kind !== 'offer';
  let busy = '';
  async function deal(item) {
    if (leads(item)) {
      close();
      answer(item);
      return;
    }
    if (busy) return;
    busy = item.id;
    try {
      await act(item);
    } finally {
      busy = '';
    }
  }

  function outside(e) {
    if (open && !panel?.contains(e.target) && !bell?.contains(e.target)) close();
  }
  function onKey(e) {
    if (!open || e.key !== 'Escape') return;
    // Back to where the keyboard was, if it was in here.
    const back = panel?.contains(document.activeElement);
    close();
    if (back) bell?.focus();
  }
</script>

<svelte:window on:mousedown={outside} on:keydown={onKey} />

<div class="hub" style="--wails-draggable: no-drag">
  <button
    bind:this={bell}
    class="bell"
    class:has={count > 0}
    on:click={toggle}
    title={count ? $t('notifications.needYou', { n: count }) : $t('notifications.title')}
    aria-label={count ? $t('notifications.needYou', { n: count }) : $t('notifications.title')}
    aria-expanded={open}
  >
    {#key rang}<span class="clapper" class:swing={rang > 0}><Bell size={14} /></span>{/key}
    {#if count}{#key count}<span class="badge">{count > 9 ? '9+' : count}</span>{/key}{/if}
  </button>

  {#if open}
    <!-- Unfolds out of the bell and folds back into it (lib/motion.js). -->
    <div class="panel" bind:this={panel} role="dialog" aria-label={$t('notifications.title')} transition:unfold>
      <header>
        <h2>{$t('notifications.title')}</h2>
        {#if unread}
          <button class="link" on:click={markAllRead}>{$t('notifications.markAllRead')}</button>
        {/if}
      </header>
      <div class="scroll">
        {#if count}
          <h3>{$t('notifications.needsYou')}</h3>
          {#each $needsYou as w, i (w.id)}
            {@const key = actionKey(w)}
            <div class="item asks" class:leads={leads(w)} style="--i: {i}" role="presentation" on:click={() => leads(w) && deal(w)}>
              <WaitingCover item={w} />
              <div class="text">
                <div class="t strong" title={w.title}>{w.title}</div>
                <div class="d" title={w.detail}>{w.detail}</div>
              </div>
              {#if key}
                <div class="acts">
                  {#if canDismiss(w)}
                    <button class="dismiss" title={$t('common.dismiss')} aria-label="{$t('common.dismiss')}: {w.title}" on:click|stopPropagation={() => putOff(w)}><X size={14} /></button>
                  {/if}
                  <button class="btn small primary" disabled={busy === w.id} aria-label="{$t(key)}: {w.title}" on:click|stopPropagation={() => deal(w)}>
                    {$t(busy === w.id ? 'cloudOffer.bringing' : key)}
                  </button>
                </div>
              {/if}
            </div>
          {/each}
        {/if}
        {#if news.length}
          <div class="earlier" class:after={count > 0}>
            <h3>{$t('notifications.earlier')}</h3>
            <button class="link" on:click={clearAll} title={$t('notifications.clearAllTitle')}>{$t('notifications.clearAll')}</button>
          </div>
          {#each news as e, i (e.id)}
            <div class="past" class:support={e.kind === 'support'}>
              <button class="item leads" style="--i: {Math.min(count + i, 10)}" on:click={() => go(e.go)}>
                <WaitingCover item={e} icon={e.example ? Info : e.kind === 'support' ? Heart : Sparkles} />
                <span class="text">
                  <span class="t" class:strong={e.unread} title={e.title}>{e.title}</span>
                  <span class="d" title={e.detail}>{e.detail}</span>
                </span>
                <span class="dot" class:on={e.unread} role={e.unread ? 'img' : null} aria-label={e.unread ? $t('notifications.unread') : null}></span>
              </button>
              <button class="dismiss" title={$t('common.dismiss')} aria-label="{$t('common.dismiss')}: {e.title}" on:click={() => dismiss(e)}><X size={14} /></button>
            </div>
          {/each}
        {/if}
        {#if !count && !news.length}
          <div class="empty">{$t('notifications.empty')}</div>
        {/if}
      </div>
      <footer>
        <button class="link" on:click={() => go({ view: 'activity' })}>{$t('notifications.seeAll')}</button>
      </footer>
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
    border-radius: calc(6px * var(--round, 1));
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
    right: 2px;
    min-width: 16px;
    height: 16px;
    padding: 0 4px;
    border-radius: 999px;
    background: var(--accent-fill);
    color: var(--on-accent);
    font-size: 10px;
    font-weight: 700;
    line-height: 16px;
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
    width: 404px;
    /* The window's own buttons are to the right of the bell. */
    max-width: calc(100 * var(--vw) - 160px);
    max-height: min(640px, 80 * var(--vh));
    display: flex;
    flex-direction: column;
    background: var(--bg-raised);
    border: 1px solid var(--border-strong);
    border-radius: calc(12px * var(--round, 1));
    box-shadow: var(--shadow);
    overflow: hidden;
  }
  header {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 14px 16px 10px;
  }
  h2 {
    flex: 1;
    font-size: 15px;
    font-weight: 600;
    color: var(--text);
  }
  h3 {
    padding: 4px 6px 6px;
    font-size: var(--text-md);
    font-weight: 600;
    color: var(--text-dim);
  }
  /* The scrollbar's 10px are always kept, and make up the right margin: what
     is in here lines up with the heading, scrolling or not. */
  .scroll {
    overflow-y: scroll;
    padding: 0 0 6px 10px;
  }
  .earlier {
    display: flex;
    align-items: center;
    margin: 0 6px;
    padding: 4px 0 6px;
  }
  .earlier.after {
    margin-top: 6px;
    padding-top: 12px;
    border-top: 1px solid var(--border);
  }
  .earlier h3 {
    flex: 1;
    padding: 0;
  }
  footer {
    padding: 10px 16px 14px;
    border-top: 1px solid var(--border);
  }
  .link {
    border: none;
    background: none;
    padding: 0;
    color: var(--accent-label);
    font: inherit;
    font-size: var(--text-sm);
    font-weight: 600;
    cursor: pointer;
  }
  .link:hover {
    text-decoration: underline;
  }
  .item {
    --w: 30px;
    --h: 40px;
    position: relative;
    display: flex;
    align-items: center;
    gap: 12px;
    width: 100%;
    padding: 10px 6px;
    border: none;
    border-radius: calc(8px * var(--round, 1));
    background: transparent;
    color: var(--text);
    font: inherit;
    text-align: left;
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
  .leads {
    cursor: pointer;
  }
  .leads:hover,
  .past:hover .item {
    background: var(--bg-hover);
  }
  .text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  /* One line each, whatever the names: the whole of it is on pointing. */
  .t,
  .d {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .t {
    font-size: var(--text-md);
    color: var(--text-dim);
  }
  .t.strong {
    color: var(--text);
    font-weight: 600;
  }
  /* Except what needs you, which may take a second: the end of it is what is
     being asked. */
  .asks .t {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    white-space: normal;
    text-wrap: balance;
    overflow-wrap: anywhere;
  }
  .d {
    font-size: var(--text-sm);
    color: var(--text-faint);
  }
  /* Its place is kept when read, so what is beside it lines up. */
  .dot {
    flex: none;
    width: 7px;
    height: 7px;
    border-radius: 50%;
  }
  .dot.on {
    background: var(--accent-label);
  }
  .empty {
    padding: 20px 16px 28px;
    text-align: center;
    font-size: var(--text-md);
    color: var(--text-faint);
  }
  .acts,
  .past {
    position: relative;
  }
  .acts {
    flex: none;
  }
  /* Shown on pointing at the row or reaching it by keyboard, so the list
     stays quiet: beside a button, or in the dot's place. */
  .dismiss {
    position: absolute;
    top: 50%;
    right: 0;
    transform: translateY(-50%);
    display: grid;
    place-items: center;
    width: 24px;
    height: 24px;
    border: none;
    border-radius: calc(6px * var(--round, 1));
    background: var(--bg-hover);
    color: var(--text-dim);
    cursor: pointer;
    opacity: 0;
  }
  .acts .dismiss {
    right: calc(100% + 4px);
  }
  .item:hover .dismiss,
  .item:focus-within .dismiss,
  .past:hover .dismiss,
  .past:focus-within .dismiss {
    opacity: 1;
  }
  .past:hover .dot,
  .past:focus-within .dot {
    visibility: hidden;
  }
  .dismiss:hover {
    background: var(--bg-active);
    color: var(--text);
  }
  /* The line about supporting OpenSave stands out a little, in the heart's
     red. */
  .support .item {
    background: rgba(var(--heart-rgb), 0.1);
  }
  .support:hover .item {
    background: rgba(var(--heart-rgb), 0.16);
  }
  .support .d {
    color: var(--text-dim);
  }
  .support :global(.cover) {
    background: rgba(var(--heart-rgb), 0.18);
    color: rgb(var(--heart-rgb));
  }
  .support :global(.cover svg) {
    fill: currentColor;
  }
  /* Something new: the bell swings from its top, a little less each way. */
  .clapper {
    display: grid;
    transform-origin: 50% 1px;
  }
  .clapper :global(svg) {
    display: block;
  }
  .swing {
    animation: swing 0.9s cubic-bezier(0.3, 0.6, 0.4, 1);
  }
  @keyframes swing {
    15% {
      transform: rotate(16deg);
    }
    35% {
      transform: rotate(-12deg);
    }
    55% {
      transform: rotate(7deg);
    }
    75% {
      transform: rotate(-3deg);
    }
  }
</style>
