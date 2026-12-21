<script>
  // "Restore this snapshot?", answered knowing what it would do: the files it
  // changes, brings back and removes, worked out by the daemon without
  // touching anything. See lib/restore.js.
  import RotateCcw from 'lucide-svelte/icons/rotate-ccw';
  import FilePen from 'lucide-svelte/icons/file-pen';
  import FilePlus from 'lucide-svelte/icons/file-plus';
  import FileMinus from 'lucide-svelte/icons/file-minus';
  import History from 'lucide-svelte/icons/history';
  import Modal from './ui/Modal.svelte';
  import ModalFoot from './ui/ModalFoot.svelte';
  import Spinner from './ui/Spinner.svelte';
  import { api } from '../lib/api.js';
  import { fmtSize } from '../lib/format.js';
  import { whenLabel } from '../lib/snapshots.js';
  import { restoreRequest, answerRestore, summarize, describeSummary } from '../lib/restore.js';
  import { t } from '../lib/i18n.js';

  let preview = null;
  let error = '';
  let loadedFor = null;

  $: req = $restoreRequest;
  $: if (req && loadedFor !== req.snap.id) load(req);

  async function load(r) {
    loadedFor = r.snap.id;
    preview = null;
    error = '';
    try {
      preview = summarize(await api.get(`/api/games/${r.game.id}/snapshot/${r.snap.id}/preview`));
    } catch (e) {
      // Not knowing is no reason to refuse: the restore is still safe to do,
      // and the dialog says it could not look first.
      error = e.message;
    }
  }

  function answer(yes) {
    loadedFor = null;
    answerRestore(yes);
  }

  const icons = { changed: FilePen, restored: FilePlus, removed: FileMinus };
  const sizes = (c) =>
    c.change === 'changed'
      ? `${fmtSize(c.currentSize)} → ${fmtSize(c.snapshotSize)}`
      : fmtSize(c.change === 'restored' ? c.snapshotSize : c.currentSize);
</script>

{#if req}
  <Modal title={$t('restore.title')} icon={RotateCcw} onClose={() => answer(false)} width={600} height="auto" maxHeight="min(80 * var(--vh), 680px)">
    <svelte:fragment slot="sub">
      {req.game.name}, {$t('restore.snapshotFrom', { when: whenLabel(req.snap.timestamp) })}
    </svelte:fragment>

    <div class="body">
      {#if !preview && !error}
        <p class="quiet"><Spinner size={13} /> {$t('restore.comparing')}</p>
      {:else if error}
        <p class="quiet">{$t('restore.compareError', { error })}</p>
      {:else if preview.identical}
        <p class="lead">{$t('restore.identical')}</p>
      {:else}
        <p class="lead">{describeSummary(preview, $t)}{#if preview.unchanged}{$t('restore.unchanged', { n: preview.unchanged })}{/if}</p>
        <ul class="files">
          {#each preview.changes as c, i}
            <li class="file {c.change}" style="--i: {Math.min(i, 8)}">
              <span class="kind"><svelte:component this={icons[c.change]} size={14} /></span>
              <span class="path" title={c.path}>{#if c.location}<span class="loc">{c.location}</span>{/if}{c.path}</span>
              <span class="what">{c.change === 'changed' ? $t('restore.changes') : c.change === 'restored' ? $t('restore.comesBack') : $t('restore.removed')}</span>
              <span class="size">{sizes(c)}</span>
            </li>
          {/each}
        </ul>
      {/if}
      {#if preview?.kept}
        <p class="quiet">{$t('restore.kept', { n: preview.kept })}</p>
      {/if}
      {#if preview?.notWritten}
        <p class="quiet">{$t('restore.notWritten', { n: preview.notWritten })}</p>
      {/if}
      {#if preview?.unplaced?.length}
        <p class="quiet">
          {$t('restore.unplaced', { names: preview.unplaced.map((n) => `“${n}”`).join(', ') })}
        </p>
      {/if}
      <p class="safe"><History size={14} class="inline-icon" />{$t('restore.safe')}</p>
    </div>

    <ModalFoot>
      <span></span>
      <div class="actions">
        <button class="btn" on:click={() => answer(false)}>{$t('common.cancel')}</button>
        <button class="btn primary" on:click={() => answer(true)}>{preview?.identical ? $t('restore.anyway') : $t('restore.restore')}</button>
      </div>
    </ModalFoot>
  </Modal>
{/if}

<style>
  .body {
    padding: 16px 22px 6px;
    display: flex;
    flex-direction: column;
    gap: 12px;
    min-height: 0;
    overflow: auto;
  }
  .lead {
    font-size: var(--text-md);
  }
  /* What it would do arrives as it is worked out: the summary, then the
     files a row after the row above. Movement only. */
  .lead,
  .file {
    animation: found 0.36s cubic-bezier(0.2, 0.8, 0.2, 1) backwards;
  }
  .file {
    animation-delay: calc(60ms + var(--i, 0) * 30ms);
  }
  @keyframes found {
    from {
      transform: translateY(6px);
    }
  }
  .quiet {
    display: flex;
    align-items: center;
    gap: 8px;
    color: var(--text-dim);
    font-size: var(--text-sm);
  }
  .files {
    list-style: none;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    max-height: 320px;
    overflow: auto;
  }
  .file {
    display: grid;
    grid-template-columns: 18px minmax(0, 1fr) auto auto;
    align-items: center;
    gap: 10px;
    padding: 7px 12px;
    font-size: var(--text-sm);
    border-top: 1px solid var(--border);
  }
  .file:first-child {
    border-top: none;
  }
  .kind {
    display: flex;
  }
  .file.changed .kind {
    color: var(--accent-text);
  }
  .file.restored .kind {
    color: var(--success);
  }
  .file.removed .kind {
    color: var(--warn);
  }
  .path {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: var(--text-xs);
  }
  .loc {
    margin-right: 6px;
    padding: 0 6px;
    border-radius: 999px;
    background: var(--btn-bg);
    color: var(--text-dim);
    font-family: inherit;
  }
  .what,
  .size {
    color: var(--text-faint);
    font-size: var(--text-xs);
    white-space: nowrap;
  }
  .safe {
    font-size: var(--text-xs);
    color: var(--text-dim);
  }
  .actions {
    display: flex;
    gap: 8px;
  }
</style>
