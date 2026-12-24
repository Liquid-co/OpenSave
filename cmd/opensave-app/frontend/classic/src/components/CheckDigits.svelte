<script>
  // The four-digit pairing check, one digit a tile (lib/pairing.js).
  import { checkDigits } from '../lib/pairing.js';
  import { t } from '../lib/i18n.js';

  export let code = '';
  $: digits = checkDigits(code);
</script>

{#if digits.length}
  <span class="digits" role="img" aria-label={$t('pairing.checkAria', { code: digits.join(' ') })}>
    {#each digits as d}<span>{d}</span>{/each}
  </span>
{/if}

<style>
  .digits {
    display: inline-flex;
    gap: 4px;
    flex-shrink: 0;
  }
  .digits span {
    display: grid;
    place-items: center;
    width: 26px;
    height: 32px;
    border-radius: 7px;
    background: var(--bg);
    border: 1px solid var(--border-strong);
    color: var(--text);
    font-size: 1rem;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }
</style>
