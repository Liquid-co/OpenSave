<script>
  // Snapshots and storage: the space they take, whether they can be put
  // back, where they are kept, and how many and how long.
  import Select from '../../../components/ui/Select.svelte';
  import KeepCount from '../../../components/ui/KeepCount.svelte';
  import SettingGroup from '../../../components/ui/SettingGroup.svelte';
  import SettingRow from '../../../components/ui/SettingRow.svelte';
  import FolderBrowser from '../../../components/FolderBrowser.svelte';
  import StorageUsage from '../StorageUsage.svelte';
  import SnapshotChecks from '../SnapshotChecks.svelte';
  import { api, native } from '../../../lib/api.js';
  import { toast, askConfirm, gameList } from '../../../lib/stores.js';
  import { collapse } from '../../../lib/motion.js';
  import { t } from '../../../lib/i18n.js';

  export let draft;
  export let unsaved = [];
  export let save = () => {};
  /** Saves now and says how that went (lib/autosave.js). */
  export let flush = async () => ({});

  // Where a folder is chosen: the system's picker in the app, the folder
  // navigator in the browser build.
  const FOLDERS = [
    { key: 'backupsDir', id: 'snapshotsFolder', label: 'settings.storage.snapshotsFolder', hint: 'settings.storage.snapshotsFolderHint', dialog: 'settings.storage.pickDialog', placeholder: '' },
    { key: 'syncBackupsDir', id: 'safetyFolder', label: 'settings.storage.safetyFolder', hint: 'settings.storage.safetyFolderHint', dialog: 'settings.storage.pickSyncDialog', placeholder: 'settings.storage.safetyFolderPlaceholder' }
  ];
  let browsing = null; // 'backupsDir' | 'syncBackupsDir' | null
  async function pick(key, title) {
    if (!native.isWails()) {
      browsing = browsing === key ? null : key;
      return;
    }
    const dir = await native.selectDirectory(title);
    if (dir) {
      draft[key] = dir;
      save();
    }
  }
  function picked(key, dir) {
    draft[key] = dir;
    browsing = null;
    save();
  }

  // ── By age ──
  // Two settings underneath, on or off and how many days; one choice here.
  const DAYS = [7, 14, 30, 60, 90, 180];
  $: age = draft.autoDeleteBackups ? draft.autoDeleteDays : 0;
  $: ages = [...new Set(age > 0 ? [...DAYS, age] : DAYS)].sort((a, b) => a - b);
  // Turned on, or made shorter, it deletes at once: said before it does.
  async function setAge(e) {
    const days = e.detail;
    const was = draft.autoDeleteBackups ? draft.autoDeleteDays : 0;
    if (days > 0 && (was === 0 || days < was)) {
      const ok = await askConfirm($t('settings.storage.ageConfirmBody', { n: days }), {
        title: $t('settings.storage.ageConfirmTitle', { n: days }),
        confirmText: $t('settings.storage.ageConfirmAction'),
        danger: true
      });
      if (!ok) {
        age = was;
        return;
      }
    }
    draft.autoDeleteBackups = days > 0;
    if (days > 0) draft.autoDeleteDays = days;
    save();
  }

  // ── The two limits, for every game ──
  let applying = false;
  let usage;
  async function applyLimits() {
    const ok = await askConfirm($t('settings.storage.applyConfirmBody'), {
      title: $t('settings.storage.applyConfirmTitle', { n: $gameList.length }),
      confirmText: $t('settings.storage.applyAction'),
      danger: true
    });
    if (!ok) return;
    applying = true;
    try {
      // The limit is saved first, so the clean-up uses it.
      const state = await flush();
      if (state?.error) throw new Error($t('settings.cleanUp.saveFailed', { error: state.error }));
      const res = await api.post('/api/snapshots/prune', { applyDefaultToAll: true });
      const mb = (res.freedBytes / 1048576).toFixed(1);
      toast(res.removed > 0 ? $t('settings.cleanUp.removed', { n: res.removed, mb }) : $t('settings.cleanUp.none'), 'success');
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      applying = false;
      usage?.load();
    }
  }
</script>

<SettingGroup title={$t('settings.storage.spaceUsed')}>
  <StorageUsage bind:this={usage} />
</SettingGroup>

<SettingGroup title={$t('settings.storage.checks')}>
  <SnapshotChecks />
</SettingGroup>

<SettingGroup title={$t('settings.storage.keep')} hint={$t('settings.storage.keepHint')}>
  <SettingRow id="maxAuto" label={$t('settings.storage.maxAuto')} hint={$t('settings.storage.maxAutoHint')} control="s-max-snaps">
    <KeepCount id="s-max-snaps" bind:value={draft.defaultMaxSnapshots} />
  </SettingRow>
  <SettingRow id="maxManual" label={$t('settings.storage.maxManual')} hint={$t('settings.storage.maxManualHint')} control="s-max-manual-snaps">
    <KeepCount id="s-max-manual-snaps" bind:value={draft.defaultMaxManualSnapshots} />
  </SettingRow>
  <SettingRow id="applyLimits" label={$t('settings.storage.applyLimits')} hint={$t('settings.storage.applyLimitsHint')}>
    <button class="btn small" disabled={applying || $gameList.length === 0} on:click={applyLimits}>{$t(applying ? 'settings.storage.applying' : 'settings.storage.applyAction')}</button>
  </SettingRow>
  <SettingRow id="autoDelete" label={$t('settings.storage.autoDelete')} hint={$t('settings.storage.autoDeleteHint')} control="s-days">
    <Select id="s-days" bind:value={age} options={[{ value: 0, label: $t('settings.never') }, ...ages.map((n) => ({ value: n, label: $t('settings.storage.afterDays', { n }) }))]} on:change={setAge} />
  </SettingRow>
</SettingGroup>

<SettingGroup title={$t('settings.storage.folders')}>
  {#each FOLDERS as f (f.key)}
    <SettingRow id={f.id} label={$t(f.label)} hint={$t(f.hint)} control="s-{f.key}" long>
      <input id="s-{f.key}" class:invalid={unsaved.includes(f.key)} bind:value={draft[f.key]} placeholder={f.placeholder ? $t(f.placeholder) : ''} spellcheck="false" />
      <button class="btn small" class:on={browsing === f.key} on:click={() => pick(f.key, $t(f.dialog))}>{$t('settings.storage.browse')}</button>
      <svelte:fragment slot="below">
        {#if browsing === f.key}
          <div transition:collapse><FolderBrowser start={draft[f.key]} on:pick={(e) => picked(f.key, e.detail)} /></div>
        {/if}
      </svelte:fragment>
    </SettingRow>
  {/each}
</SettingGroup>

<style>
  .invalid {
    border-color: var(--danger);
  }
  .btn.on:not(.primary) {
    border-color: var(--accent);
    color: var(--accent-text);
  }
</style>
