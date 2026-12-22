<script>
  // Where the space goes, in rows of the settings menu: what the snapshots
  // take on disk and what is left, what clean-up would give back, and the
  // games that take the most, or the biggest single snapshots.
  //
  // Every size is what it takes on disk: older snapshots of a game share the
  // files that did not change (snapshot/shared.go), so they take less than
  // they add up to, and `saving` is by how much.
  import { onMount } from 'svelte';
  import BrushCleaning from 'lucide-svelte/icons/brush-cleaning';
  import Pin from 'lucide-svelte/icons/pin';
  import Trash2 from 'lucide-svelte/icons/trash-2';
  import SettingRow from '../../components/ui/SettingRow.svelte';
  import Segmented from '../../components/ui/Segmented.svelte';
  import { api, coverURL } from '../../lib/api.js';
  import { askConfirm, navigate, toast, gameList } from '../../lib/stores.js';
  import { fmtSize } from '../../lib/format.js';
  import { collapse } from '../../lib/motion.js';
  import { shownName, shownNames } from '../../lib/gamename.js';
  import { whenLabel } from '../../lib/snapshots.js';
  import { t } from '../../lib/i18n.js';

  let report = null;
  let error = '';
  let busy = false;
  let sharing = false;

  const onDisk = (disk, whole) => (disk > 0 ? disk : whole);
  export async function load() {
    try {
      const r = await api.get('/api/storage');
      const kept = r.games ?? [];
      const names = shownNames(kept.map((g) => g.name));
      const named = (id, name) => $gameList.find((g) => g.id === id)?.name ?? names[kept.findIndex((g) => g.gameId === id)] ?? shownName(name);
      report = {
        ...r,
        used: onDisk(r.diskBytes, r.totalBytes),
        saving: r.diskBytes > 0 ? Math.max(0, r.totalBytes - r.diskBytes) : 0,
        games: kept.map((g) => ({ ...g, name: named(g.gameId, g.name), used: onDisk(g.diskBytes, g.bytes) })).sort((a, b) => b.used - a.used),
        biggest: (r.biggest ?? []).map((s) => ({ ...s, gameName: named(s.gameId, s.gameName) }))
      };
      error = '';
    } catch (e) {
      error = e.message;
    }
  }
  onMount(load);

  $: largest = Math.max(1, ...(report?.games ?? []).map((g) => g.used));
  // Each game by its cover, as everywhere else it is listed.
  $: coverOf = (gameId, name) => coverURL($gameList.find((g) => g.id === gameId)?.appId, true, name);
  let broken = new Set();
  const lost = (src) => (broken = new Set([...broken, src]));

  // The first few of whichever list is asked for, the rest on asking.
  const FIRST = 5;
  let list = 'games';
  let all = false;
  $: lists = [
    { id: 'games', label: $t('settings.storageUsage.byGame') },
    { id: 'biggest', label: $t('settings.storageUsage.biggest') }
  ];
  $: rows = report?.[list] ?? [];
  $: first = rows.length > FIRST + 1 ? rows.slice(0, FIRST) : rows;
  $: rest = rows.slice(first.length);

  async function cleanUp() {
    busy = true;
    try {
      const res = await api.post('/api/snapshots/prune', {});
      toast(res.removed > 0 ? $t('settings.storageUsage.cleanToast', { n: res.removed, size: fmtSize(res.freedBytes) }) : $t('settings.storageUsage.cleanNone'), 'success');
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      busy = false;
      load();
    }
  }

  // Older snapshots share their unchanged files every few hours on their own;
  // this does it now.
  async function shareNow() {
    sharing = true;
    try {
      const res = await api.post('/api/storage/compact', {});
      toast(
        res.compacted > 0
          ? $t('settings.storageUsage.shareToast', { n: res.compacted, size: fmtSize(res.freed) })
          : $t('settings.storageUsage.shareNone'),
        'success'
      );
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      sharing = false;
      load();
    }
  }

  async function remove(s) {
    const pinned = s.pinned ? ` ${$t('settings.storageUsage.pinnedNote')}` : '';
    if (!(await askConfirm($t('settings.storageUsage.deleteConfirmBody', { size: fmtSize(s.bytes), game: s.gameName, when: whenLabel(s.timestamp), pinned }), { title: $t('settings.storageUsage.deleteConfirmTitle'), confirmText: $t('common.delete'), danger: true }))) return;
    try {
      await api.del(`/api/games/${s.gameId}/snapshot/${s.snapshotId}`);
      toast($t('settings.storageUsage.freedToast', { size: fmtSize(s.bytes) }), 'success');
    } catch (e) {
      toast(e.message, 'error');
    }
    load();
  }
</script>

<SettingRow id="spaceUsed">
  <svelte:fragment slot="below">
    {#if error}
      <p class="note">{$t('settings.storageUsage.readError', { error })}</p>
    {:else if !report}
      <div class="skeleton" style="height: 120px"></div>
    {:else}
      <div class="summary">
        <div class="total">{fmtSize(report.used)}</div>
        <dl>
          <div><dt>{$t('settings.storageUsage.statSnapshots')}</dt><dd>{report.snapshots}</dd></div>
          {#if report.saving > 0}<div><dt>{$t('settings.storageUsage.statSaved')}</dt><dd>{fmtSize(report.saving)}</dd></div>{/if}
          {#if report.freeKnown}<div><dt>{$t('settings.storageUsage.statFree')}</dt><dd>{fmtSize(report.freeBytes)}</dd></div>{/if}
        </dl>
        {#if report.reclaimable > 0}
          <button class="btn small primary" disabled={busy} title={$t('settings.storageUsage.reclaimHint', { n: report.reclaimableSnapshots })} on:click={cleanUp}>
            <BrushCleaning size={14} />{busy ? $t('settings.storageUsage.cleaning') : $t('settings.storageUsage.cleanNow', { size: fmtSize(report.reclaimable) })}
          </button>
        {/if}
      </div>

      {#if report.snapshots > 0}
        <Segmented options={lists} value={list} label={$t('settings.storage.spaceUsed')} on:change={(e) => ((list = e.detail), (all = false))} />
        {#each [first, all ? rest : []] as part, p}
          {#if part.length}
            <ul transition:collapse={{ duration: p ? 200 : 0 }}>
              {#each part as r (r.snapshotId ?? r.gameId)}
                {@const name = r.gameName ?? r.name}
                {@const src = coverOf(r.gameId, name)}
                <li>
                  <span class="art" aria-hidden="true">{#if src && !broken.has(src)}<img {src} alt="" loading="lazy" on:error={() => lost(src)} />{/if}</span>
                  <button class="name" title={$t('settings.storageUsage.openGameTitle', { name })} on:click={() => navigate('game', { gameId: r.gameId })}>{name}</button>
                  {#if r.snapshotId}
                    <span class="what">{whenLabel(r.timestamp)}{#if r.pinned}<Pin size={12} aria-label={$t('settings.storageUsage.pinnedBadge')} />{/if}{#if r.note}<span class="said">{r.note}</span>{/if}</span>
                    <span class="size">{fmtSize(r.bytes)}</span>
                    <button class="btn small ghost icon" title={$t('settings.storageUsage.deleteSnapshotTitle')} aria-label={$t('settings.storageUsage.deleteSnapshotAria')} on:click={() => remove(r)}><Trash2 size={14} /></button>
                  {:else}
                    <span class="bar"><span style="width: {Math.max(2, (r.used / largest) * 100)}%"></span></span>
                    <span class="count">{$t('home.tile.snapshots', { n: r.snapshots })}</span>
                    <span class="size">{fmtSize(r.used)}</span>
                  {/if}
                </li>
              {/each}
            </ul>
          {/if}
        {/each}
        {#if rest.length}
          <button class="btn small ghost all" aria-expanded={all} on:click={() => (all = !all)}>{all ? $t('settings.storageUsage.fewer') : $t('settings.storageUsage.showAll', { n: rows.length })}</button>
        {/if}
      {/if}
    {/if}
  </svelte:fragment>
</SettingRow>

<SettingRow id="shareFiles" label={$t('settings.storageUsage.shareLabel')} hint={$t('settings.storageUsage.shareHint')}>
  <button class="btn small" disabled={sharing} on:click={shareNow}>{sharing ? $t('settings.storageUsage.sharing') : $t('settings.storageUsage.shareNow')}</button>
</SettingRow>

<style>
  .note {
    font-size: var(--text-md);
    color: var(--text-dim);
  }
  .summary {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 10px 32px;
    padding: 5px 0 16px;
  }
  .total {
    font-size: var(--text-2xl);
    font-weight: 700;
    letter-spacing: -0.01em;
    line-height: 1.1;
    font-variant-numeric: tabular-nums;
  }
  dl {
    flex: 1;
    display: flex;
    flex-wrap: wrap;
    gap: 6px 28px;
  }
  dt {
    font-size: var(--text-sm);
    color: var(--text-dim);
  }
  dd {
    margin-top: 1px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  ul:first-of-type {
    padding-top: 8px;
  }
  /* One line each, both lists the same height, so choosing the other moves
     nothing below. */
  li {
    display: flex;
    align-items: center;
    gap: 14px;
    height: 42px;
  }
  .art {
    width: 24px;
    height: 32px;
    flex: none;
    border-radius: calc(4px * var(--round, 1));
    background: var(--bg-active);
    overflow: hidden;
  }
  .art img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .name {
    flex: 0 1 190px;
    min-width: 0;
    padding: 4px 0;
    border: 0;
    background: transparent;
    color: var(--text);
    font: inherit;
    font-size: var(--text-md);
    font-weight: 600;
    text-align: left;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: pointer;
  }
  .name:hover {
    color: var(--accent-text);
  }
  .bar {
    flex: 1;
    min-width: 60px;
    height: 8px;
    border-radius: 999px;
    background: var(--bg-active);
    overflow: hidden;
  }
  .bar span {
    display: block;
    height: 100%;
    border-radius: 999px;
    background: var(--accent);
  }
  .count,
  .what,
  .size {
    font-size: var(--text-md);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .count {
    width: 92px;
    color: var(--text-dim);
    text-align: right;
  }
  .what {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 10px;
    color: var(--text-dim);
  }
  .what :global(svg) {
    flex: none;
    color: var(--accent-text);
  }
  .said {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .size {
    width: 72px;
    font-weight: 600;
    text-align: right;
  }
  .all {
    margin: 4px 0 2px -10px;
  }
  @container app (max-width: 820px) {
    .count {
      display: none;
    }
  }
</style>
