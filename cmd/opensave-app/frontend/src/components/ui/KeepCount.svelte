<script>
  // How many snapshots to keep: the usual numbers, all of them, or another
  // number, typed in the list's place. A list rather than a number box, so
  // what 0 means needs no explaining and a controller can use it.
  import { createEventDispatcher, tick } from 'svelte';
  import Select from './Select.svelte';
  import { t } from '../../lib/i18n.js';

  export let value = 0;
  export let id = undefined;
  export let label = undefined;
  export let disabled = false;
  export let width = undefined;
  export let usual = [5, 10, 20, 50, 100];
  /** The value that keeps them all. */
  export let all = 0;
  /** Choices of the caller's own, listed first: [{value, label}]. */
  export let first = [];

  const dispatch = createEventDispatcher();
  const OTHER = 'other';
  const MOST = 9999;

  $: numbers = [...new Set(value > 0 ? [...usual, Number(value)] : usual)].filter((n) => !first.some((o) => o.value === n)).sort((a, b) => a - b);
  $: options = [
    ...first,
    ...numbers.map((n) => ({ value: n, label: $t('settings.keep.n', { n }) })),
    { value: all, label: $t('settings.keep.all') },
    { value: OTHER, label: $t('settings.keep.other') }
  ];

  function put(n) {
    value = n;
    dispatch('change', n);
  }
  let typing = false;
  let field;
  async function chosen(e) {
    if (e.detail !== OTHER) return put(e.detail);
    typing = true;
    await tick();
    field.value = value > 0 ? value : '';
    field.focus();
    field.select();
  }
  // On the field's own change event, which goes on up to whatever saves the
  // form: the value is set before it gets there.
  function typed() {
    const n = Math.round(Number(field.value));
    if (field.value.trim() !== '' && Number.isFinite(n) && n >= (all === 0 ? 0 : 1)) put(Math.min(n, MOST));
  }
  async function keys(e) {
    if (e.key !== 'Enter' && e.key !== 'Escape') return;
    // Kept from going on to the list this puts back, where Enter would open
    // it, and from the dialog around it, which Escape would close.
    e.preventDefault();
    e.stopPropagation();
    if (e.key === 'Escape') field.value = '';
    field.blur();
    typing = false;
    await tick();
    if (id) document.getElementById(id)?.focus();
  }
</script>

{#if typing}
  <input bind:this={field} {id} type="number" min={all === 0 ? 0 : 1} max={MOST} class="other" style:width aria-label={label} on:change={typed} on:blur={() => (typing = false)} on:keydown={keys} />
{:else}
  <Select {id} {label} {value} {options} {disabled} {width} on:change={chosen} />
{/if}

<style>
  .other {
    width: 220px;
    height: 36px;
  }
  @container app (max-width: 820px) {
    .other {
      width: 180px;
    }
  }
</style>
