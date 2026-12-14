<script>
  // "Drop a folder to track it", while something is dragged over the window,
  // and the listener that takes the drop. See lib/filedrop.js.
  import { onDestroy, onMount } from 'svelte';
  import FolderPlus from 'lucide-svelte/icons/folder-plus';
  import { dragging, listenForDrops } from '../lib/filedrop.js';
  import { t } from '../lib/i18n.js';

  let stop = () => {};
  onMount(() => (stop = listenForDrops()));
  onDestroy(() => stop());

  // Only a drag carrying files, and only in the desktop app, which is where a
  // dropped folder can be read. Counted, because dragenter and dragleave fire
  // for every element the pointer crosses on the way.
  const canDrop = () => !!globalThis.runtime?.OnFileDrop;
  let depth = 0;
  const hasFiles = (e) => [...(e.dataTransfer?.types ?? [])].includes('Files');
  function enter(e) {
    if (!canDrop() || !hasFiles(e)) return;
    depth++;
    dragging.set(true);
  }
  function leave(e) {
    if (!canDrop() || !hasFiles(e)) return;
    depth = Math.max(0, depth - 1);
    if (depth === 0) dragging.set(false);
  }
  function over(e) {
    if (canDrop() && hasFiles(e)) e.preventDefault();
  }
  function dropped() {
    depth = 0;
    dragging.set(false);
  }
</script>

<svelte:window on:dragenter={enter} on:dragleave={leave} on:dragover={over} on:drop={dropped} />

{#if $dragging}
  <!-- The whole window takes the drop, so the frame goes round all of it;
       the card in the middle says what a drop does. -->
  <div class="drop">
    <div class="frame"></div>
    <div class="box">
      <span class="tile"><FolderPlus size={28} strokeWidth={1.8} /></span>
      <strong>{$t('drop.title')}</strong>
      <span class="hint">{$t('drop.hint')}</span>
    </div>
  </div>
{/if}

<style>
  .drop {
    position: fixed;
    inset: 0;
    z-index: 300;
    display: grid;
    place-items: center;
    background: var(--overlay);
    pointer-events: none;
  }
  .frame {
    position: absolute;
    inset: 12px;
    border: 2px dashed rgba(var(--accent-rgb), 0.7);
    border-radius: calc(18px * var(--round, 1));
  }
  .box {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 6px;
    padding: 28px 40px 26px;
    border: 1px solid var(--border-strong);
    border-radius: calc(18px * var(--round, 1));
    background: var(--bg-raised);
    box-shadow: var(--shadow);
    text-align: center;
    animation: arrive 0.2s cubic-bezier(0.2, 0.7, 0.2, 1);
  }
  .tile {
    width: 56px;
    height: 56px;
    margin-bottom: 8px;
    display: grid;
    place-items: center;
    border-radius: calc(16px * var(--round, 1));
    background: var(--accent-soft);
    color: var(--accent-text);
    /* Bobs as if about to be let go of. */
    animation: bob 1.6s ease-in-out infinite;
  }
  @keyframes bob {
    50% {
      transform: translateY(-4px);
    }
  }
  strong {
    color: var(--text);
    font-size: var(--text-lg);
  }
  .hint {
    color: var(--text-dim);
    font-size: var(--text-md);
  }
</style>
