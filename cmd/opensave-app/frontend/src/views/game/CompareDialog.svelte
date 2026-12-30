<script>
  // Two snapshots of a game side by side: which files one has that the other
  // does not, and which both have in different versions. Read from the
  // archives' own lists, so it is instant (see snapshot/compare.go).
  import Select from '../../components/ui/Select.svelte';
  import FilePen from 'lucide-svelte/icons/file-pen';
  import FilePlus from 'lucide-svelte/icons/file-plus';
  import FileMinus from 'lucide-svelte/icons/file-minus';
  import GitCompareArrows from 'lucide-svelte/icons/git-compare-arrows';
  import ArrowLeftRight from 'lucide-svelte/icons/arrow-left-right';
  import Modal from '../../components/ui/Modal.svelte';
  import Spinner from '../../components/ui/Spinner.svelte';
  import { api } from '../../lib/api.js';
  import { fmtSize } from '../../lib/format.js';
  import { kindWords, snapshotKind, whenLabel } from '../../lib/snapshots.js';
  import { t } from '../../lib/i18n.js';

  export let game;
  /** Every snapshot of the game, newest first. */
  export let snapshots = [];
  /** The one it was opened from: compared with the one before it. */
  export let start;
  export let onClose = () => {};

  const index = snapshots.findIndex((s) => s.id === start.id);
  let to = start.id;
  let from = (snapshots[index + 1] ?? snapshots[index - 1] ?? start).id;

  let result = null;
  let error = '';
  let loading = false;
  $: compare(from, to);
  async function compare(a, b) {
    loading = true;
    error = '';
    try {
      result = await api.get(`/api/games/${game.id}/snapshot/${a}/compare/${b}`);
    } catch (e) {
      error = e.message;
      result = null;
    } finally {
      loading = false;
    }
  }

  $: say = (x) => x.text ?? $t(x.key, x.params);
  $: titleOf = (s) => s.note || say(kindWords(snapshotKind(s)).title);
  // The list says what each one is; the closed box only when, since the card
  // under it says the rest.
  $: options = snapshots.map((s) => ({ value: s.id, label: `${whenLabel(s.timestamp)} — ${titleOf(s)}`, short: whenLabel(s.timestamp) }));
  $: byId = (id) => snapshots.find((s) => s.id === id);
  const swap = () => ([from, to] = [to, from]);
  const icons = { changed: FilePen, added: FilePlus, removed: FileMinus };
  const SUM_KEYS = { changed: 'game.compare.nChanged', added: 'game.compare.nAdded', removed: 'game.compare.nRemoved' };
  $: counts = ['changed', 'added', 'removed'].map((c) => [c, (result?.changes ?? []).filter((x) => x.change === c).length]);
  const sizes = (c) =>
    c.change === 'changed' ? `${fmtSize(c.fromSize)} → ${fmtSize(c.toSize)}` : fmtSize(c.change === 'added' ? c.toSize : c.fromSize);
</script>

<Modal title={$t('game.compare.title')} icon={GitCompareArrows} {onClose} width={680} height="auto" maxHeight="min(82 * var(--vh), 720px)">
  <svelte:fragment slot="sub">{game.name}</svelte:fragment>
  <div class="body">
    <div class="pick">
      {#each [['from', from], ['to', to]] as [side, id], i (side)}
        {@const snap = byId(id)}
        {@const k = snap ? snapshotKind(snap) : null}
        {#if i === 1}
          <button class="swap" on:click={swap} title={$t('game.compare.swap')} aria-label={$t('game.compare.swap')}><ArrowLeftRight size={16} /></button>
        {/if}
        <div class="side">
          <span class="cap" aria-hidden="true">{$t('game.compare.' + side)}</span>
          {#if side === 'from'}
            <Select bind:value={from} label={$t('game.compare.from')} {options} />
          {:else}
            <Select bind:value={to} label={$t('game.compare.to')} {options} />
          {/if}
          {#if snap}
            <!-- What it is, as its row in History says it: the edge and the
                 tag in the colour of why it was taken. -->
            <div class="what kind-{k.kind}">
              <span class="title">{titleOf(snap)}</span>
              <span class="meta"><span class="tag kind">{say(kindWords(k).label)}</span><span>{fmtSize(snap.sizeBytes)}</span></span>
            </div>
          {/if}
        </div>
      {/each}
    </div>

    <div class="result">
      {#if error}
        <p class="quiet">{$t('game.compare.failed', { error })}</p>
      {:else if !result}
        <p class="quiet"><Spinner size={13} /> {$t('game.compare.comparing')}</p>
      {:else if result.changes.length === 0}
        <p class="quiet same">{from === to ? $t('game.compare.same') : $t('game.compare.noDiff', { n: result.unchanged })}</p>
      {:else}
        <div class="sums" class:stale={loading}>
          {#each counts as [c, n] (c)}
            <span class="sum {c}" class:none={!n}><svelte:component this={icons[c]} size={14} />{$t(SUM_KEYS[c], { n })}</span>
          {/each}
          {#if result.unchanged}<span class="sum none">{$t('game.compare.nSame', { n: result.unchanged })}</span>{/if}
        </div>
        <ul class:stale={loading}>
          {#each result.changes as c, i (c.location + '/' + c.path)}
            <li class="change {c.change}" style="--i: {Math.min(i, 8)}">
              <span class="icon"><svelte:component this={icons[c.change]} size={14} /></span>
              <span class="path" title={c.path}>{#if c.location}<span class="loc">{c.location}</span>{/if}{c.path}</span>
              <span class="kind">{$t('game.compare.' + c.change)}</span>
              <span class="sizes">{sizes(c)}</span>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  </div>
</Modal>

<style>
  .body {
    padding: 18px 22px 22px;
    overflow: auto;
    display: flex;
    flex-direction: column;
    gap: 18px;
  }
  .pick {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
    gap: 10px;
    align-items: start;
  }
  .side {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .cap {
    font-size: var(--text-xs);
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--text-faint);
  }
  .side :global(.select) {
    width: 100%;
  }
  .swap {
    align-self: start;
    margin-top: 22px;
    width: 36px;
    height: 36px;
    display: grid;
    place-items: center;
    border: 1px solid var(--border-strong);
    border-radius: 50%;
    background: var(--bg);
    color: var(--text-dim);
    cursor: pointer;
    transition:
      color 0.12s,
      background 0.12s,
      transform 0.25s cubic-bezier(0.2, 0.7, 0.2, 1.3);
  }
  .swap:hover {
    color: var(--text);
    background: var(--bg-hover);
  }
  .swap:active {
    transform: rotate(180deg);
  }
  .what {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 9px 12px;
    border-radius: calc(10px * var(--round, 1));
    background: var(--bg);
    border: 1px solid var(--border);
    min-width: 0;
  }
  .what.kind-manual {
    box-shadow: inset 3px 0 0 var(--accent);
  }
  .what.kind-session {
    box-shadow: inset 3px 0 0 var(--success);
  }
  .what.kind-safety {
    box-shadow: inset 3px 0 0 var(--warn);
  }
  .title {
    font-weight: 600;
    font-size: var(--text-md);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .meta {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: var(--text-xs);
    color: var(--text-faint);
  }
  .tag {
    flex: none;
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    padding: 0 7px;
    line-height: 1.6;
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
  .result {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding-top: 16px;
    border-top: 1px solid var(--border);
  }
  .quiet {
    font-size: var(--text-sm);
    color: var(--text-dim);
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .sums {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .sum {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 3px 10px;
    border-radius: 999px;
    background: var(--btn-bg);
    font-size: var(--text-sm);
    font-weight: 600;
  }
  .sum.changed :global(svg) {
    color: var(--accent-text);
  }
  .sum.added :global(svg) {
    color: var(--success);
  }
  .sum.removed :global(svg) {
    color: var(--warn);
  }
  .sum.none {
    font-weight: 400;
    color: var(--text-faint);
    background: transparent;
    border: 1px solid var(--border);
  }
  .sum.none :global(svg) {
    color: var(--text-faint);
  }
  ul {
    list-style: none;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    max-height: 340px;
    overflow: auto;
  }
  .stale {
    opacity: 0.55;
  }
  .change {
    display: grid;
    grid-template-columns: 18px minmax(0, 1fr) auto auto;
    align-items: center;
    gap: 10px;
    padding: 8px 12px;
    font-size: var(--text-sm);
    border-top: 1px solid var(--border);
    animation: found 0.32s cubic-bezier(0.2, 0.8, 0.2, 1) backwards;
    animation-delay: calc(var(--i, 0) * 25ms);
  }
  @keyframes found {
    from {
      transform: translateY(5px);
    }
  }
  .change:first-child {
    border-top: none;
  }
  .icon {
    display: flex;
  }
  .change.changed .icon {
    color: var(--accent-text);
  }
  .change.added .icon {
    color: var(--success);
  }
  .change.removed .icon {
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
  .kind,
  .sizes {
    font-size: var(--text-xs);
    color: var(--text-faint);
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
</style>
