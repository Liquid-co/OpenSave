<script>
  // Where this save has been, over the last two weeks, a column a day: a lane
  // for each device it was played on, filled as far as the time played that
  // day; a lane of its snapshots, a dot each in the colour History gives its
  // kind; and a mark on the day a new branch began. On a panel the page's art
  // shows through.
  //
  // A column a day rather than a line through time: two weeks drawn to scale
  // made an evening's play a sliver at the right edge, beside thirteen empty
  // bars. A day is the unit people remember a session by anyway.
  //
  // Every mark is from what was recorded (lib/gamepage.js), and nothing
  // floats: hovering shows a label in place, which takes no clicks. Clicking
  // a day's snapshots opens the newest in History; a branch mark, Branches.
  //
  // Motion: the columns grow up from their floor and the dots pop into place,
  // left to right, as the page arrives. None of it starts invisible.
  import { createEventDispatcher, onDestroy } from 'svelte';
  import { playByDay, snapshotsByDay, branchMarks, timelineWindow } from '../../lib/gamepage.js';
  import { snapshotKind } from '../../lib/snapshots.js';
  import { playLength } from '../../lib/format.js';
  import { t } from '../../lib/i18n.js';
  import GitBranch from 'lucide-svelte/icons/git-branch';

  export let game;
  /** Activity's items for this game (play sessions with their device). */
  export let items = [];
  /** This device's name. */
  export let here = '';
  /** Device name to colour slot (activityview.deviceSlots). */
  export let slots = new Map();
  const dispatch = createEventDispatcher();

  // The window moves with the clock, a little.
  let now = Date.now();
  const tick = setInterval(() => (now = Date.now()), 5 * 60_000);
  onDestroy(() => clearInterval(tick));
  $: win = timelineWindow(now, 14);
  $: play = playByDay(items, game.id, here, win);
  $: snapDays = snapshotsByDay(game, win);
  $: branchDays = branchMarks(game, win).reduce((m, b) => m.set(b.day, [...(m.get(b.day) ?? []), b]), new Map());
  $: empty = !snapDays.some((d) => d.length) && play.lanes.every((l) => l.days.every((d) => !d.sessions && !d.arrived));
  $: last = win.dayStarts.length - 1;

  const slotOf = (device) => slots.get(device) ?? 5;
  const kindOf = (s) => {
    if (s.safety) return 'safety';
    const k = snapshotKind(s).kind;
    return k === 'manual' || k === 'session' || k === 'safety' ? k : 'auto';
  };
  // The kinds shown, in History's order, named as History names them.
  const KINDS = [
    ['manual', 'activity.event.takenByYou'],
    ['session', 'backups.kind.session'],
    ['safety', 'backups.kind.safety'],
    ['auto', 'snapshots.kind.automatic']
  ];
  $: kindsShown = new Set(snapDays.flat().map((m) => kindOf(m.snap)));

  const when = (ms) => new Date(ms).toLocaleString(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
  const dayName = (ms) => new Date(ms).toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' });
  // Under each column its date: the month where a month begins (and on the
  // first column), today as Today.
  const dayHead = (ms, i) => {
    if (i === last) return $t('game.timeline.today');
    const d = new Date(ms);
    return i === 0 || d.getDate() === 1 ? d.toLocaleDateString(undefined, { day: 'numeric', month: 'short' }) : String(d.getDate());
  };
  // How full a day's column is: the share of the longest day, never so little
  // that a short session cannot be seen.
  const fill = (ms) => (play.most > 0 ? Math.max(0.18, ms / play.most) : 0.18);
  const name = (l) => (l.here ? $t('game.timeline.thisPc') : l.device);
  const playTip = (l, day, i) => $t('game.timeline.playTip', { device: name(l), day: dayName(win.dayStarts[i]), length: playLength(day.ms), n: day.sessions });
  const arrivedTip = (l, i) => $t('game.timeline.arrivedTip', { device: name(l), day: dayName(win.dayStarts[i]) });
  const snapTip = (list, i) =>
    list.length === 1
      ? $t('game.timeline.snapshotTip', { title: snapshotKind(list[0].snap).title, when: when(list[0].ms) })
      : $t('game.timeline.snapsTip', { n: list.length, day: dayName(win.dayStarts[i]) });

  // The label shown while hovering: { row, col, text }.
  let hover = null;
  const show = (row, col, text) => (hover = { row, col, text });
  const hide = () => (hover = null);
  // Near either end the label sits inward, so it is never cut off.
  const side = (col) => (col < 2 ? 'start' : col > last - 2 ? 'end' : 'mid');
</script>

<section class="timeline" aria-labelledby="tl-title">
  <div class="head">
    <h2 id="tl-title">{$t('game.timeline.title')}</h2>
    <span class="cap">{$t('game.timeline.span')}</span>
    <span class="grow"></span>
    <div class="key">
      {#each KINDS as [k, key]}
        {#if kindsShown.has(k)}<span><i class="dot k-{k}"></i>{$t(key)}</span>{/if}
      {/each}
      {#if branchDays.size}<span class="branch-key"><GitBranch size={13} />{$t('game.timeline.newBranch')}</span>{/if}
    </div>
  </div>

  <div class="grid" role="group" aria-label={$t('game.timeline.aria')} style="--days: {win.dayStarts.length}">
    <span></span>
    {#each win.dayStarts as ms, i}
      <span class="dayhead" class:today={i === last} class:month={i !== last && dayHead(ms, i).length > 2}>{dayHead(ms, i)}</span>
    {/each}

    {#each play.lanes as l, li (l.device)}
      <span class="label"><i class="swatch" style="background: var(--device-{slotOf(l.device)}, var(--device-other))"></i>{name(l)}</span>
      {#each l.days as day, i}
        <span class="cell" class:today={i === last}>
          {#if day.sessions}
            <span
              class="bar"
              role="img"
              aria-label={playTip(l, day, i)}
              style="--f: {fill(day.ms)}; --c: var(--device-{slotOf(l.device)}, var(--device-other)); --d: {li * 3 + i}"
              on:mouseenter={() => show(li, i, playTip(l, day, i))}
              on:mouseleave={hide}
            ></span>
          {/if}
          {#if !day.sessions && day.arrived}
            <!-- Played there, by the save that came from it, but not for how
                 long: outlined in its colour, never filled as though it
                 were. -->
            <span
              class="bar arrived"
              role="img"
              aria-label={arrivedTip(l, i)}
              style="--c: var(--device-{slotOf(l.device)}, var(--device-other)); --d: {li * 3 + i}"
              on:mouseenter={() => show(li, i, arrivedTip(l, i))}
              on:mouseleave={hide}
            ></span>
          {/if}
          {#if hover?.row === li && hover.col === i}<span class="tip {side(i)}">{hover.text}</span>{/if}
        </span>
      {/each}
    {/each}

    <span class="label">{$t('game.timeline.snapshots')}</span>
    {#each snapDays as list, i}
      <span class="cell snaps" class:today={i === last}>
        {#if list.length}
          <button
            class="dots"
            aria-label={snapTip(list, i)}
            on:click={() => dispatch('snapshot', list[list.length - 1].snap.id)}
            on:mouseenter={() => show('snaps', i, snapTip(list, i))}
            on:mouseleave={hide}
            on:focus={() => show('snaps', i, snapTip(list, i))}
            on:blur={hide}
          >
            {#each list.slice(-3) as m, mi (m.snap.id)}<i class="dot k-{kindOf(m.snap)}" style="--d: {i + mi}"></i>{/each}
            {#if list.length > 3}<b>+{list.length - 3}</b>{/if}
          </button>
        {/if}
        {#each branchDays.get(i) ?? [] as b (b.name)}
          <button
            class="branch"
            aria-label={$t('game.timeline.branchTip', { name: b.name })}
            on:click={() => dispatch('branches')}
            on:mouseenter={() => show('snaps', i, $t('game.timeline.branchTip', { name: b.name }))}
            on:mouseleave={hide}><GitBranch size={11} /></button
          >
        {/each}
        {#if hover?.row === 'snaps' && hover.col === i}<span class="tip {side(i)}">{hover.text}</span>{/if}
      </span>
    {/each}
  </div>
  {#if empty}<p class="none">{$t('game.timeline.empty')}</p>{/if}
</section>

<style>
  .timeline {
    position: relative;
    padding: 14px 18px 14px;
    border-radius: var(--radius-lg);
    background: var(--glass);
    border: 1px solid rgba(255, 255, 255, 0.07);
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  :global([data-theme='light']) .timeline {
    border-color: var(--border);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
  }
  h2 {
    font-size: var(--text-base);
    font-weight: 600;
  }
  .cap {
    font-size: var(--text-sm);
    color: var(--text-faint);
  }
  .grow {
    flex: 1;
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 14px;
  }
  .key span {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: var(--text-sm);
    color: var(--text-dim);
  }
  .branch-key {
    color: var(--warn) !important;
  }
  .grid {
    display: grid;
    grid-template-columns: 112px repeat(var(--days), minmax(0, 1fr));
    gap: 5px 4px;
    align-items: center;
  }
  .label {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    font-size: var(--text-md);
    color: var(--text-dim);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    padding-right: 8px;
  }
  .swatch {
    flex: none;
    width: 9px;
    height: 9px;
    border-radius: calc(3px * var(--round, 1));
  }
  .dayhead {
    text-align: center;
    font-size: var(--text-xs);
    color: var(--text-faint);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    overflow: hidden;
  }
  .dayhead.month {
    color: var(--text-dim);
  }
  .dayhead.today {
    color: var(--game-text, var(--accent-text));
    font-weight: 700;
    overflow: visible;
  }
  /* A day: a well the day's play fills from the floor up. */
  .cell {
    position: relative;
    height: 26px;
    display: flex;
    align-items: flex-end;
    border-radius: calc(6px * var(--round, 1));
    background: rgba(255, 255, 255, 0.035);
  }
  :global([data-theme='light']) .cell {
    background: rgba(20, 20, 40, 0.05);
  }
  /* Today, a shade of the game's colour down its column. */
  .cell.today {
    background: rgba(var(--game-accent-rgb, var(--accent-rgb)), 0.12);
  }
  .bar {
    width: 100%;
    height: calc(var(--f) * 100%);
    border-radius: calc(6px * var(--round, 1));
    background: var(--c);
    transform-origin: bottom;
    animation: grow 0.5s cubic-bezier(0.2, 0.7, 0.2, 1) backwards;
    animation-delay: calc(var(--d) * 22ms + 120ms);
    transition: filter 0.15s;
  }
  .bar:hover {
    filter: brightness(1.2);
  }
  .bar.arrived {
    height: 100%;
    background: transparent;
    box-shadow: inset 0 0 0 1.5px var(--c);
    opacity: 0.85;
  }
  @keyframes grow {
    from {
      transform: scaleY(0.15);
    }
  }
  /* The snapshots sit on a line rather than in wells: a day without one is
     just the line. */
  .snaps {
    align-items: center;
    justify-content: center;
    background: transparent;
    border-radius: 0;
  }
  .snaps::before {
    content: '';
    position: absolute;
    left: 0;
    right: 0;
    top: 50%;
    height: 1px;
    background: rgba(255, 255, 255, 0.08);
  }
  :global([data-theme='light']) .snaps::before {
    background: rgba(20, 20, 40, 0.1);
  }
  :global([data-theme='light']) .snaps:not(.today) {
    background: transparent;
  }
  :global([data-theme='light']) .cell.today {
    background: rgba(var(--game-accent-rgb, var(--accent-rgb)), 0.12);
  }
  .snaps.today {
    background: rgba(var(--game-accent-rgb, var(--accent-rgb)), 0.12);
    border-radius: calc(6px * var(--round, 1));
  }
  .dots {
    position: absolute;
    inset: 0 2px;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 3px;
    padding: 0;
    border: 0;
    border-radius: calc(6px * var(--round, 1));
    background: var(--bg-raised);
    color: var(--text-dim);
    cursor: pointer;
  }
  .dots:hover {
    background: var(--bg-hover);
  }
  .dots b {
    margin-left: 1px;
    font-size: var(--text-xs);
    font-weight: 600;
  }
  /* A snapshot, in its kind's colour, as History's rows are edged. */
  .dot {
    flex: none;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--text-faint);
  }
  .dots .dot {
    animation: pop 0.35s cubic-bezier(0.3, 1.5, 0.5, 1) backwards;
    animation-delay: calc(var(--d) * 20ms + 240ms);
  }
  @keyframes pop {
    from {
      transform: scale(0.3);
    }
  }
  .k-manual {
    background: var(--accent);
  }
  .k-session {
    background: var(--success);
  }
  .k-safety {
    background: var(--warn);
  }
  .branch {
    position: absolute;
    top: -7px;
    right: -5px;
    width: 18px;
    height: 18px;
    display: grid;
    place-items: center;
    padding: 0;
    border-radius: 50%;
    border: 1px solid rgba(var(--warn-rgb), 0.6);
    background: var(--bg-raised);
    color: var(--warn);
    cursor: pointer;
    z-index: 1;
  }
  /* The label while hovering: in place above the day, never in the way. */
  .tip {
    position: absolute;
    bottom: calc(100% + 6px);
    width: max-content;
    max-width: 260px;
    padding: 5px 9px;
    border-radius: calc(7px * var(--round, 1));
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow);
    font-size: var(--text-sm);
    color: var(--text);
    pointer-events: none;
    z-index: 3;
    white-space: normal;
  }
  .tip.mid {
    left: 50%;
    transform: translateX(-50%);
  }
  .tip.start {
    left: 0;
  }
  .tip.end {
    right: 0;
  }
  .none {
    font-size: var(--text-sm);
    color: var(--text-faint);
  }
</style>
