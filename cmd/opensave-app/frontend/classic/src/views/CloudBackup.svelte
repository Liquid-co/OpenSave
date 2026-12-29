<script>
  import { writable } from 'svelte/store';
  import { onMount } from 'svelte';
  import { toast, settings, askConfirm } from '../lib/stores.js';
  import { fmtSize } from '../lib/format.js';
  import { api, native } from '../lib/api.js';
  import { connectedProviderOf, isOAuth } from '../lib/cloudproviders.js';
  import { t } from '../lib/i18n.js';
  import ProviderPicker from './cloud/ProviderPicker.svelte';
  import ProviderFields from './cloud/ProviderFields.svelte';
  import OAuthConnect from './cloud/OAuthConnect.svelte';
  import OwnOAuthApp from './cloud/OwnOAuthApp.svelte';
  import CloudBrowser from './cloud/CloudBrowser.svelte';
  import ExportDialog from './cloud/ExportDialog.svelte';
  import ImportDialog from './cloud/ImportDialog.svelte';
  import Skeleton from '../components/ui/Skeleton.svelte';
  import Cloud from 'lucide-svelte/icons/cloud';

  let config = null;
  // The provider and its details as last saved, to tell whether the ones on
  // screen still need saving.
  let savedConfig = null;
  // Kept in the general settings rather than the cloud config, but it is a
  // cloud behaviour and is set here with the rest.
  let autoPull = false;
  // How many automatic snapshots of a game stay in the cloud: a number, 0 for
  // as many as each game keeps here, -1 for all of them. Also in the general
  // settings (store.Settings.CloudKeep). As shown, and as saved.
  let keep = 0;
  let kept = 0;
  // Shared by everything on the page that talks to the provider, so one
  // change is in flight at a time.
  const busy = writable(false);

  // The provider the stored OAuth tokens belong to (server truth at load
  // time) — independent of which card is currently selected, so the
  // connected card keeps saying "connected" while you browse the others.
  let connected = null;

  onMount(() => load());

  /** Reads the settings. `keepProvider` keeps that card selected rather than
   *  the one last saved, for a change made to a card not yet saved. */
  async function load(keepProvider) {
    try {
      const s = await api.get('/api/settings');
      const next = s.cloudSync ?? {
        enabled: false, provider: 'local', url: '', username: '', password: '', headers: '{}', folderId: ''
      };
      connected = connectedProviderOf(next);
      savedConfig = structuredClone(next);
      if (keepProvider) next.provider = keepProvider;
      config = next;
      autoPull = !!s.cloudAutoPull;
      keep = kept = s.cloudKeep ?? 0;
    } catch (e) {
      toast(e.message, 'error');
    }
  }

  // The provider and its details are saved with a button: a provider half
  // filled in is not one to start sending backups to. The switches below
  // save themselves.
  const sansSwitch = (c) => c && { ...c, enabled: undefined };
  $: providerDirty = !!config && !!savedConfig && JSON.stringify(sansSwitch(config)) !== JSON.stringify(sansSwitch(savedConfig));

  async function save() {
    busy.set(true);
    try {
      settings.set(await api.post('/api/settings', { cloudSync: config }));
      savedConfig = structuredClone(config);
      toast($t('cloud.backup.savedToast'), 'success');
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      busy.set(false);
    }
  }

  // Each switch sends only itself, one at a time and in order, and goes back
  // if the daemon refuses it.
  let switches = Promise.resolve();
  let switchState = null; // null | 'saving' | 'saved'
  function saveSwitch(patch, undo) {
    switchState = 'saving';
    switches = switches.then(async () => {
      try {
        settings.set(await api.post('/api/settings', patch));
        switchState = 'saved';
      } catch (e) {
        undo();
        switchState = null;
        toast($t('cloud.backup.saveFailedToast', { message: e.message }), 'error');
      }
    });
  }
  function setBackupAll(on) {
    config.enabled = on;
    savedConfig = { ...savedConfig, enabled: on };
    saveSwitch({ cloudSync: { enabled: on } }, () => {
      config.enabled = !on;
      savedConfig = { ...savedConfig, enabled: !on };
    });
  }
  function setAutoPull(on) {
    autoPull = on;
    saveSwitch({ cloudAutoPull: on }, () => (autoPull = !on));
  }

  $: keepChoices = [
    { value: 0, label: $t('cloud.backup.keepSame') },
    { value: 1, label: $t('cloud.backup.keepNewest') },
    ...[...new Set([3, 5, 10, 20, ...(keep > 1 ? [keep] : [])])].sort((a, b) => a - b).map((n) => ({ value: n, label: $t('cloud.backup.keepN', { n }) })),
    { value: -1, label: $t('cloud.backup.keepAll') }
  ];
  // Keeping fewer deletes the ones past it, so how many that is comes first.
  // The list shows what was chosen meanwhile, and goes back if it isn't to be.
  // Finding out takes a slow cloud a while: a choice made meanwhile replaces it.
  let keepTurn = 0;
  async function setKeep(value) {
    const turn = ++keepTurn;
    keep = value;
    try {
      const { copies, bytes } = await api.get(`/api/cloud/tidy-plan?keep=${value}`);
      if (turn !== keepTurn) return;
      const go =
        !copies ||
        (await askConfirm($t('cloud.backup.keepBody', { size: fmtSize(bytes) }), {
          title: $t('cloud.backup.keepTitle', { n: copies }),
          confirmText: $t('cloud.backup.keepConfirm', { n: copies }),
          danger: true
        }));
      if (!go) return;
      settings.set(await api.post('/api/settings', { cloudKeep: value }));
      kept = value;
      switchState = 'saved';
    } catch (e) {
      toast($t('cloud.backup.saveFailedToast', { message: e.message }), 'error');
    } finally {
      if (turn === keepTurn) keep = kept;
    }
  }

  let browserOpen = false;
  let exportOpen = false;
  let importSource = '';

  async function pickImportFile() {
    const src = await native.selectBackupFile($t('cloud.backup.selectImportFile'));
    if (src) importSource = src;
  }
</script>

<div class="head">
  <h2 class="page-title">{$t('home.cloudBackup')}</h2>
</div>

{#if !config}
  <Skeleton kind="cards" count={2} />
{:else}
  <div class="card">
    <ProviderPicker bind:config {connected} />
    <ProviderFields bind:config />
    <OAuthConnect {config} {connected} {busy} reload={() => load()} />
    {#if isOAuth(config.provider)}
      <!-- Rebuilt per provider, so one provider's credentials never show
           under another's name. -->
      {#key config.provider}
        <OwnOAuthApp {config} {connected} {busy} reload={load} />
      {/key}
    {/if}

    {#if config.provider === 'google_drive'}
      <div class="field folder-id">
        <label for="cb-driveid">{$t('cloud.backup.driveFolderIdLabel')}</label>
        <input id="cb-driveid" bind:value={config.folderId} placeholder={$t('cloud.backup.driveFolderIdPlaceholder')} />
        <span class="hint">
          {$t('cloud.backup.driveFolderIdHint')}
        </span>
      </div>
    {/if}

    {#if providerDirty}
      <div class="actions">
        <span class="unsaved">{$t('cloud.backup.notSavedYet')}</span>
        <button class="btn primary" disabled={$busy} on:click={save}>{$t('cloud.backup.saveProvider')}</button>
      </div>
    {/if}

    <!-- Moved here from Settings → Sync, which the note on this card used to
         send people to: what the cloud does on its own belongs beside where
         it goes. These save as they are switched. -->
    <div class="auto">
      <h4>
        {$t('cloud.backup.automatically')}
        <span class="switch-state" aria-live="polite">
          {#if switchState === 'saving'}{$t('settings.saveState.saving')}{:else if switchState === 'saved'}{$t('settings.saveState.saved')}{/if}
        </span>
      </h4>
      <label class="check">
        <input type="checkbox" checked={config.enabled} on:change={(e) => setBackupAll(e.currentTarget.checked)} />
        {$t('cloud.backup.autoBackup')}
      </label>
      <p class="hint">
        {$t('cloud.backup.autoBackupHint')}
      </p>
      <label class="check">
        <input type="checkbox" checked={autoPull} on:change={(e) => setAutoPull(e.currentTarget.checked)} />
        {$t('cloud.backup.autoPull')}
      </label>
      <p class="hint">
        {$t('cloud.backup.autoPullHint')}
      </p>
      {#if savedConfig?.provider !== 'webhook'}
        <div class="field keep">
          <label for="cb-keep">{$t('cloud.backup.keep')}</label>
          <select id="cb-keep" value={keep} disabled={!config.enabled} on:change={(e) => setKeep(Number(e.currentTarget.value))}>
            {#each keepChoices as c (c.value)}<option value={c.value}>{c.label}</option>{/each}
          </select>
          <span class="hint">{$t('cloud.backup.keepHint')}</span>
        </div>
      {/if}
    </div>

  </div>

  <h3 class="section">{$t('cloud.backup.snapshotsSection')}</h3>
  <div class="card entry">
    <div>
      <h3>{$t('cloud.backup.browseTitle')}</h3>
      <p class="quiet">
        {$t('cloud.backup.browseDesc')}
      </p>
    </div>
    <button class="btn primary" on:click={() => (browserOpen = true)}><Cloud size={16} />{$t('cloud.backup.browseBtn')}</button>
  </div>

  <h3 class="section">{$t('cloud.backup.fileSection')}</h3>
  <div class="card entry">
    <div>
      <h3>{$t('cloud.backup.exportImportTitle')}</h3>
      <p class="quiet">
        {$t('cloud.backup.exportImportDesc')}
      </p>
    </div>
    <div class="entry-actions">
      <button class="btn" disabled={$busy} on:click={pickImportFile}>{$t('cloud.backup.importSscb')}</button>
      <button class="btn primary" disabled={$busy} on:click={() => (exportOpen = true)}>{$t('cloud.backup.exportSaves')}</button>
    </div>
  </div>
{/if}

{#if exportOpen}
  <ExportDialog on:close={() => (exportOpen = false)} />
{/if}

{#if importSource}
  <ImportDialog source={importSource} on:close={() => (importSource = '')} />
{/if}

{#if browserOpen}
  <CloudBrowser {busy} onAuthLost={() => load()} on:close={() => (browserOpen = false)} />
{/if}

<style>
  .head {
    margin-bottom: 20px;
  }
  .quiet {
    color: var(--text-faint);
    font-size: 0.85rem;
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    align-items: center;
    gap: 12px;
    margin-top: 8px;
  }
  .folder-id {
    margin-top: 16px;
  }
  .auto {
    margin-top: 18px;
    padding-top: 16px;
    border-top: 1px solid var(--border);
  }
  .auto h4 {
    display: flex;
    align-items: baseline;
    gap: 10px;
    font-size: 0.92rem;
    font-weight: 600;
    margin-bottom: 8px;
  }
  .switch-state {
    font-size: 0.76rem;
    font-weight: 400;
    color: var(--text-faint);
  }
  .unsaved {
    font-size: 0.82rem;
    color: var(--warn);
  }
  .auto .hint {
    font-size: 0.8rem;
    color: var(--text-faint);
    margin: 2px 0 12px 27px;
    line-height: 1.5;
  }
  .auto .keep {
    margin: 16px 0 0;
  }
  .auto .keep .hint {
    margin: 0;
  }
  .section {
    margin: 22px 0 10px;
  }
  .entry {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 16px;
  }
  .entry-actions {
    display: flex;
    gap: 8px;
  }
</style>
