<script>
  import { holdsDialog } from '../lib/dialogs.js';
  import { dialogOut } from '../lib/motion.js';
  import { onMount } from 'svelte';
  import { native } from '../lib/api.js';
  import { navigate } from '../lib/stores.js';
  import { backdropClose } from '../lib/backdrop.js';
  import { DISCORD_URL, GITHUB_URL } from '../lib/links.js';
  import { t } from '../lib/i18n.js';
  import logoUrl from '../assets/logo.png';
  import X from 'lucide-svelte/icons/x';
  import ExternalLink from 'lucide-svelte/icons/external-link';
  import ScrollText from 'lucide-svelte/icons/scroll-text';

  export let onClose = () => {};

  let info = null;
  onMount(async () => {
    try {
      info = await native.appInfo();
    } catch {
      info = { name: 'OpenSave', version: 'dev' };
    }
  });

  // The changelog has its own view now; showing a second, raw copy here was
  // where users met literal markdown.
  function openChangelog() {
    onClose();
    navigate('changelog');
  }

  $: buildLabel =
    info?.buildTime && info.buildTime !== '0' ? new Date(Number(info.buildTime)).toLocaleString() : '';

  function onKeydown(e) {
    if (e.key === 'Escape') onClose();
  }
</script>

<svelte:window on:keydown={onKeydown} />

<div class="backdrop" use:backdropClose={onClose} role="presentation" out:dialogOut|global>
  <div class="modal" role="dialog" aria-modal="true" use:holdsDialog aria-label={$t('about.title')}>
    <button class="btn ghost icon x" on:click={onClose} title={$t('common.close')} aria-label={$t('common.close')}><X size={18} /></button>
    <img class="logo" src={logoUrl} alt="" />
    <h2>{info?.name ?? 'OpenSave'}</h2>
    <div class="ver">
      {$t('about.version', { version: info?.version ?? '—' })}{#if buildLabel}<span class="build">{$t('about.builtAt', { time: buildLabel })}</span>{/if}
    </div>
    <p class="tagline">{info?.tagline ?? ''}</p>

    <div class="meta">
      <div><span>{$t('about.license')}</span> {info?.license ?? 'MIT'}</div>
      <div><span>{$t('about.builtWith')}</span> {info?.tech ?? 'Go + Wails'}</div>
    </div>

    <div class="links">
      <button class="btn small discord" on:click={() => native.openExternal(DISCORD_URL)}>
        <svg viewBox="0 0 24 18" width="16" height="12" fill="currentColor" aria-hidden="true">
          <path d="M20.32 1.53A19.8 19.8 0 0 0 15.43 0c-.21.38-.46.9-.63 1.31a18.3 18.3 0 0 0-5.6 0C9.03.9 8.77.38 8.56 0A19.74 19.74 0 0 0 3.67 1.53C.57 6.19-.27 10.73.15 15.21A19.9 19.9 0 0 0 6.18 18c.49-.66.92-1.37 1.29-2.11-.71-.27-1.39-.6-2.03-.98.17-.13.34-.26.5-.4a14.2 14.2 0 0 0 12.12 0c.16.14.33.27.5.4-.64.38-1.32.71-2.03.98.37.74.8 1.45 1.29 2.11a19.87 19.87 0 0 0 6.03-2.79c.5-5.19-.84-9.69-3.53-13.68ZM8.02 12.46c-1.18 0-2.15-1.08-2.15-2.4s.95-2.4 2.15-2.4c1.2 0 2.17 1.09 2.15 2.4 0 1.32-.95 2.4-2.15 2.4Zm7.96 0c-1.18 0-2.15-1.08-2.15-2.4s.95-2.4 2.15-2.4c1.2 0 2.17 1.09 2.15 2.4 0 1.32-.95 2.4-2.15 2.4Z" />
        </svg>
        {$t('about.joinDiscord')}
      </button>
      <button class="btn small" on:click={() => native.openExternal(GITHUB_URL)}>GitHub<ExternalLink size={13} /></button>
      <button class="btn small" on:click={openChangelog}><ScrollText size={14} />{$t('about.changelog')}</button>
    </div>

    <p class="copy">{info?.copyright ?? ''}</p>
    <p class="note">{$t('about.note')}</p>
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: var(--overlay);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 90;
    padding: 32px;
  }
  .modal {
    position: relative;
    width: min(420px, 100%);
    background: var(--bg-raised);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-lg);
    padding: 32px 28px 26px;
    text-align: center;
    box-shadow: var(--shadow);
  }
  .x {
    position: absolute;
    top: 12px;
    right: 12px;
  }
  .logo {
    width: 72px;
    height: 72px;
    border-radius: calc(18px * var(--round, 1));
    margin-bottom: 12px;
  }
  h2 {
    font-size: var(--text-xl);
    font-weight: 700;
  }
  .ver {
    color: var(--accent-text);
    font-weight: 600;
    font-size: var(--text-md);
    margin-top: 2px;
  }
  .tagline {
    color: var(--text-dim);
    font-size: var(--text-md);
    margin-top: 8px;
  }
  .meta {
    display: flex;
    justify-content: center;
    gap: 22px;
    margin: 18px 0 14px;
    font-size: var(--text-sm);
    color: var(--text);
  }
  .meta span {
    display: block;
    color: var(--text-faint);
    font-size: var(--text-xs);
    text-transform: uppercase;
    letter-spacing: 0.05em;
    margin-bottom: 2px;
  }
  .build {
    color: var(--text-faint);
    font-weight: 400;
    font-size: var(--text-xs);
  }
  .links {
    display: flex;
    justify-content: center;
    flex-wrap: wrap;
    gap: 8px;
    margin-bottom: 14px;
  }
  /* Discord's blurple, so the one link people are being pointed to is the
     one their eye lands on first. */
  .btn.discord {
    color: #fff;
    background: #5865f2;
    border-color: transparent;
  }
  .btn.discord:hover {
    background: #4752c4;
  }
  .copy {
    font-size: var(--text-xs);
    color: var(--text-faint);
  }
  .note {
    font-size: var(--text-xs);
    color: var(--text-faint);
    margin-top: 12px;
    line-height: 1.5;
    border-top: 1px solid var(--border);
    padding-top: 12px;
  }
</style>
