<script>
  // Where this save has been, over the last two weeks: a lane for each device
  // it was on, with a bar for each day's play and an arrow where the save came
  // over to it; a lane of its snapshots, a dot each in the colour History
  // gives its kind; and a mark on the day a new branch began. On a panel the
  // page's art shows through.
  //
  // Every day is as wide as the next, and what happened on one is spread over
  // it in order (lib/gamepage.js laneMarks). Two weeks drawn to the clock made
  // an evening's play a sliver at the right edge. A day is the unit people
  // remember a session by anyway.
  //
  // Every mark is from what was recorded, and nothing floats: hovering shows
  // a label in place, which takes no clicks. Clicking a day's snapshots opens
  // the newest in History; a branch mark, Branches.
  //
  // It can be put away, for every game at once: here or in the ⋯ menu. One
  // line of it stays, to bring it back by. Until somebody chooses, it is away
  // where the save has been on more than three devices, a lane each
  // (lib/timelineshown.js).
  //
  // Motion: the bars grow along their lane and the dots pop into place, left
  // to right, as the page arrives. None of it starts invisible.
  import { createEventDispatcher, onDestroy } from 'svelte';
  import { playByDay, laneMarks, dotsOf, snapshotsByDay, branchMarks, timelineWindow } from '../../lib/gamepage.js';
  import { snapshotKind, titleOf } from '../../lib/snapshots.js';
  import { nameList } from '../../lib/notifications.js';
  import { playLength } from '../../lib/format.js';
  import { t, dateLocale } from '../../lib/i18n.js';
  import ArrowDown from 'lucide-svelte/icons/arrow-down';
  import GitBranch from 'lucide-svelte/icons/git-branch';
  import ChevronDown from 'lucide-svelte/icons/chevron-down';
  import { collapse } from '../../lib/motion.js';
  import { showsTimeline, timelineChoice } from '../../lib/timelineshown.js';

  export let game;
  /** Activity's items for this game (play sessions with their device). */
  export let items = [];
  /** This device's name. */
  export let here = '';
  /** Device name to colour slot (activityview.deviceSlots). */
  export let slots = new Map();
  /** Whether the items have come. Before that, every paired device may be in
   *  them: `paired` is how many there are. */
  export let known = true;
  export let paired = 0;
  /** Out: whether it is shown (bind it). */
  export let shown = true;
  const dispatch = createEventDispatcher();

  // The window moves with the clock, a little.
  let now = Date.now();
  const tick = setInterval(() => (now = Date.now()), 5 * 60_000);
  onDestroy(() => clearInterval(tick));
  $: win = timelineWindow(now, 14);
  $: days = win.dayStarts.length;
  $: lanes = laneMarks(playByDay(items, game.id, here, win));
  $: shown = showsTimeline($timelineChoice, known ? lanes.length : paired + 1);
  $: marks = lanes.flatMap((l) => l.marks);
  $: snapDays = snapshotsByDay(game, win);
  $: branchDays = branchMarks(game, win).reduce((m, b) => m.set(b.day, [...(m.get(b.day) ?? []), b]), new Map());
  $: busy = new Set([...marks.map((m) => m.day), ...snapDays.flatMap((list, i) => (list.length ? [i] : []))]);
  $: empty = !busy.size;

  $: colour = (device) => `var(--device-${slots.get(device) ?? 5}, var(--device-other))`;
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
    ['auto', 'snapshots.kind.snapshot']
  ];
  $: kindsShown = new Set(snapDays.flat().map((m) => kindOf(m.snap)));

  const when = (ms) => new Date(ms).toLocaleString(dateLocale(), { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
  const dayName = (ms) => new Date(ms).toLocaleDateString(dateLocale(), { weekday: 'short', day: 'numeric', month: 'short' });
  // Under each day its date: the month where a month begins (and on the
  // first), today as Today.
  $: dayLabel = (ms, i) => {
    if (i === days - 1) return $t('game.timeline.today');
    const d = new Date(ms);
    return i === 0 || d.getDate() === 1 ? d.toLocaleDateString(dateLocale(), { day: 'numeric', month: 'short' }) : String(d.getDate());
  };
  $: name = (l) => (l.here ? $t('game.timeline.thisPc') : l.device);
  $: markTip = (l, m) => {
    const about = { device: name(l), day: dayName(win.dayStarts[m.day]), n: m.n };
    if (m.kind === 'play') return $t('game.timeline.playTip', { ...about, length: playLength(m.ms) });
    return m.kind === 'came' ? $t('game.timeline.cameTip', { ...about, from: nameList(m.from, $t) }) : $t('game.timeline.arrivedTip', about);
  };
  $: snapTip = (list, i) =>
    list.length === 1
      ? $t('game.timeline.snapshotTip', { title: titleOf(list[0].snap, $t), when: when(list[0].ms) })
      : $t('game.timeline.snapsTip', { n: list.length, day: dayName(win.dayStarts[i]) });

  // The label shown while hovering: { row, x (0 to 1 along the lane), text }.
  let hover = null;
  const show = (row, x, text) => (hover = { row, x, text });
  const hide = () => (hover = null);
  // Near either end the label sits inward, so it is never cut off.
  $: side = !hover ? '' : hover.x < 0.15 ? 'start' : hover.x > 0.85 ? 'end' : 'mid';
</script>

<section class="timeline" class:away={!shown} aria-labelledby="tl-title">
  <div class="head">
    <h2 id="tl-title">{$t('game.timeline.title')}</h2>
    <span class="cap">{$t('game.timeline.span')}</span>
    <span class="grow"></span>
    <div class="key" hidden={!shown}>
      {#if marks.some((m) => m.kind !== 'came')}<span><i class="len"></i>{$t('activity.event.played')}</span>{/if}
      {#if marks.some((m) => m.kind === 'came')}<span><ArrowDown size={13} />{$t('game.timeline.cameOver')}</span>{/if}
      {#each KINDS as [k, key]}
        {#if kindsShown.has(k)}<span><i class="dot k-{k}"></i>{$t(key)}</span>{/if}
      {/each}
      {#if branchDays.size}<span class="branch-key"><GitBranch size={13} />{$t('game.timeline.newBranch')}</span>{/if}
    </div>
    <button class="btn small ghost turn" aria-expanded={shown} aria-label={$t(shown ? 'game.timeline.hideLong' : 'game.timeline.showLong')} on:click={() => timelineChoice.set(!shown)}
      >{$t(shown ? 'game.timeline.hide' : 'game.timeline.show')}<ChevronDown size={14} /></button
    >
  </div>

  {#if shown}
    <div class="body" transition:collapse>
      <div class="grid" role="group" aria-label={$t('game.timeline.aria')} style="--days: {days}">
        <div class="names">
          {#each lanes as l (l.device)}
            <div><i class="device" style="background: {colour(l.device)}"></i><span title={l.device}>{name(l)}</span></div>
          {/each}
          <div><span>{$t('game.timeline.snapshots')}</span></div>
        </div>
        <div class="lanes">
          <span class="now" aria-hidden="true"></span>
          {#each lanes as l, li (l.device)}
            <div class="lane" style="--c: {colour(l.device)}">
              {#each l.marks as m (m.kind + m.day)}
                <span
                  class={m.kind}
                  role="img"
                  aria-label={markTip(l, m)}
                  style="--x: {m.x * 100}; --f: {m.share ?? 0}; --d: {m.day}"
                  on:mouseenter={() => show(li, m.x, markTip(l, m))}
                  on:mouseleave={hide}>{#if m.kind === 'came'}<ArrowDown size={11} strokeWidth={2.6} />{/if}</span
                >
              {/each}
              {#if hover?.row === li}<span class="tip {side}" style="--x: {hover.x * 100}">{hover.text}</span>{/if}
            </div>
          {/each}
          <div class="lane">
            {#each snapDays as list, i}
              {#if list.length || branchDays.has(i)}
                {@const x = (i + 0.5) / days}
                <span class="day" style="--i: {i}">
                  {#if list.length}
                    {@const { dots, more } = dotsOf(list, kindOf)}
                    <button
                      class="dots"
                      aria-label={snapTip(list, i)}
                      on:click={() => dispatch('snapshot', list[list.length - 1].snap.id)}
                      on:mouseenter={() => show('snaps', x, snapTip(list, i))}
                      on:mouseleave={hide}
                      on:focus={() => show('snaps', x, snapTip(list, i))}
                      on:blur={hide}
                    >
                      {#each dots as m, mi (m.snap.id)}<i class="dot k-{kindOf(m.snap)}" style="--d: {i + mi}"></i>{/each}
                      {#if more}<b>+{more}</b>{/if}
                    </button>
                  {/if}
                  {#each branchDays.get(i) ?? [] as b (b.name)}
                    <button
                      class="branch"
                      aria-label={$t('game.timeline.branchTip', { name: b.name })}
                      on:click={() => dispatch('branches')}
                      on:mouseenter={() => show('snaps', x, $t('game.timeline.branchTip', { name: b.name }))}
                      on:mouseleave={hide}
                      on:focus={() => show('snaps', x, $t('game.timeline.branchTip', { name: b.name }))}
                      on:blur={hide}><GitBranch size={11} /></button
                    >
                  {/each}
                </span>
              {/if}
            {/each}
            {#if hover?.row === 'snaps'}<span class="tip {side}" style="--x: {hover.x * 100}">{hover.text}</span>{/if}
          </div>
          <div class="dates">
            {#each win.dayStarts as ms, i}
              <span class:busy={busy.has(i)} class:today={i === days - 1} style="--i: {i}">{dayLabel(ms, i)}</span>
            {/each}
          </div>
        </div>
      </div>
      {#if empty}<p class="none">{$t('game.timeline.empty')}</p>{/if}
    </div>
  {/if}
</section>

<style>
  .timeline {
    position: relative;
    padding: 12px 18px 10px;
    border-radius: var(--radius-lg);
    background: var(--glass);
    border: 1px solid rgba(255, 255, 255, 0.07);
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  :global([data-theme='light']) .timeline {
    border-color: var(--border);
  }
  .timeline.away {
    padding-bottom: 12px;
  }
  .body {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .key[hidden] {
    display: none;
  }
  .turn {
    margin: -4px -8px -4px 0;
  }
  .turn :global(svg) {
    transition: transform 0.2s;
  }
  .turn[aria-expanded='true'] :global(svg) {
    transform: rotate(180deg);
  }
  .head {
    display: flex;
    align-items: center;
    gap: 4px 12px;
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
    gap: 4px 12px;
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
  .len {
    width: 14px;
    height: 6px;
    border-radius: 999px;
    background: var(--text-dim);
  }
  .grid {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
  }
  .names,
  .lanes {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .names {
    min-width: 104px;
    max-width: 160px;
    padding-right: 12px;
  }
  .names div {
    display: flex;
    align-items: center;
    gap: 8px;
    height: 22px;
    font-size: var(--text-md);
    color: var(--text-dim);
  }
  .names span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .device {
    flex: none;
    width: 8px;
    height: 8px;
    border-radius: 50%;
  }
  /* Today, down through every lane to its name. */
  .now {
    position: absolute;
    top: -2px;
    bottom: 17px;
    left: calc((var(--days) - 0.5) * 100% / var(--days));
    border-left: 1px dashed color-mix(in srgb, var(--game-label, var(--accent-label)) 55%, transparent);
  }
  .lane {
    position: relative;
    height: 22px;
  }
  .lane::before {
    content: '';
    position: absolute;
    inset: 10px 0;
    border-radius: 999px;
    background: var(--border-strong);
  }
  /* A day's play: as long as its share of the longest day's, which is nearly
     half the day wide, and never so short that it cannot be seen. */
  .play,
  .guess {
    --w: max(10px, var(--f) * 45% / var(--days));
    position: absolute;
    top: 7px;
    left: calc(var(--x) * 1% - var(--w) / 2);
    width: var(--w);
    height: 8px;
    border-radius: 999px;
    background: var(--c);
    transform-origin: left;
    animation: grow 0.5s cubic-bezier(0.2, 0.7, 0.2, 1) backwards;
    animation-delay: calc(var(--d) * 22ms + 120ms);
    transition: filter 0.15s;
  }
  .play:hover {
    filter: brightness(1.2);
  }
  /* Played there, but not for how long: outlined, never filled as though it
     were known. */
  .guess {
    --w: 14px;
    background: var(--bg-raised);
    box-shadow: inset 0 0 0 1.5px var(--c);
  }
  /* A little more to point at than the bar itself. */
  .play::after,
  .guess::after {
    content: '';
    position: absolute;
    inset: -7px -3px;
  }
  @keyframes grow {
    from {
      transform: scaleX(0.2);
    }
  }
  /* The save came over to this device. */
  .came {
    position: absolute;
    z-index: 1;
    top: 2px;
    left: calc(var(--x) * 1% - 9px);
    width: 18px;
    height: 18px;
    display: grid;
    place-items: center;
    border: 1.5px solid var(--c);
    border-radius: 50%;
    background: var(--bg-raised);
    color: var(--c);
    animation: pop 0.35s cubic-bezier(0.3, 1.5, 0.5, 1) backwards;
    animation-delay: calc(var(--d) * 22ms + 200ms);
  }
  .day {
    position: absolute;
    inset: 0 auto 0 calc(var(--i) * 100% / var(--days));
    width: calc(100% / var(--days));
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 2px;
  }
  .dots {
    height: 100%;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    padding: 0 6px;
    border: 0;
    border-radius: 999px;
    background: transparent;
    color: var(--text-dim);
    cursor: pointer;
  }
  .dots:hover {
    background: var(--bg-active);
  }
  .dots b {
    padding: 0 2px;
    border-radius: calc(4px * var(--round, 1));
    background: var(--bg-raised);
    font-size: var(--text-xs);
    font-weight: 600;
    line-height: 1.2;
    transform: translateY(1px);
  }
  .dots:hover b {
    background: transparent;
  }
  /* A snapshot, in its kind's colour, as History's rows are edged; ringed, so
     it sits on the line rather than in it. */
  .dot {
    flex: none;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--text-faint);
  }
  .dots .dot {
    box-shadow: 0 0 0 2px var(--bg-raised);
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
    flex: none;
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
  }
  .dates {
    position: relative;
    height: 16px;
    font-size: var(--text-xs);
    font-variant-numeric: tabular-nums;
    line-height: 16px;
    color: var(--text-faint);
  }
  .dates span {
    position: absolute;
    left: calc((var(--i) + 0.5) * 100% / var(--days));
    transform: translateX(-50%);
    white-space: nowrap;
  }
  .dates .busy {
    color: var(--text-dim);
  }
  .dates .today {
    color: var(--game-label, var(--accent-label));
    font-weight: 600;
  }
  /* The label while hovering: in place above the mark, never in the way. */
  .tip {
    position: absolute;
    bottom: calc(100% + 4px);
    width: max-content;
    max-width: 280px;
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
    left: calc(var(--x) * 1%);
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
  /* Windows high contrast takes every fill away, and here the fills are the
     content: drawn in its own colours, with the kinds told apart by shape. */
  @media (forced-colors: active) {
    .lane {
      border: 0;
    }
    /* Only ever a colour, and every colour is the same one now. */
    .device {
      display: none;
    }
    .lane::before,
    .len,
    .play,
    .guess,
    .dot {
      forced-color-adjust: none;
    }
    .lane::before {
      background: GrayText;
    }
    .len,
    .play,
    .dot {
      background: CanvasText;
    }
    .guess {
      background: Canvas;
      box-shadow: inset 0 0 0 1.5px CanvasText;
    }
    .dots .dot {
      outline: 2px solid Canvas;
    }
    .k-manual {
      background: Highlight;
    }
    .k-session {
      border-radius: 0;
    }
    .k-safety {
      background: Canvas;
      border: 2px solid CanvasText;
    }
  }
  /* Narrow: a day has a third of the room, so what is in it is smaller. */
  @container app (max-width: 900px) {
    .names {
      min-width: 0;
      max-width: 128px;
    }
    .dots {
      gap: 1.5px;
      padding: 0 1px;
    }
    .dots b {
      padding: 0;
    }
    .came {
      top: 4px;
      left: calc(var(--x) * 1% - 7px);
      width: 14px;
      height: 14px;
    }
    .came :global(svg) {
      width: 9px;
      height: 9px;
    }
    .dots .dot {
      width: 6px;
      height: 6px;
      box-shadow: 0 0 0 1.5px var(--bg-raised);
    }
  }
</style>
