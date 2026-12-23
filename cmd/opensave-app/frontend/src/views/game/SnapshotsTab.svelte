<script>
  // History: every snapshot of this game, newest first and grouped by day.
  // Each row has what is done most on it, always there: pin, note, Restore.
  // The rest (its files, comparing it, deleting) is in its ⋯ menu, which a
  // right-click anywhere on the row opens too, where it was pressed. The
  // coloured edge says why it was taken, as everywhere snapshots are listed,
  // and the picture beside the time shows it; the words for it are beside the
  // title only when it was not just the save changing, so the rows that stand
  // out are the ones that differ.
  //
  // Taking one: Take snapshot (above the tabs, or the page's ⋯ menu) opens a
  // line at the top to name it; Enter takes it, named or not.
  //
  // Motion: the rows arrive one after another, moving only; a snapshot just
  // taken lights up as it lands; one opened from elsewhere is marked a moment.
  import { onDestroy, tick as rendered } from 'svelte';
  import { askConfirm, toast } from '../../lib/stores.js';
  import { api, native } from '../../lib/api.js';
  import { restoreKey } from '../../lib/toasts.js';
  import { fmtSize } from '../../lib/format.js';
  import { daysBack, groupByDay, historyFilters, inHistoryFilter, kindWords, newestSave, snapshotKind, whenLabel } from '../../lib/snapshots.js';
  import { askRestore } from '../../lib/restore.js';
  import { openMenu } from '../../lib/contextmenu.js';
  import { t, dateLocale } from '../../lib/i18n.js';
  import { collapse } from '../../lib/motion.js';
  import Camera from 'lucide-svelte/icons/camera';
  import Check from 'lucide-svelte/icons/check';
  import Pin from 'lucide-svelte/icons/pin';
  import Pencil from 'lucide-svelte/icons/pencil';
  import GitCompareArrows from 'lucide-svelte/icons/git-compare-arrows';
  import FileText from 'lucide-svelte/icons/file-text';
  import Trash2 from 'lucide-svelte/icons/trash-2';
  import MoreHorizontal from 'lucide-svelte/icons/ellipsis';
  import History from 'lucide-svelte/icons/history';
  import CompareDialog from './CompareDialog.svelte';
  import SnapshotFiles from './SnapshotFiles.svelte';
  import KindIcon from './KindIcon.svelte';
  import FilterTabs from '../../components/ui/FilterTabs.svelte';
  import Dropdown from '../../components/ui/Dropdown.svelte';

  export let game;
  export let runner;
  /** A snapshot to bring into view and mark, as {id}: a new object each time
   *  it is asked for, on opening the page on it or from the timeline. */
  export let focus = null;
  /** Changes when Take snapshot was asked for elsewhere on the page. */
  export let takeRequest = 0;
  /** Device name to colour slot (activityview.deviceSlots). */
  export let slots = new Map();
  const { busy, run } = runner;

  // snapshotKind's fixed titles and tag, said in the reader's language.
  const kindSay = kindWords;
  $: say = (x) => x.text ?? $t(x.key, x.params);
  // A title that names a device, in three: before it, the device, after it.
  // Where the name goes is the language's to say.
  $: named3 = (title) => (title.key === 'snapshots.title.mirror' ? [...$t(title.key, { device: '\n' }).split('\n').map((x) => x.trim()), title.params.device] : null);
  // How long ago a day was, for as long as that says more than its date.
  $: back = (snap) => {
    const n = daysBack(snap.timestamp, now);
    return n > 1 && n <= 30 ? $t('timeAgo.daysAgo', { n }) : '';
  };

  // ── Opened on one ──
  let flashing = null;
  let listEl;
  let shownFocus = null;
  $: if (focus && focus !== shownFocus && listEl) {
    shownFocus = focus;
    showSnapshot(focus.id);
  }
  async function showSnapshot(id) {
    const snap = allSnapshots.find((s) => s.id === id);
    if (snap && !inHistoryFilter(filter, snap)) filter = 'all';
    await rendered();
    const row = listEl?.querySelector(`[data-snap="${CSS.escape(id)}"]`);
    if (!row) return;
    row.scrollIntoView({ block: 'center', behavior: 'smooth' });
    flashing = id;
    setTimeout(() => {
      if (flashing === id) flashing = null;
    }, 1800);
  }

  let now = new Date();
  const tick = setInterval(() => (now = new Date()), 30_000);
  onDestroy(() => clearInterval(tick));

  $: branchCount = Object.keys(game.branches ?? {}).length;
  $: allSnapshots = Object.values(game.branches ?? {})
    .flatMap((b) => (b.snapshots ?? []).map((s) => ({ ...s, branch: b.name })))
    .sort((a, b) => (a.timestamp < b.timestamp ? 1 : -1));
  // ── Showing only some: pinned, noted, safety copies, the ones you took ──
  let filter = 'all';
  $: filters = historyFilters(allSnapshots);
  $: if (!filters.useful || !filters.counts[filter]) filter = 'all'; // the last of them went
  $: shown = filter === 'all' ? allSnapshots : allSnapshots.filter((s) => inHistoryFilter(filter, s));
  $: filterNames = {
    all: $t('backups.filter.all'),
    pinned: $t('game.snapshots.pinnedTag'),
    note: $t('game.history.filter.note'),
    safety: $t('game.history.filter.safety'),
    mine: $t('activity.event.takenByYou')
  };
  $: groups = groupByDay(shown, now);
  $: latestId = newestSave(allSnapshots.filter((s) => s.branch === game.activeBranch))?.id;
  // The one that was restored, for as long as the save is still that one
  // (daemon.SnapshotInUse). Said only where Latest does not say it already.
  $: inUseId = game.inUse !== latestId ? game.inUse : '';

  // A snapshot that appears while the page is open is one just taken (or
  // just arrived): it lights up as it lands.
  let known = null;
  let fresh = new Set();
  $: noteFresh(allSnapshots);
  function noteFresh(list) {
    const ids = list.map((s) => s.id);
    if (known) {
      const added = ids.filter((id) => !known.has(id));
      if (added.length) {
        fresh = new Set([...fresh, ...added]);
        setTimeout(() => {
          fresh = new Set([...fresh].filter((id) => !added.includes(id)));
        }, 1600);
      }
    }
    known = new Set(ids);
  }

  $: named = (snap) => $t('game.snapshots.named', { when: whenLabel(snap.timestamp, now) });

  // ── Taking one ──
  let composing = false;
  let comment = '';
  let composer;
  let lastRequest = takeRequest;
  $: if (takeRequest !== lastRequest) {
    lastRequest = takeRequest;
    compose();
  }
  async function compose() {
    composing = true;
    await rendered();
    composer?.focus();
  }
  const takeSnapshot = () =>
    run($t('game.snapshots.created'), async () => {
      await api.post(`/api/games/${game.id}/snapshot`, { comment });
      comment = '';
      composing = false;
      if (filter !== 'mine') filter = 'all'; // it would not be seen arriving
    });
  function composerKeys(e) {
    if (e.key === 'Enter') takeSnapshot();
    else if (e.key === 'Escape') {
      e.stopPropagation();
      composing = false;
    }
  }

  // ── Acting on one ──
  const rollback = async (snap) => {
    if (!(await askRestore(game, snap))) return;
    return run($t('game.snapshots.restored'), () => api.post(`/api/games/${game.id}/rollback`, { snapshotId: snap.id }), {
      key: restoreKey(game.id),
      action: { label: $t('game.header.openFolder'), run: () => native.openFolder(game.savePath) }
    });
  };
  // Pinned: no limit, age rule or clean-up removes it. Not a lock.
  const togglePin = (snap) =>
    run(snap.pinned ? $t('game.snapshots.unpinned') : $t('game.snapshots.pinned'), () =>
      api.patch(`/api/games/${game.id}/snapshot/${snap.id}`, { pinned: !snap.pinned })
    );
  // The note is edited in place; Enter or leaving the field saves it,
  // Escape puts it back.
  let noting = null;
  let noteDraft = '';
  async function startNote(snap) {
    noting = snap.id;
    noteDraft = snap.note ?? '';
    await rendered();
    document.getElementById(`note-${snap.id}`)?.focus();
  }
  async function saveNote(snap) {
    if (noting !== snap.id) return;
    noting = null;
    if (noteDraft.trim() === (snap.note ?? '')) return;
    await run('', () => api.patch(`/api/games/${game.id}/snapshot/${snap.id}`, { note: noteDraft }));
  }
  function noteKeydown(e, snap) {
    if (e.key === 'Enter') saveNote(snap);
    else if (e.key === 'Escape') {
      e.stopPropagation();
      noting = null;
    }
  }
  async function deleteSnapshot(snap) {
    const pinnedLine = snap.pinned ? $t('game.snapshots.deletePinned') : '';
    if (!(await askConfirm($t('game.snapshots.deleteConfirm', { snap: named(snap), pinned: pinnedLine }), { title: $t('game.snapshots.deleteTitle'), confirmText: $t('common.delete'), danger: true }))) return;
    run($t('game.snapshots.deleted'), () => api.del(`/api/games/${game.id}/snapshot/${snap.id}`));
  }

  let filesOf = null; // the snapshot whose files are open
  let comparing = null;
  let menuFor = null; // the row whose ⋯ menu is open
  $: menuOf = (snap) => [
    { label: $t('game.snapshots.files'), icon: FileText, run: () => (filesOf = snap) },
    ...(allSnapshots.length > 1 ? [{ label: $t('game.snapshots.compare'), icon: GitCompareArrows, run: () => (comparing = snap) }] : []),
    null,
    { label: $t('common.delete'), icon: Trash2, danger: true, run: () => deleteSnapshot(snap) }
  ];
  // The same menu where the row was right-clicked, or at the control the
  // keyboard or a controller is on. The note being written keeps its own, with
  // Paste. A row takes no focus: closed, the menu gives it back to the control
  // that had it, or to the row's ⋯.
  function rowMenu(e, snap) {
    if (e.target.closest('input')) return;
    const row = e.currentTarget;
    menuFor = null;
    openMenu(e, menuOf(snap), row.contains(document.activeElement) ? document.activeElement : row.querySelector('.more-wrap button'));
  }
</script>

{#if composing}
  <div class="composer" transition:collapse>
    <span class="ctile"><Camera size={17} /></span>
    <input bind:this={composer} placeholder={$t('game.snapshots.commentPlaceholder')} aria-label={$t('game.snapshots.commentPlaceholder')} bind:value={comment} on:keydown={composerKeys} maxlength="200" />
    <button class="btn primary" disabled={$busy} on:click={takeSnapshot}>{$t('game.snapshots.takeNow')}</button>
    <button class="btn ghost" on:click={() => (composing = false)}>{$t('common.cancel')}</button>
  </div>
{/if}

{#if filesOf}
  <SnapshotFiles {game} {runner} snap={filesOf} on:close={() => (filesOf = null)} />
{/if}
{#if comparing}
  <CompareDialog {game} snapshots={allSnapshots} start={comparing} onClose={() => (comparing = null)} />
{/if}

{#if allSnapshots.length === 0}
  <div class="empty">
    <span class="empty-icon"><History size={24} /></span>
    <h3>{$t('game.snapshots.emptyTitle')}</h3>
    <p>{$t('game.snapshots.emptyBody')}</p>
  </div>
{:else}
  {#if filters.useful}
    <div class="filter" role="group" aria-label={$t('game.history.filter.label')}>
      <FilterTabs options={filters.ids.map((id) => [id, filterNames[id]])} counts={filters.counts} bind:value={filter} />
    </div>
  {/if}
  <div bind:this={listEl} class="days">
    {#each groups as group, gi (group.day)}
      <section class="group" style="--g: {Math.min(gi, 6)}">
        <h4 class="day">
          {group.day === 'Today' ? $t('snapshots.day.today') : group.day === 'Yesterday' ? $t('snapshots.day.yesterday') : group.day}
          <span>{back(group.snaps[0])}</span>
        </h4>
        <div class="list">
          {#each group.snaps as snap, si (snap.id)}
            {@const k = snapshotKind(snap, now)}
            {@const s = kindSay(k)}
            {@const from = named3(s.title)}
            <div class="row kind-{k.kind}" class:flash={flashing === snap.id} class:fresh={fresh.has(snap.id)} data-snap={snap.id} style="--i: {Math.min(si, 10)}" role="presentation" on:contextmenu={(e) => rowMenu(e, snap)}>
              <span class="time" title={new Date(snap.timestamp).toLocaleString(dateLocale())}>{new Date(snap.timestamp).toLocaleTimeString(dateLocale(), { hour: 'numeric', minute: '2-digit' })}</span>
              <KindIcon kind={k} colour={from ? `var(--device-${slots.get(from[2]) ?? 5}, var(--device-other))` : ''} />
              <div class="info">
                <div class="title">
                  {#if from}
                    <span class="said" title={say(s.title)}>
                      {#if from[0]}<span class="title-text whole">{from[0]}</span>{/if}
                      <span class="from"><i style="background: var(--device-{slots.get(from[2]) ?? 5}, var(--device-other))"></i><span>{from[2]}</span></span>
                      {#if from[1]}<span class="title-text whole">{from[1]}</span>{/if}
                    </span>
                  {:else}
                    <span class="title-text" title={say(s.title)}>{say(s.title)}</span>
                  {/if}
                  {#if ['manual', 'session', 'safety'].includes(k.kind)}<span class="tag kind">{say(s.label)}</span>{/if}
                  {#if branchCount > 1}<span class="tag">{snap.branch}</span>{/if}
                  {#if snap.id === latestId}<span class="tag latest">{$t('game.snapshots.latest')}</span>{/if}
                  {#if snap.id === inUseId}<span class="tag in-use" title={$t('game.snapshots.inUseTitle')}><Check size={11} strokeWidth={3} />{$t('game.snapshots.inUse')}</span>{/if}
                  {#if snap.problem}<span class="tag damaged" title={snap.problem}>{$t('game.snapshots.damaged')}</span>{/if}
                  {#if snap.pinned}<span class="tag pinned"><Pin size={10} strokeWidth={2.6} />{$t('game.snapshots.pinnedTag')}</span>{/if}
                </div>
                {#if noting === snap.id}
                  <input
                    id="note-{snap.id}"
                    class="note-input"
                    placeholder={$t('game.snapshots.notePlaceholder')}
                    maxlength="500"
                    bind:value={noteDraft}
                    on:keydown={(e) => noteKeydown(e, snap)}
                    on:blur={() => saveNote(snap)}
                  />
                {:else if snap.note}
                  <button class="note" title={$t('game.snapshots.editNote')} on:click={() => startNote(snap)}>{snap.note}</button>
                {/if}
              </div>
              <div class="actions">
                <span class="size">{fmtSize(snap.sizeBytes)}</span>
                <button
                  class="tool"
                  class:pinned={snap.pinned}
                  disabled={$busy}
                  title={snap.pinned ? $t('game.snapshots.unpinTitle') : $t('game.snapshots.pinTitle')}
                  aria-label={snap.pinned ? $t('game.snapshots.unpin') : $t('game.snapshots.pin')}
                  aria-pressed={!!snap.pinned}
                  on:click={() => togglePin(snap)}><Pin size={16} /></button
                >
                <button
                  class="tool"
                  title={snap.note ? $t('game.snapshots.editNote') : $t('game.snapshots.addNote')}
                  aria-label={snap.note ? $t('game.snapshots.editNote') : $t('game.snapshots.addNote')}
                  on:click={() => startNote(snap)}><Pencil size={15} /></button
                >
                <button
                  class="btn small restore"
                  disabled={$busy || !!snap.problem}
                  title={snap.problem ? $t('game.snapshots.cannotRestore', { problem: snap.problem }) : undefined}
                  on:click={() => rollback(snap)}>{$t('game.snapshots.restore')}</button
                >
                <span class="more-wrap">
                  <button
                    class="tool"
                    class:on={menuFor === snap.id}
                    aria-label={$t('game.history.more', { snap: named(snap) })}
                    aria-haspopup="menu"
                    aria-expanded={menuFor === snap.id}
                    on:click={() => (menuFor = menuFor === snap.id ? null : snap.id)}><MoreHorizontal size={17} /></button
                  >
                  {#if menuFor === snap.id}
                    <Dropdown items={menuOf(snap)} open={true} label={$t('game.history.more', { snap: named(snap) })} on:close={() => (menuFor = null)} />
                  {/if}
                </span>
              </div>
            </div>
          {/each}
        </div>
      </section>
    {/each}
  </div>
{/if}

<style>
  .composer {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 16px;
    padding: 10px 10px 10px 12px;
    border-radius: var(--radius-lg);
    border: 1px solid rgba(var(--game-accent-rgb, var(--accent-rgb)), 0.5);
    background: var(--bg-raised);
  }
  .ctile {
    width: 34px;
    height: 34px;
    flex: none;
    border-radius: calc(10px * var(--round, 1));
    display: grid;
    place-items: center;
    background: rgba(var(--game-accent-rgb, var(--accent-rgb)), 0.18);
    color: var(--game-text, var(--accent-text));
  }
  .composer input {
    flex: 1;
    min-width: 0;
  }
  .filter {
    margin: 0 0 12px;
  }
  .days {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .day {
    display: flex;
    align-items: baseline;
    gap: 10px;
    margin: 0 0 6px;
    font-size: var(--text-md);
    font-weight: 600;
    color: var(--text-dim);
    animation: arrive 0.32s cubic-bezier(0.2, 0.7, 0.2, 1) backwards;
    animation-delay: calc(var(--g) * 50ms);
  }
  .day span {
    font-size: var(--text-sm);
    font-weight: 400;
    color: var(--text-faint);
  }
  .list {
    display: flex;
    flex-direction: column;
    background: var(--bg-raised);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
  }
  .row {
    position: relative;
    display: flex;
    align-items: center;
    gap: 16px;
    min-height: 52px;
    padding: 8px 12px 8px 16px;
    border-top: 1px solid var(--border);
    /* The edge, painted rather than a shadow: a shadow bends round the corner
       of a day's first and last row. */
    background: linear-gradient(var(--edge, transparent), var(--edge, transparent)) left / 3px 100% no-repeat;
    animation: arrive 0.32s cubic-bezier(0.2, 0.7, 0.2, 1) backwards;
    animation-delay: calc(var(--g) * 50ms + var(--i) * 25ms);
    transition: background-color 0.15s;
  }
  .row:first-child {
    border-top: none;
    border-radius: var(--radius-lg) var(--radius-lg) 0 0;
  }
  .row:last-child {
    border-radius: 0 0 var(--radius-lg) var(--radius-lg);
  }
  .row:only-child {
    border-radius: var(--radius-lg);
  }
  .row:hover,
  .row:global([data-menu-open]) {
    background-color: var(--bg-hover);
  }
  /* Why it was taken, on its edge: by you accent, after playing green, a
     safety copy amber. Plain automatic ones have none. */
  .row.kind-manual {
    --edge: var(--accent);
  }
  .row.kind-session {
    --edge: var(--success);
  }
  .row.kind-safety {
    --edge: var(--warn);
  }
  /* Opened on this one (from Ctrl+K or the timeline): marked a moment. */
  .row.flash {
    background-color: rgba(var(--game-accent-rgb, var(--accent-rgb)), 0.14);
  }
  /* Just taken: it lights up as it lands, then settles. */
  .row.fresh {
    animation: landed 1.6s cubic-bezier(0.2, 0.7, 0.2, 1);
  }
  @keyframes landed {
    0% {
      transform: translateY(-6px);
      background-color: rgba(var(--game-accent-rgb, var(--accent-rgb)), 0.22);
    }
    30% {
      transform: none;
    }
    100% {
      background-color: transparent;
    }
  }
  .time {
    flex: none;
    width: 76px;
    font-size: var(--text-md);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .info {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }
  /* What does not fit beside the title goes under it, before the title is cut
     short. */
  .title {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 8px;
    min-width: 0;
  }
  .said {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .title-text {
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .title-text.whole {
    flex: none;
  }
  /* The device a save came over from, in its colour everywhere. */
  .from {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    font-size: var(--text-sm);
    color: var(--text-dim);
    white-space: nowrap;
  }
  .from i {
    flex: none;
    width: 8px;
    height: 8px;
    border-radius: 50%;
  }
  .from span {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .size {
    min-width: 62px;
    font-size: var(--text-sm);
    font-variant-numeric: tabular-nums;
    text-align: right;
    color: var(--text-faint);
  }
  .tag {
    flex: none;
    display: inline-flex;
    align-items: center;
    height: 20px;
    padding: 0 8px;
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-size: var(--text-xs);
    font-weight: 600;
    color: var(--text-dim);
    white-space: nowrap;
  }
  .kind-safety .tag.kind {
    border-color: rgba(var(--warn-rgb), 0.45);
    color: var(--warn);
  }
  .kind-manual .tag.kind {
    border-color: var(--accent);
    color: var(--accent-text);
  }
  .kind-session .tag.kind {
    border-color: rgba(var(--success-rgb), 0.45);
    color: var(--success);
  }
  .tag.damaged {
    border-color: rgba(var(--danger-rgb), 0.5);
    color: var(--danger-text);
  }
  .tag.latest {
    border-color: rgba(var(--success-rgb), 0.45);
    color: var(--success);
  }
  .tag.in-use {
    gap: 4px;
    border-color: transparent;
    background: rgba(var(--success-rgb), 0.16);
    color: var(--success);
  }
  .tag.pinned {
    gap: 4px;
    border-color: transparent;
    background: var(--accent-soft);
    color: var(--accent-text);
  }
  .note {
    display: block;
    max-width: 100%;
    padding: 0;
    border: none;
    background: none;
    color: var(--text-dim);
    font: inherit;
    font-size: var(--text-md);
    font-style: italic;
    text-align: left;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: text;
  }
  .note:hover {
    color: var(--text);
  }
  .note-input {
    width: 100%;
    margin: 2px 0;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
  }
  .size {
    margin-right: 10px;
  }
  .restore {
    margin: 0 4px;
  }
  .more-wrap {
    position: relative;
  }
  .tool {
    width: 30px;
    height: 30px;
    display: grid;
    place-items: center;
    border: 0;
    border-radius: calc(8px * var(--round, 1));
    background: transparent;
    color: var(--text-faint);
    cursor: pointer;
    transition:
      background 0.15s,
      color 0.15s;
  }
  .tool:hover:not(:disabled),
  .tool.on {
    background: var(--bg-active);
    color: var(--text);
  }
  /* Pinned: the pin is down, and lit. */
  .tool.pinned {
    background: var(--accent-soft);
    color: var(--accent-text);
  }
  .tool.pinned :global(svg) {
    fill: currentColor;
  }
  .empty {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    padding: 36px 20px;
    border-radius: var(--radius-lg);
    border: 1.5px dashed var(--border-strong);
    text-align: center;
    color: var(--text-dim);
  }
  .empty-icon {
    width: 48px;
    height: 48px;
    border-radius: calc(14px * var(--round, 1));
    display: grid;
    place-items: center;
    background: var(--bg-active);
    color: var(--text-faint);
  }
</style>
