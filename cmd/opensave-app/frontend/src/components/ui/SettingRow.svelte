<script>
  // One setting, as the settings menu lays them out: its name on the left,
  // a sentence under it saying what it does (`hint`; left out only where the
  // name says it all), and its control on the right, every control ending on
  // the same edge.
  //
  // The sentence has what is needed to choose. An example or the background
  // to it goes behind the small (i) beside the name (`more`), which opens
  // under the row. What is too wide for the right (cards, a list of folders)
  // goes in the `below` slot, across the row; a row with no label is only
  // that.
  //
  // `long` is for a path or an address: the names in a narrow column, the
  // box filling the rest, and the sentence under the box.
  //
  // `id` is the setting's anchor (`set-<id>`, lib/settingsmenu.js): search
  // and links bring it into view, and it is lit for a moment when they do.
  import Info from 'lucide-svelte/icons/info';
  import { collapse } from '../../lib/motion.js';
  import { t } from '../../lib/i18n.js';

  export let id = '';
  export let label = '';
  export let hint = '';
  export let more = '';
  /** The id of the control the label names, when it is one. */
  export let control = '';
  export let long = false;
  export let danger = false;

  let open = false;
</script>

<div class="srow" class:long class:danger id={id ? `set-${id}` : undefined}>
  {#if label}
    <div class="line">
      {#if $$slots.icon}<span class="icon"><slot name="icon" /></span>{/if}
      <div class="words">
        <div class="head">
          {#if control}<label class="name" for={control}>{label}</label>{:else}<span class="name">{label}</span>{/if}
          {#if more}
            <button type="button" class="about" class:open data-more aria-expanded={open} aria-label={$t('settings.moreAbout', { name: label })} title={$t('common.more')} on:click={() => (open = !open)}>
              <Info size={15} />
            </button>
          {/if}
        </div>
        {#if hint && !long}<p class="hint">{hint}</p>{/if}
      </div>
      {#if $$slots.default}<div class="ctl"><slot /></div>{/if}
    </div>
    {#if hint && long}<p class="hint under">{hint}</p>{/if}
  {/if}
  {#if more && open}<div transition:collapse><p class="more">{more}</p></div>{/if}
  <slot name="below" />
</div>

<style>
  .srow {
    padding: 11px 18px;
    border-top: 1px solid var(--border);
    transition: background 0.6s;
  }
  .srow:first-child {
    border-top: 0;
    border-top-left-radius: calc(11px * var(--round, 1));
    border-top-right-radius: calc(11px * var(--round, 1));
  }
  .srow:last-child {
    border-bottom-left-radius: calc(11px * var(--round, 1));
    border-bottom-right-radius: calc(11px * var(--round, 1));
  }
  .line {
    display: flex;
    align-items: center;
    gap: 12px 24px;
    min-height: 38px;
  }
  .icon {
    display: grid;
    flex: none;
    margin-right: -12px;
  }
  .words {
    flex: 1;
    min-width: 96px;
  }
  .name {
    font-weight: 600;
  }
  .danger .name {
    color: var(--danger-text);
  }
  .hint {
    margin-top: 1px;
    font-size: var(--text-md);
    line-height: 1.4;
    color: var(--text-dim);
    text-wrap: pretty;
  }
  .under {
    margin: 4px 0 3px;
    padding-left: 204px;
  }
  /* After the last word of the name, wherever that falls. */
  .about {
    display: inline-grid;
    place-items: center;
    vertical-align: middle;
    width: 24px;
    height: 24px;
    margin: -5px 0 -3px 4px;
    padding: 0;
    border: 0;
    border-radius: 50%;
    background: transparent;
    color: var(--text-faint);
    cursor: pointer;
    transition:
      color 0.12s,
      background 0.12s;
  }
  .about:hover,
  .about.open {
    background: var(--bg-hover);
    color: var(--text);
  }
  .more {
    max-width: 68ch;
    padding: 4px 0 6px;
    font-size: var(--text-md);
    line-height: 1.55;
    color: var(--text-dim);
  }
  .ctl {
    flex: 0 1 auto;
    min-width: 0;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
  }
  /* The boxes share one width, so they line up down the section. */
  .ctl > :global(.select),
  .ctl > :global(input:not([type='number']):not([type='file'])) {
    width: 220px;
  }
  .long .words {
    flex: 0 0 180px;
  }
  .long .ctl {
    flex: 1;
  }
  .long .ctl > :global(input:not([type='number']):not([type='file'])) {
    flex: 1;
    width: auto;
    min-width: 0;
  }
  @container app (max-width: 820px) {
    .srow {
      padding-left: 14px;
      padding-right: 14px;
    }
    .line {
      column-gap: 16px;
    }
    .icon {
      margin-right: -4px;
    }
    .ctl > :global(.select),
    .ctl > :global(input:not([type='number']):not([type='file'])) {
      width: 180px;
    }
    .long .words {
      flex-basis: 140px;
    }
    .under {
      padding-left: 156px;
    }
  }
  :global(:root[data-deck='on']) .about {
    width: 38px;
    height: 38px;
    margin: -12px 0 -10px 4px;
  }
  /* Brought here by search or a link: lit, then let go. */
  .srow:global(.found) {
    background: rgba(var(--accent-rgb), 0.1);
    transition: none;
  }
</style>
