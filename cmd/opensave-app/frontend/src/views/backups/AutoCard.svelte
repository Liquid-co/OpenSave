<script>
  // What the cloud does by itself. The first switch is the whole of cloud
  // backup: off, nothing goes up and the copies already there are not read
  // (cloud.Service.config refuses everything while it is off), so it says so.
  // A web address takes copies but can't be read, so nothing is brought in
  // from it and no old copy deleted (listable).
  //
  // How many stay is a number, or 0 for as many as each game keeps here and -1
  // for all of them (store.Settings.CloudKeep).
  import { createEventDispatcher } from 'svelte';
  import Switch from '../../components/ui/Switch.svelte';
  import KeepCount from '../../components/ui/KeepCount.svelte';
  import Spinner from '../../components/ui/Spinner.svelte';
  import { t } from '../../lib/i18n.js';

  export let enabled = true;
  export let autoPull = false;
  export let listable = true;
  export let keep = 0;
  export let keepAsking = false; // finding out what a new number would delete
  const dispatch = createEventDispatcher();
</script>

<section class="card auto" aria-labelledby="auto-title">
  <h2 id="auto-title">{$t('cloud.backup.automatically')}</h2>
  <div class="set">
    <div class="what">
      <div class="name" id="auto-up">{$t('backups.auto.upload')}</div>
      <div class="cap">{enabled ? $t('backups.auto.uploadSub') : $t('backups.auto.uploadOff')}</div>
    </div>
    <Switch checked={enabled} label={$t('backups.auto.upload')} on:change={(e) => dispatch('enabled', e.detail)} />
  </div>
  {#if listable}
    <div class="set">
      <div class="what">
        <div class="name">{$t('backups.auto.pull')}</div>
        <div class="cap">{$t('backups.auto.pullSub')}</div>
      </div>
      <Switch checked={autoPull} disabled={!enabled} label={$t('backups.auto.pull')} on:change={(e) => dispatch('autoPull', e.detail)} />
    </div>
    <div class="set over">
      <div class="what">
        <div class="name">{$t('backups.auto.keep')}{#if keepAsking}<Spinner size={13} />{/if}</div>
        <div class="cap">{$t('backups.auto.keepSub')}</div>
      </div>
      <KeepCount
        id="backups-keep"
        label={$t('backups.auto.keep')}
        value={keep}
        width="100%"
        disabled={!enabled}
        usual={[3, 5, 10, 20]}
        all={-1}
        first={[
          { value: 0, label: $t('backups.auto.keepSame') },
          { value: 1, label: $t('backups.auto.keepNewest') }
        ]}
        on:change={(e) => dispatch('keep', e.detail)}
      />
    </div>
  {/if}
</section>

<style>
  .auto {
    padding: 0; /* each row has its own */
  }
  h2 {
    padding: 14px 16px 6px;
    font-size: var(--text-base);
    font-weight: 600;
  }
  .set {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 12px 16px;
    border-top: 1px solid var(--border);
  }
  .set:first-of-type {
    border-top: 0;
  }
  .what {
    flex: 1;
    min-width: 0;
  }
  .name {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: var(--text-md);
    font-weight: 600;
  }
  .cap {
    font-size: var(--text-sm);
    color: var(--text-faint);
  }
  /* A list needs the card's whole width, so it goes under its words. */
  .over {
    flex-direction: column;
    align-items: stretch;
    gap: 9px;
    padding-bottom: 16px;
  }
</style>
