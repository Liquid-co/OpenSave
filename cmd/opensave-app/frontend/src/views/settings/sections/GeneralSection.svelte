<script>
  // General: this device — its name, kind and id — and OpenSave itself: its
  // language, starting with the computer, going on in the tray once closed,
  // betas and the setup guide.
  import Select from '../../../components/ui/Select.svelte';
  import SettingGroup from '../../../components/ui/SettingGroup.svelte';
  import SettingRow from '../../../components/ui/SettingRow.svelte';
  import Switch from '../../../components/ui/Switch.svelte';
  import Copy from 'lucide-svelte/icons/copy';
  import Check from 'lucide-svelte/icons/check';
  import { locale, LOCALES, t, SYSTEM_LOCALE } from '../../../lib/i18n.js';
  import { HAS_TRAY } from '../../../lib/settingsmenu.js';
  import { showSetupAgain } from '../../../lib/setup.js';
  import { navigate } from '../../../lib/stores.js';

  export let draft;
  export let unsaved = [];
  export let save = () => {};
  export let appVersion = '';

  // On a beta, newer betas are offered either way — there would be no way
  // forward otherwise — so what the switch changes is where you end up.
  $: betas = draft.updateChannel === 'beta';
  $: betaHint = !appVersion.includes('-') ? $t('settings.general.betasStable') : $t(betas ? 'settings.general.betasOn' : 'settings.general.betasOff', { version: appVersion });

  let copied = false;
  async function copyId() {
    try {
      await navigator.clipboard?.writeText(draft.nodeId ?? '');
      copied = true;
      setTimeout(() => (copied = false), 1600);
    } catch {}
  }
</script>

<SettingGroup title={$t('settings.general.thisDevice')}>
  <SettingRow id="deviceName" label={$t('settings.general.deviceName')} hint={$t('settings.general.deviceNameHint')} control="s-name">
    <input id="s-name" class:invalid={unsaved.includes('deviceName')} bind:value={draft.deviceName} />
  </SettingRow>
  <SettingRow id="deviceType" label={$t('settings.general.deviceType')} hint={$t('settings.general.typeHint')} control="s-type">
    <Select
      id="s-type"
      bind:value={draft.deviceType}
      options={['desktop', 'deck', 'handheld', 'mobile'].map((v) => ({ value: v, label: $t('settings.general.type.' + v) }))}
    />
  </SettingRow>
  <SettingRow id="deviceId" label={$t('settings.general.deviceId')} hint={$t('settings.general.deviceIdHint')}>
    <code class="id" title={draft.nodeId}>{draft.nodeId ?? ''}</code>
    <button class="icon-btn" title={$t('common.copy')} aria-label={$t('common.copy')} on:click={copyId}
      >{#if copied}<Check size={15} />{:else}<Copy size={15} />{/if}</button
    >
  </SettingRow>
</SettingGroup>

<SettingGroup title="OpenSave">
  <SettingRow id="language" label={$t('settings.language')} control="s-lang">
    <Select
      id="s-lang"
      value={$locale}
      options={[{ value: SYSTEM_LOCALE, label: $t('settings.systemDefault') }, ...Object.entries(LOCALES).map(([value, label]) => ({ value, label }))]}
      on:change={(e) => locale.set(e.detail)}
    />
  </SettingRow>
  <SettingRow id="startOnBoot" label={$t('settings.general.startOnBoot')} hint={$t('settings.general.startOnBootHint')}>
    <Switch
      checked={draft.startOnBoot}
      label={$t('settings.general.startOnBoot')}
      on:change={(e) => {
        draft.startOnBoot = e.detail;
        save();
      }}
    />
  </SettingRow>
  {#if HAS_TRAY}
    <SettingRow id="closeToTray" label={$t('settings.general.closeToTray')} hint={$t('settings.general.closeToTrayHint')}>
      <Switch
        checked={draft.closeToTray}
        label={$t('settings.general.closeToTray')}
        on:change={(e) => {
          draft.closeToTray = e.detail;
          save();
        }}
      />
    </SettingRow>
  {/if}
  <SettingRow id="betas" label={$t('settings.general.offerBetas')} hint={betaHint}>
    <Switch
      checked={betas}
      label={$t('settings.general.offerBetas')}
      on:change={(e) => {
        draft.updateChannel = e.detail ? 'beta' : 'stable';
        save();
      }}
    />
  </SettingRow>
  <SettingRow id="setupGuide" label={$t('settings.general.setupGuide')} hint={$t('settings.general.setupGuideHint')}>
    <button
      class="btn small"
      on:click={() => {
        showSetupAgain();
        navigate('home');
      }}>{$t('settings.general.showSetupAgain')}</button
    >
  </SettingRow>
</SettingGroup>

<style>
  .invalid {
    border-color: var(--danger);
  }
  .id {
    max-width: 220px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--text-sm);
    color: var(--text-dim);
  }
  @container app (max-width: 820px) {
    .id {
      max-width: 150px;
    }
  }
  .icon-btn {
    width: 30px;
    height: 30px;
    display: grid;
    place-items: center;
    border: 1px solid var(--border);
    border-radius: calc(8px * var(--round, 1));
    background: var(--bg);
    color: var(--text-dim);
    cursor: pointer;
  }
  .icon-btn:hover {
    color: var(--text);
    border-color: var(--border-strong);
  }
</style>
