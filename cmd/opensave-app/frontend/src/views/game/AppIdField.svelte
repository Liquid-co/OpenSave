<script>
  // The Steam App ID box, which says what Steam calls the number as it is
  // typed — so "did I get the number right?" is answered before Save rather
  // than by whether a cover eventually appears. A cover that does not appear
  // says nothing about why: a typo, a game Steam has no art for, and a
  // network that blocks Steam all look identical from the outside, which is
  // how "I added the app ID but it doesn't do anything" gets asked.
  import { onDestroy } from 'svelte';
  import { api } from '../../lib/api.js';
  import { t } from '../../lib/i18n.js';
  import SettingRow from '../../components/ui/SettingRow.svelte';
  import CircleCheck from 'lucide-svelte/icons/circle-check';

  export let value = '';
  /** Set by the form when Save refuses the value. */
  export let error = '';

  // Three states, kept apart because each wants different advice.
  let check = null; // null | { state: 'checking'|'found'|'unknown'|'unreachable', name? }
  let timer = null;
  let checkedFor = '';
  onDestroy(() => clearTimeout(timer));

  $: schedule(value ?? '');
  $: problem = error ? '' : check?.state === 'unknown' || check?.state === 'unreachable' ? check.state : '';

  function schedule(raw) {
    const id = String(raw).trim();
    clearTimeout(timer);
    if (id === '' || !/^\d+$/.test(id)) {
      check = null;
      checkedFor = '';
      return;
    }
    if (id === checkedFor) return;
    // Debounced: a lookup per keystroke would hit Steam for every partial
    // number on the way to the real one.
    timer = setTimeout(() => lookup(id), 500);
  }

  async function lookup(id) {
    check = { state: 'checking' };
    try {
      const res = await api.get(`/api/steam/app?appId=${encodeURIComponent(id)}`);
      // The field may have moved on while Steam was answering.
      if (String(value ?? '').trim() !== id) return;
      checkedFor = id;
      check = res?.found
        ? { state: 'found', name: res.name }
        : { state: res?.reason === 'unreachable' ? 'unreachable' : 'unknown' };
    } catch {
      if (String(value ?? '').trim() !== id) return;
      checkedFor = id;
      check = { state: 'unreachable' };
    }
  }
</script>

<SettingRow label={$t('game.appId.label')} hint={$t('game.appId.hint')} control="c-appid">
  <!-- What Steam calls the number, beside it: the answer sits where the
       question was typed. -->
  <span id="c-appid-check" class="verdict" aria-live="polite">
    {#if check?.state === 'checking'}
      <span class="chip quiet">{$t('game.appId.checking')}</span>
    {:else if check?.state === 'found'}
      <span class="chip ok" title={check.name}><CircleCheck size={14} /><span>{check.name}</span></span>
    {/if}
  </span>
  <input id="c-appid" class:invalid={!!error} inputmode="numeric" placeholder={$t('game.appId.placeholder')} bind:value aria-describedby="c-appid-check" />
  <svelte:fragment slot="below">
    {#if error}<p class="note bad" role="alert">{error}</p>{:else if problem}<p class="note">{$t('game.appId.' + problem)}</p>{/if}
  </svelte:fragment>
</SettingRow>

<style>
  input {
    font-variant-numeric: tabular-nums;
  }
  .invalid {
    border-color: var(--danger);
  }
  .verdict {
    min-width: 0;
    display: flex;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    padding: 4px 11px;
    border-radius: 999px;
    font-size: var(--text-sm);
    font-weight: 600;
    white-space: nowrap;
  }
  .chip :global(svg) {
    flex: none;
  }
  .chip.ok {
    background: rgba(var(--success-rgb), 0.12);
    color: var(--success);
  }
  .chip.ok span {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .chip.quiet {
    font-weight: 400;
    color: var(--text-faint);
  }
  .note {
    padding-bottom: 4px;
    text-align: right;
    font-size: var(--text-md);
    color: var(--warn);
  }
  .note.bad {
    color: var(--danger-text);
  }
</style>
