<script>
  // The bar along the bottom of the Steam Deck layout: what each button does
  // where you are now (lib/decklayout.js deckHints).
  import { deckHints } from '../../lib/decklayout.js';
  import { t } from '../../lib/i18n.js';
  export let view = 'home';
  export let layer = '';
  export let textField = false;
  $: hints = deckHints(view, layer, { textField });
</script>

<footer class="deck-hints" aria-label={$t('deck.buttons')}>
  {#each hints as [key, label]}
    <span class="hint"><span class="glyph" aria-hidden="true">{key}</span>{$t(label)}</span>
  {/each}
</footer>

<style>
  .deck-hints {
    position: relative;
    /* Above dialogs and Needs you: what the buttons do matters most there. */
    z-index: 95;
    flex: none;
    height: 52px;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 28px;
    padding: 0 28px;
    background: var(--bg);
    border-top: 1px solid var(--border);
  }
  .hint {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: var(--text-base);
    color: var(--text-dim);
  }
  .glyph {
    display: inline-grid;
    place-items: center;
    min-width: 30px;
    height: 28px;
    padding: 0 7px;
    border-radius: calc(14px * var(--round, 1));
    background: var(--btn-bg-hover);
    color: var(--text);
    font-size: var(--text-sm);
    font-weight: 700;
  }
</style>
