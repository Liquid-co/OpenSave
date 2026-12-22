<script>
  // Devices: how your devices reach each other over the internet — the
  // relay this device uses, and hosting one here. Pairing and each device's
  // own settings are on the Devices page.
  import SettingGroup from '../../../components/ui/SettingGroup.svelte';
  import SettingRow from '../../../components/ui/SettingRow.svelte';
  import Switch from '../../../components/ui/Switch.svelte';
  import ArrowRight from 'lucide-svelte/icons/arrow-right';
  import { api } from '../../../lib/api.js';
  import { navigate, toast } from '../../../lib/stores.js';
  import { collapse } from '../../../lib/motion.js';
  import { t } from '../../../lib/i18n.js';

  export let draft;
  export let unsaved = [];
  export let save = () => {};

  // This device's addresses, for someone joining the relay hosted here.
  // Shown only when asked for: they identify the machine, and should not
  // be on screen just because hosting is on. Fetched each time — a public
  // address changes, and a stale one sent to a friend is worse than none.
  let info = null;
  let shown = false;
  let loading = false;
  async function toggleAddresses() {
    if (shown) {
      shown = false;
      return;
    }
    loading = true;
    try {
      info = await api.get('/api/relay/ips');
      shown = true;
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      loading = false;
    }
  }
  $: if (!draft.hostRelay && shown) shown = false;
</script>

<SettingGroup>
  <SettingRow id="pairing" label={$t('settings.devices.pairing')} hint={$t('settings.devices.pairingHint')}>
    <button class="btn small" on:click={() => navigate('devices')}>{$t('settings.devices.open')}<ArrowRight size={14} /></button>
  </SettingRow>
</SettingGroup>

<SettingGroup title={$t('settings.sync.relay')}>
  <SettingRow id="relayUrl" label={$t('settings.sync.relayUrl')} hint={$t('settings.sync.relayUrlHint')} control="s-relay-url" long>
    <input id="s-relay-url" class:invalid={unsaved.includes('relayUrl')} bind:value={draft.relayUrl} placeholder="wss://relay.opensave.org" spellcheck="false" />
  </SettingRow>
  <SettingRow id="hostRelay" label={$t('settings.sync.hostRelay')} hint={$t('settings.sync.hostRelayHint')}>
    <Switch
      checked={draft.hostRelay}
      label={$t('settings.sync.hostRelay')}
      on:change={(e) => {
        draft.hostRelay = e.detail;
        save();
      }}
    />
  </SettingRow>
  {#if draft.hostRelay}
    <div transition:collapse>
      <SettingRow id="relayPort" label={$t('settings.sync.relayPort')} hint={$t('settings.sync.relayPortHint')} control="s-relay-port">
        <button class="btn small ghost" on:click={toggleAddresses} disabled={loading}>
          {loading ? $t('settings.sync.lookingUp') : shown ? $t('settings.sync.hideAddresses') : $t('settings.sync.showAddresses')}
        </button>
        <input id="s-relay-port" type="number" class="num" class:invalid={unsaved.includes('relayPort')} bind:value={draft.relayPort} />
        <svelte:fragment slot="below">
          {#if shown && info}
            <dl class="share" transition:collapse>
              <div><dt>{$t('settings.sync.lanIps')}</dt><dd>{info.lanIps?.join(', ') || '—'}</dd></div>
              <div><dt>{$t('settings.sync.publicIp')}</dt><dd>{info.publicIp || $t('settings.sync.unavailable')}</dd></div>
              <div><dt>{$t('settings.sync.relayPort')}</dt><dd>{info.relayPort}</dd></div>
            </dl>
          {/if}
        </svelte:fragment>
      </SettingRow>
    </div>
  {/if}
</SettingGroup>

<style>
  .num {
    width: 100px;
  }
  .invalid {
    border-color: var(--danger);
  }
  .share {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 32px;
    margin: 6px 0;
  }
  .share dt {
    font-size: var(--text-sm);
    color: var(--text-dim);
  }
  .share dd {
    margin-top: 1px;
    font-variant-numeric: tabular-nums;
    user-select: text;
  }
</style>
