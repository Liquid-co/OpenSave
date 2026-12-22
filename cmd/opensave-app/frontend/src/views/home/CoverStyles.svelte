<script>
  // The library's two cover styles, each a sketch of the shelf it makes.
  // `small` for a row of the settings menu; full width in the Library's own
  // View menu. See lib/libraryview.js.
  import Check from 'lucide-svelte/icons/check';
  import { t } from '../../lib/i18n.js';
  import { libraryView, COVER_STYLES } from '../../lib/libraryview.js';

  export let small = false;
</script>

<div class="styles" class:small role="radiogroup" aria-label={$t('home.viewOptions.covers')}>
  {#each Object.keys(COVER_STYLES) as id}
    {@const on = $libraryView.cover === id}
    <button class="style" class:on role="radio" aria-checked={on} on:click={() => libraryView.update((v) => ({ ...v, cover: id }))}>
      <span class="mini {id}" aria-hidden="true">
        {#each Array(id === 'wide' ? 3 : 5) as _, i}<span style="--i: {i}"></span>{/each}
      </span>
      <span class="style-name">{$t('libraryView.cover.' + id)}</span>
      {#if on}<span class="tick"><Check size={small ? 10 : 12} strokeWidth={3} /></span>{/if}
    </button>
  {/each}
</div>

<style>
  .styles {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }
  .style {
    position: relative;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    padding: 14px 10px 12px;
    background: var(--bg);
    border: 1.5px solid var(--border);
    border-radius: calc(12px * var(--round, 1));
    color: var(--text-dim);
    font: inherit;
    cursor: pointer;
    transition:
      border-color 0.15s,
      background 0.15s,
      color 0.15s,
      transform 0.16s cubic-bezier(0.2, 0.7, 0.2, 1.4);
  }
  .style:hover {
    border-color: var(--border-strong);
    color: var(--text);
  }
  .style:active {
    transform: scale(0.97);
  }
  .style.on {
    border-color: var(--accent);
    background: linear-gradient(0deg, var(--accent-soft), var(--accent-soft)), var(--bg);
    color: var(--text);
  }
  .tick {
    position: absolute;
    top: 7px;
    right: 7px;
    width: 18px;
    height: 18px;
    border-radius: 50%;
    display: grid;
    place-items: center;
    background: var(--accent-fill);
    color: var(--on-accent);
    animation: tick-in 0.2s cubic-bezier(0.2, 0.7, 0.2, 1.4) backwards;
  }
  @keyframes tick-in {
    from {
      transform: scale(0.4);
      opacity: 0;
    }
  }
  .style-name {
    font-size: var(--text-md);
    font-weight: 600;
    white-space: nowrap;
  }
  .mini {
    display: grid;
    gap: 4px;
    width: 100%;
    max-width: 150px;
    height: 44px;
    align-content: center;
  }
  .mini.wide {
    grid-template-columns: repeat(3, 1fr);
  }
  .mini.tall {
    grid-template-columns: repeat(5, 1fr);
  }
  .mini span {
    border-radius: calc(3px * var(--round, 1));
    background: linear-gradient(160deg, rgba(var(--accent-rgb), 0.5), rgba(var(--accent-rgb), 0.15));
    transition: transform 0.25s cubic-bezier(0.2, 0.7, 0.2, 1);
  }
  /* Hovered, the sketch's covers lift one after another. */
  .style:hover .mini span {
    transform: translateY(-2px);
    transition-delay: calc(var(--i) * 30ms);
  }
  .mini.wide span {
    aspect-ratio: 460 / 215;
  }
  .mini.tall span {
    aspect-ratio: 600 / 900;
  }

  .small .style {
    width: 124px;
    gap: 6px;
    padding: 9px 8px 8px;
  }
  .small .mini {
    max-width: 88px;
    height: 24px;
    gap: 3px;
  }
  .small .style-name {
    font-size: var(--text-sm);
  }
  .small .tick {
    top: 5px;
    right: 5px;
    width: 15px;
    height: 15px;
  }
</style>
