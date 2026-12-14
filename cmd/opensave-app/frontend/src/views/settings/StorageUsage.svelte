<script>
  // Where the space goes: each game's share, the biggest snapshots, free
  // space, and what clean-up would give back — before pressing it.
  import { onMount } from 'svelte';
  import BrushCleaning from 'lucide-svelte/icons/brush-cleaning';
  import Layers from 'lucide-svelte/icons/layers';
  import Pin from 'lucide-svelte/icons/pin';
  import Trash2 from 'lucide-svelte/icons/trash-2';
  import { api } from '../../lib/api.js';
  import { askConfirm, navigate, toast } from '../../lib/stores.js';
  import { fmtSize } from '../../lib/format.js';
  import { whenLabel } from '../../lib/snapshots.js';
  import { t } from '../../lib/i18n.js';

  let report = null;
  let error = '';
  let busy = false;
  let sharing = false;

  async function load() {
    try {
      report = await api.get('/api/storage');
      error = '';
    } catch (e) {
      error = e.message;
    }
  }
  onMount(load);

  $: largest = Math.max(1, ...(report?.games ?? []).map((g) => g.bytes));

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

  $: saving = report && report.diskBytes > 0 ? Math.max(0, report.totalBytes - report.diskBytes) : 0;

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

{#if error}
  <p class="hint">{$t('settings.storageUsage.readError', { error })}</p>
{:else if !report}
  <div class="skeleton" style="height: 120px"></div>
{:else}
  <div class="summary">
    <div>
      <div class="total">{fmtSize(report.totalBytes)}</div>
      <div class="hint">{$t('settings.storageUsage.totalSub', { n: report.snapshots })}{#if report.freeKnown}{' · '}{$t('settings.storageUsage.freeOnDrive', { size: fmtSize(report.freeBytes) })}{/if}</div>
    </div>
    <button class="btn small" class:primary={report.reclaimable > 0} disabled={busy || report.reclaimable === 0} on:click={cleanUp}>
      <BrushCleaning size={14} />
      {#if busy}{$t('settings.storageUsage.cleaning')}{:else if report.reclaimable > 0}{$t('settings.storageUsage.cleanNow', { size: fmtSize(report.reclaimable) })}{:else}{$t('settings.storageUsage.cleanNone')}{/if}
    </button>
  </div>
  {#if report.reclaimable > 0}
    <p class="hint">
      {$t('settings.storageUsage.reclaimHint', { n: report.reclaimableSnapshots })}
    </p>
  {/if}
  <div class="sharing">
    <Layers size={14} />
    <p class="hint">
      {#if saving > 0}
        <strong>{$t('settings.storageUsage.onDisk', { size: fmtSize(report.diskBytes) })}</strong> — {$t('settings.storageUsage.savingLess', { size: fmtSize(saving) })}
      {:else}
        {$t('settings.storageUsage.sharingExplain')}
      {/if}
      {$t('settings.storageUsage.newestComplete')}
    </p>
    <button class="btn small ghost" disabled={sharing} on:click={shareNow}>{sharing ? $t('settings.storageUsage.sharing') : $t('settings.storageUsage.shareNow')}</button>
  </div>

  {#if report.games.length}
    <ul class="games">
      {#each report.games as g}
        <li>
          <button class="game" on:click={() => navigate('game', { gameId: g.gameId })} title={$t('settings.storageUsage.openGameTitle', { name: g.name })}>
            <span class="name">{g.name}</span>
            <span class="bar"><span style="width: {Math.max(2, (g.bytes / largest) * 100)}%"></span></span>
            <span class="size">{fmtSize(g.bytes)}</span>
            <span class="meta">
              {$t('home.tile.snapshots', { n: g.snapshots })}{#if g.pinned}{' · '}{$t('settings.storageUsage.pinnedCount', { n: g.pinned })}{/if}{#if g.diskBytes > 0 && g.diskBytes < g.bytes}{' · '}{$t('settings.storageUsage.onDisk', { size: fmtSize(g.diskBytes) })}{/if}{#if g.reclaimable}{' · '}{$t('settings.storageUsage.toClean', { size: fmtSize(g.reclaimable) })}{/if}
            </span>
          </button>
        </li>
      {/each}
    </ul>
  {/if}

  {#if report.biggest.length}
    <h4>{$t('settings.storageUsage.biggest')}</h4>
    <ul class="biggest">
      {#each report.biggest as s}
        <li>
          <span class="size">{fmtSize(s.bytes)}</span>
          <span class="what">
            <span class="name">{s.gameName}</span>
            <span class="meta">{whenLabel(s.timestamp)}{#if s.note}{' · '}{s.note}{/if}</span>
          </span>
          {#if s.pinned}<span class="pinned"><Pin size={11} />{$t('settings.storageUsage.pinnedBadge')}</span>{/if}
          <button class="btn small ghost icon" title={$t('settings.storageUsage.deleteSnapshotTitle')} aria-label={$t('settings.storageUsage.deleteSnapshotAria')} on:click={() => remove(s)}><Trash2 size={14} /></button>
        </li>
      {/each}
    </ul>
  {/if}
{/if}

<style>
  .summary {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-bottom: 8px;
  }
  .sharing {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    margin: 4px 0 8px;
    color: var(--text-muted);
  }
  .sharing :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .sharing .hint {
    flex: 1;
    margin: 0;
  }
  .sharing strong {
    color: var(--text);
    font-weight: 600;
  }
  .sharing .btn {
    flex: none;
  }
  .total {
    font-size: var(--text-xl);
    font-weight: 700;
    letter-spacing: -0.01em;
  }
  .games,
  .biggest {
    list-style: none;
    margin-top: 12px;
  }
  .game {
    display: grid;
    grid-template-columns: minmax(120px, 200px) 1fr 80px;
    grid-template-rows: auto auto;
    column-gap: 12px;
    align-items: center;
    width: 100%;
    padding: 7px 8px;
    border: none;
    border-radius: calc(8px * var(--round, 1));
    background: transparent;
    color: var(--text);
    font: inherit;
    text-align: left;
    cursor: pointer;
  }
  .game:hover {
    background: var(--bg-hover);
  }
  .game .name {
    font-size: var(--text-sm);
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .bar {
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
  .size {
    font-size: var(--text-sm);
    font-variant-numeric: tabular-nums;
    text-align: right;
    white-space: nowrap;
  }
  .game .meta {
    grid-column: 1 / -1;
    font-size: var(--text-xs);
    color: var(--text-faint);
    margin-top: 2px;
  }
  h4 {
    margin: 18px 0 0;
    font-size: var(--text-xs);
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--text-faint);
  }
  .biggest li {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 6px 8px;
    border-radius: calc(8px * var(--round, 1));
  }
  .biggest li:hover {
    background: var(--bg-hover);
  }
  .biggest .size {
    width: 70px;
    text-align: left;
    font-weight: 600;
  }
  .what {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .what .name {
    font-size: var(--text-sm);
  }
  .what .meta {
    font-size: var(--text-xs);
    color: var(--text-faint);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .pinned {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    padding: 0 7px;
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent-text);
    font-size: var(--text-xs);
    font-weight: 600;
  }
</style>
