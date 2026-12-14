<script>
  // ── Your own OAuth app ───────────────────────────────────────────
  // The daemon has always supported a per-provider client id and secret;
  // nothing in the app set them, so the only route was a hand-written API
  // call. Two things needed it. Google's built-in credentials are a shared
  // app that can expire weekly, and OneDrive has NO built-in id at all —
  // Microsoft does not allow a shared public one — so the OneDrive card could
  // be selected but never connect, and the error said to configure it on a
  // screen that did not exist.
  //
  // OneDrive therefore shows these fields open, as its normal setup rather
  // than as a workaround; the others keep them folded away.
  import { toast, settings } from '../../lib/stores.js';
  import { api, native } from '../../lib/api.js';
  import { needsOwnApp } from '../../lib/cloudproviders.js';
  import { t } from '../../lib/i18n.js';
  import Chevron from '../../components/ui/Chevron.svelte';

  export let config;
  export let connected = null;
  export let busy;
  /** Re-reads the settings, keeping the given provider selected. */
  export let reload = async (keepProvider) => {};

  // Mounted per provider (the page rebuilds this when the card changes), so
  // one provider's credentials never show under another's name.
  const provider = config.provider;
  let ownAppID = config.customClientIds?.[provider] ?? '';
  let ownAppSecret = config.customClientSecrets?.[provider] ?? '';
  let showOwnApp = needsOwnApp(provider) && !ownAppID;
  // OneDrive, before an app is set: the fields are its setup, open, not an
  // option folded away.
  $: must = needsOwnApp(provider) && !ownAppID;

  async function save() {
    // Changing the id invalidates any tokens already held: they were issued to
    // the old app and no refresh will be accepted. Disconnecting is the honest
    // outcome — leaving them in place would show "Connected" over credentials
    // that cannot work.
    const changed = (config.customClientIds?.[provider] ?? '') !== ownAppID.trim();
    const wasConnected = connected === provider;

    busy.set(true);
    try {
      settings.set(
        await api.post('/api/settings', {
          cloudSync: {
            customClientIds: { [provider]: ownAppID.trim() },
            customClientSecrets: { [provider]: ownAppSecret.trim() }
          }
        })
      );
      if (changed && wasConnected) {
        await api.post('/api/auth/disconnect');
        toast($t('cloud.oauth.savedReconnect'), 'success');
      } else {
        toast(ownAppID.trim() ? $t('cloud.oauth.savedSignIn') : $t('cloud.oauth.cleared'), 'success');
      }
      // Reload for the fresh tokens/ids, but keep this card selected. The
      // stored provider is whatever was last saved with "Save provider" — so
      // without that, saving credentials for a provider you had only selected
      // drops you back onto the stored one, and the section you were filling
      // in disappears as though nothing happened.
      await reload(provider);
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      busy.set(false);
    }
  }
</script>

<!-- Folded like the page's other "if that doesn't work" boxes (the paste
     fallback, the Drive folder), not as an underlined link under them. -->
<div class="own-app" class:open={showOwnApp || must}>
  {#if must}
    <p class="required">
      <strong>{$t('cloud.oauth.onedriveStrong')}</strong>{$t('cloud.oauth.onedriveBody1')}<button class="linkish" on:click={() => native.openExternal('https://portal.azure.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade')}>{$t('cloud.oauth.azurePortal')}</button>{$t('cloud.oauth.onedriveBody2')}<code>http://localhost/callback</code>{$t('cloud.oauth.onedriveBody3')}
    </p>
  {:else}
    <button class="summary" aria-expanded={showOwnApp} on:click={() => (showOwnApp = !showOwnApp)}>
      <Chevron open={showOwnApp} size={14} />
      <span>{$t('cloud.oauth.toggle')}</span>
      {#if ownAppID}<span class="in-use">{$t('cloud.oauth.inUseTag')}</span>{/if}
    </button>
  {/if}

  {#if showOwnApp || must}
    <div class="body">
      {#if provider === 'google_drive'}
        <p class="quiet">
          {$t('cloud.oauth.googleBody1')}<button class="linkish" on:click={() => native.openExternal('https://console.cloud.google.com/apis/credentials')}>{$t('cloud.oauth.googleConsole')}</button>{$t('cloud.oauth.googleBody2')}<code>http://localhost/callback</code>{$t('cloud.oauth.googleBody3')}
        </p>
      {:else if provider === 'dropbox'}
        <p class="quiet">
          {$t('cloud.oauth.dropboxNote')}
        </p>
      {/if}
      <div class="field">
        <label for="cb-clientid">{$t('cloud.oauth.clientId')}</label>
        <input
          id="cb-clientid"
          bind:value={ownAppID}
          spellcheck="false"
          placeholder={provider === 'google_drive' ? $t('cloud.oauth.clientIdPlaceholderGoogle') : $t('cloud.oauth.clientIdPlaceholder')}
        />
      </div>
      <div class="field">
        <label for="cb-clientsecret">{$t('cloud.oauth.clientSecret')} <span class="quiet">{$t('cloud.oauth.clientSecretHint')}</span></label>
        <input id="cb-clientsecret" type="password" bind:value={ownAppSecret} spellcheck="false" />
      </div>
      <div class="row">
        <button class="btn primary" disabled={$busy} on:click={save}>{$t('cloud.oauth.saveCredentials')}</button>
        {#if ownAppID}
          <button
            class="btn"
            disabled={$busy}
            title={$t('cloud.oauth.builtinTitle')}
            on:click={() => { ownAppID = ''; ownAppSecret = ''; save(); }}
          >
            {$t('cloud.oauth.useBuiltin')}
          </button>
        {/if}
      </div>
      {#if connected === provider}
        <p class="quiet">
          {$t('cloud.oauth.signedInNote')}
        </p>
      {/if}
    </div>
  {/if}
</div>

<style>
  .own-app {
    border-radius: calc(12px * var(--round, 1));
    background: var(--bg-hover);
    border: 1px solid var(--border-strong);
    padding: 0 14px;
  }
  .own-app.open {
    padding-bottom: 14px;
  }
  .summary {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 12px 0;
    border: none;
    background: none;
    color: var(--text);
    font: inherit;
    font-size: var(--text-md);
    font-weight: 600;
    text-align: left;
    cursor: pointer;
  }
  .in-use {
    margin-left: auto;
    padding: 0 8px;
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent-text);
    font-size: var(--text-xs);
    line-height: 1.7;
  }
  .required {
    padding: 12px 0 0;
    font-size: var(--text-md);
    line-height: 1.5;
    color: var(--text-dim);
  }
  .required strong {
    color: var(--text);
  }
  .quiet {
    color: var(--text-faint);
    font-size: var(--text-sm);
    line-height: 1.5;
  }
  .body {
    margin-top: 4px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .required + .body {
    margin-top: 12px;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .field label {
    font-size: var(--text-md);
    font-weight: 600;
    color: var(--text-dim);
  }
  .field label .quiet {
    font-weight: 400;
  }
  .row {
    display: flex;
    gap: 8px;
  }
  .linkish {
    display: inline;
    padding: 0;
    border: none;
    background: none;
    color: var(--accent-text);
    font: inherit;
    text-decoration: underline;
    text-underline-offset: 2px;
    cursor: pointer;
  }
</style>
