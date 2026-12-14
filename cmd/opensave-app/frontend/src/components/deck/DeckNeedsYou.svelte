<script>
  // What needs you, on the Steam Deck (DeckNotifyV3): the Menu button opens
  // it over the page, each item its own row with one thing to do, and A does
  // it. Nothing here pops up by itself: a new item shows for a moment as one
  // line at the top (the toasts), then waits here.
  import { onDestroy, onMount, tick } from 'svelte';
  import { games, conflicts, locationConflicts, pairingRequests, cloudOffers, newGames, navigate } from '../../lib/stores.js';
  import { waitingOnYou, waitingText } from '../../lib/notifications.js';
  import { needsYouOpen } from '../../lib/decklayout.js';
  import { giveFocusBack } from '../../lib/focusback.js';
  import { holdsDialog } from '../../lib/dialogs.js';
  import { dialogOut } from '../../lib/motion.js';
  import { backdropClose } from '../../lib/backdrop.js';
  import { gameCover } from '../../lib/api.js';
  import { t } from '../../lib/i18n.js';
  import CoverImage from '../CoverImage.svelte';
  import DefaultCover from '../ui/DefaultCover.svelte';
  import TriangleAlert from 'lucide-svelte/icons/triangle-alert';
  import Info from 'lucide-svelte/icons/info';

  $: input = { games: $games, conflicts: $conflicts, locationConflicts: $locationConflicts, pairingRequests: $pairingRequests, cloudOffers: $cloudOffers, newGames: $newGames };
  $: items = waitingOnYou(input);
  $: words = waitingText(input, $t);
  const said = (s) => (s ? $t(s.key, s.params) : '');
  // Gone the moment there is nothing left to answer.
  $: if (!items.length) needsYouOpen.set(false);

  const close = () => needsYouOpen.set(false);
  function open(item) {
    close();
    if (item.go) navigate(item.go.view, item.go.params ?? {});
  }

  // In on the first item; out, back to where you were.
  let list;
  let before = null;
  onMount(async () => {
    before = document.activeElement;
    await tick();
    list?.querySelector('button')?.focus();
  });
  let panelEl;
  onDestroy(() => giveFocusBack(before, panelEl));
</script>

<div class="overlay" out:dialogOut|global use:backdropClose={close} on:keydown={(e) => e.key === 'Escape' && close()} role="presentation">
  <section class="panel" bind:this={panelEl} role="dialog" aria-modal="true" aria-labelledby="deck-ny" use:holdsDialog>
    <div class="head">
      <h2 id="deck-ny">{$t('deck.needsYou')}</h2>
      <span class="count">{items.length}</span>
    </div>
    <div class="list" bind:this={list}>
      {#each items as item, i (item.id)}
        {@const game = item.gameId ? $games[item.gameId] : null}
        <button class="item" on:click={() => open(item)}>
          <span class="cover" aria-hidden="true">
            {#if game}<DefaultCover name={game.name} /><CoverImage src={gameCover(game, true)} alt="" />{/if}
          </span>
          <span class="text">
            <span class="title">
              {#if item.tone === 'warn'}<TriangleAlert size={18} />{:else}<Info size={18} />{/if}
              {said(words[i]?.title) || item.title}
            </span>
            <span class="detail">{said(words[i]?.detail) || item.detail}</span>
          </span>
          <span class="act"><span class="glyph" aria-hidden="true">A</span>{$t(/^(conflict|location|emptied):/.test(item.id) ? 'deck.hint.choose' : 'deck.hint.open')}</span>
        </button>
      {/each}
    </div>
    <p class="foot">{$t('deck.needsYouFoot')}</p>
  </section>
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 85;
    display: flex;
    justify-content: center;
    align-items: flex-start;
    padding: 44px 32px 64px;
    background: var(--overlay);
  }
  .panel {
    width: min(820px, 100%);
    max-height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-raised);
    border: 1px solid var(--border-strong);
    border-radius: calc(16px * var(--round, 1));
    box-shadow: var(--shadow);
    overflow: hidden;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 20px 22px 14px;
  }
  h2 {
    font-size: var(--text-xl);
    font-weight: 700;
  }
  .count {
    display: inline-grid;
    place-items: center;
    min-width: 30px;
    height: 26px;
    padding: 0 8px;
    border-radius: calc(13px * var(--round, 1));
    background: rgba(var(--warn-rgb), 0.16);
    color: var(--warn);
    font-size: var(--text-md);
    font-weight: 700;
  }
  .list {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 0 22px;
    overflow-y: auto;
  }
  .item {
    display: flex;
    align-items: center;
    gap: 16px;
    min-height: 84px;
    padding: 12px 18px;
    border-radius: calc(12px * var(--round, 1));
    border: 1px solid var(--border);
    background: var(--bg-hover);
    color: var(--text);
    font: inherit;
    text-align: left;
    cursor: pointer;
  }
  .item:focus-visible {
    outline: 3px solid var(--accent);
    outline-offset: 3px;
  }
  .cover {
    position: relative;
    width: 40px;
    height: 56px;
    flex: none;
    overflow: hidden;
    border-radius: calc(5px * var(--round, 1));
    background: var(--bg-active);
  }
  .cover :global(img) {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .title {
    display: flex;
    align-items: center;
    gap: 8px;
    font-weight: 600;
    font-size: var(--text-lg);
  }
  .title :global(svg) {
    flex: none;
    color: var(--warn);
  }
  .detail {
    font-size: var(--text-base);
    color: var(--text-dim);
  }
  .act {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    height: 40px;
    padding: 0 14px;
    border-radius: calc(9px * var(--round, 1));
    border: 1px solid var(--border-strong);
    background: var(--bg-active);
    font-size: var(--text-base);
    font-weight: 600;
    white-space: nowrap;
  }
  .glyph {
    display: inline-grid;
    place-items: center;
    min-width: 24px;
    height: 24px;
    border-radius: calc(12px * var(--round, 1));
    background: var(--btn-bg-hover);
    font-size: var(--text-sm);
    font-weight: 700;
  }
  .foot {
    padding: 14px 22px 18px;
    font-size: var(--text-md);
    color: var(--text-faint);
  }
</style>
