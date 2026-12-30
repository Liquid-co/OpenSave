<script>
  // How the library looks: cover style, tiles per row, tile size, and the
  // Recently played row, in the library's View menu. Settings has the same
  // choices as rows (views/settings/LibraryRows.svelte); both change the same
  // thing, at once. See lib/libraryview.js.
  //
  // Every choice is a row of buttons rather than a list box, so what can be
  // picked is in view, and one marker slides to the one picked.
  import CoverStyles from './CoverStyles.svelte';
  import { t } from '../../lib/i18n.js';
  import { slidingIndicator } from '../../lib/motion.js';
  import { libraryView, TILE_SIZES, COLUMN_CHOICES } from '../../lib/libraryview.js';

  const set = (patch) => libraryView.update((v) => ({ ...v, ...patch }));
  $: fixed = $libraryView.columns !== 'auto';
</script>

<div class="options">
  <div class="group">
    <span class="label">{$t('home.viewOptions.covers')}</span>
    <CoverStyles />
  </div>

  <div class="group">
    <span class="label" id="lv-columns">{$t('home.viewOptions.tilesPerRow')}</span>
    <div class="seg" role="radiogroup" aria-labelledby="lv-columns" use:slidingIndicator={{ mode: 'fill', className: 'seg-mark' }}>
      {#each COLUMN_CHOICES as c}
        <button
          class:on={$libraryView.columns === c}
          class:wide={c === 'auto'}
          role="radio"
          aria-checked={$libraryView.columns === c}
          title={c === 'auto' ? $t('home.viewOptions.autoFit') : ''}
          on:click={() => set({ columns: c })}
        >
          {c === 'auto' ? $t('home.viewOptions.auto') : c}
        </button>
      {/each}
    </div>
  </div>

  <div class="group" class:off={fixed}>
    <span class="label" id="lv-size">{$t('home.viewOptions.tileSize')}</span>
    <div class="seg" role="radiogroup" aria-labelledby="lv-size" use:slidingIndicator={{ mode: 'fill', className: 'seg-mark' }}>
      {#each Object.keys(TILE_SIZES) as id}
        <button class:on={$libraryView.size === id} class:wide={true} role="radio" aria-checked={$libraryView.size === id} disabled={fixed} on:click={() => set({ size: id })}>
          {$t('libraryView.tile.' + id)}
        </button>
      {/each}
    </div>
    {#if fixed}<p class="note">{$t('home.viewOptions.fixedNote')}</p>{/if}
  </div>

  <label class="check">
    <input type="checkbox" checked={$libraryView.overview} on:change={(e) => set({ overview: e.currentTarget.checked })} />
    {$t('home.viewOptions.overview')}
  </label>
</div>

<style>
  .options {
    display: flex;
    flex-direction: column;
    gap: 18px;
  }
  .group {
    display: flex;
    flex-direction: column;
    gap: 8px;
    transition: opacity 0.15s;
  }
  .group.off {
    opacity: 0.55;
  }
  .label {
    font-size: var(--text-md);
    font-weight: 600;
    color: var(--text-dim);
  }

  /* A row of choices on a track, one marker sliding to the one picked. */
  .seg {
    display: flex;
    padding: 3px;
    gap: 2px;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: calc(10px * var(--round, 1));
  }
  .seg button {
    flex: 1;
    min-width: 0;
    height: 30px;
    padding: 0 6px;
    border: 1px solid transparent;
    border-radius: calc(7px * var(--round, 1));
    background: transparent;
    color: var(--text-dim);
    font: inherit;
    font-size: var(--text-md);
    cursor: pointer;
    transition: color 0.12s;
  }
  .seg button.wide {
    flex: 1.8;
  }
  .seg button:hover:not(:disabled) {
    color: var(--text);
  }
  .seg button.on {
    background: var(--bg-active);
    border-color: var(--border-strong);
    color: var(--text);
    font-weight: 600;
  }
  .seg:global(.slides) button {
    position: relative;
    z-index: 1;
  }
  .seg:global(.slides) button.on {
    background: transparent;
    border-color: transparent;
  }
  .seg :global(.seg-mark) {
    background: var(--bg-active);
    border: 1px solid var(--border-strong);
    border-radius: calc(7px * var(--round, 1));
  }
  .seg button:disabled {
    cursor: default;
  }
  .note {
    font-size: var(--text-sm);
    color: var(--text-faint);
    line-height: 1.45;
  }
  .check {
    font-size: var(--text-base);
  }
</style>
