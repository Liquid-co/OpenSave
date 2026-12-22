<script>
  // About: what this copy is (name, version, when it was built), the licence,
  // and the ways to the people behind it. In the same frame as every other
  // dialog (Modal), so it closes, holds the focus and gives it back the same.
  import { onMount } from 'svelte';
  import { native } from '../lib/api.js';
  import { navigate } from '../lib/stores.js';
  import { DISCORD_URL, GITHUB_URL } from '../lib/links.js';
  import { t, dateLocale } from '../lib/i18n.js';
  import logoUrl from '../assets/logo.png';
  import ExternalLink from 'lucide-svelte/icons/external-link';
  import ScrollText from 'lucide-svelte/icons/scroll-text';
  import Modal from './ui/Modal.svelte';
  import ModalFoot from './ui/ModalFoot.svelte';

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

  $: built = info?.buildTime && info.buildTime !== '0' ? new Date(Number(info.buildTime)) : null;
</script>

<Modal title={info?.name ?? 'OpenSave'} {onClose} width={460} height="auto">
  <img slot="mark" src={logoUrl} alt="" />
  <svelte:fragment slot="sub">{$t('about.tagline')}</svelte:fragment>
  <div class="body">
    <dl class="facts">
      <div>
        <dt>{$t('about.versionLabel')}</dt>
        <dd class="ver">{info?.version ?? '—'}</dd>
      </div>
      {#if built}
        <div>
          <dt>{$t('about.builtLabel')}</dt>
          <dd title={built.toLocaleString(dateLocale())}>{built.toLocaleDateString(dateLocale(), { day: 'numeric', month: 'short', year: 'numeric' })}</dd>
        </div>
      {/if}
      <div>
        <dt>{$t('about.license')}</dt>
        <dd>{info?.license ?? 'MIT'}</dd>
      </div>
      <div>
        <dt>{$t('about.builtWith')}</dt>
        <dd>{info?.tech ?? 'Go + Wails'}</dd>
      </div>
    </dl>

    <div class="links">
      <button class="btn discord" on:click={() => native.openExternal(DISCORD_URL)}>
        <svg viewBox="0 0 24 18" width="16" height="12" fill="currentColor" aria-hidden="true">
          <path d="M20.32 1.53A19.8 19.8 0 0 0 15.43 0c-.21.38-.46.9-.63 1.31a18.3 18.3 0 0 0-5.6 0C9.03.9 8.77.38 8.56 0A19.74 19.74 0 0 0 3.67 1.53C.57 6.19-.27 10.73.15 15.21A19.9 19.9 0 0 0 6.18 18c.49-.66.92-1.37 1.29-2.11-.71-.27-1.39-.6-2.03-.98.17-.13.34-.26.5-.4a14.2 14.2 0 0 0 12.12 0c.16.14.33.27.5.4-.64.38-1.32.71-2.03.98.37.74.8 1.45 1.29 2.11a19.87 19.87 0 0 0 6.03-2.79c.5-5.19-.84-9.69-3.53-13.68ZM8.02 12.46c-1.18 0-2.15-1.08-2.15-2.4s.95-2.4 2.15-2.4c1.2 0 2.17 1.09 2.15 2.4 0 1.32-.95 2.4-2.15 2.4Zm7.96 0c-1.18 0-2.15-1.08-2.15-2.4s.95-2.4 2.15-2.4c1.2 0 2.17 1.09 2.15 2.4 0 1.32-.95 2.4-2.15 2.4Z" />
        </svg>
        {$t('about.joinDiscord')}
      </button>
      <button class="btn" on:click={() => native.openExternal(GITHUB_URL)}>GitHub<ExternalLink size={13} /></button>
      <button class="btn" on:click={openChangelog}><ScrollText size={14} />{$t('about.changelog')}</button>
    </div>

    <p class="note">{$t('about.note')}</p>
  </div>
  <ModalFoot>
    <span class="copy">{info?.copyright ?? ''}</span>
  </ModalFoot>
</Modal>

<style>
  .body {
    padding: 18px 22px 20px;
    display: flex;
    flex-direction: column;
    gap: 18px;
  }
  /* Facts the way a game's page gives its own: the label small above, the
     value under it. */
  .facts {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(84px, 1fr));
    gap: 12px;
  }
  dt {
    font-size: var(--text-xs);
    color: var(--text-faint);
  }
  dd {
    margin-top: 2px;
    font-size: var(--text-md);
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  dd.ver {
    color: var(--accent-text);
  }
  .links {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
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
  .note {
    font-size: var(--text-sm);
    color: var(--text-faint);
    line-height: 1.5;
  }
  .copy {
    font-size: var(--text-xs);
    color: var(--text-faint);
  }
</style>
