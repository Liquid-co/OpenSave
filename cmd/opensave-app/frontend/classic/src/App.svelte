<script>
  import { onMount, onDestroy } from 'svelte';
  import { pageOut } from './lib/motion.js';
  import { initApi, connectWS, native } from './lib/api.js';
  import { applyMessage, wsConnected, view, appUpdate, toast, showAbout, cloudOffers, newGames, navigate, settings, games, availableUpdate } from './lib/stores.js';
  import { startController, controllerOn, padUsed, pageStep } from './lib/controller.js';
  import { padSource } from './lib/padsource.js';
  import { startFocusRing } from './lib/focusring.js';
  import { appearance } from './lib/appearance.js';
  import { locale, resolveLocale, t } from './lib/i18n.js';
  import { paletteOpen } from './lib/shortcuts.js';
  import { emptiedName, newlyEmptied } from './lib/emptied.js';
  import { demandAttention } from './lib/notify.js';

  import logoUrl from './assets/logo.png';
  import TitleBar from './components/TitleBar.svelte';
  import Sidebar from './components/Sidebar.svelte';
  import StatusBar from './components/StatusBar.svelte';
  import Toasts from './components/Toasts.svelte';
  import ConflictModal from './components/ConflictModal.svelte';
  import LocationConflictModal from './components/LocationConflictModal.svelte';
  import PairingBanner from './components/PairingBanner.svelte';
  import CloudOfferBanner from './components/CloudOfferBanner.svelte';
  import NewGamesBanner from './components/NewGamesBanner.svelte';
  import ConfirmDialog from './components/ConfirmDialog.svelte';
  import ContextMenu from './components/ContextMenu.svelte';
  import Shortcuts from './components/Shortcuts.svelte';
  import RestoreDialog from './components/RestoreDialog.svelte';
  import DropOverlay from './components/DropOverlay.svelte';
  import CollectionsDialog from './components/CollectionsDialog.svelte';

  import Home from './views/Home.svelte';
  import GameDetail from './views/GameDetail.svelte';
  import Devices from './views/Devices.svelte';
  import CloudBackup from './views/CloudBackup.svelte';
  import Settings from './views/Settings.svelte';
  import Changelog from './views/Changelog.svelte';
  import WhatsNewModal from './components/WhatsNewModal.svelte';
  import ActivityLog from './views/ActivityLog.svelte';
  import Download from 'lucide-svelte/icons/download';
  import Wrench from 'lucide-svelte/icons/wrench';
  import RefreshCw from 'lucide-svelte/icons/refresh-cw';
  import Sparkles from 'lucide-svelte/icons/sparkles';
  import X from 'lucide-svelte/icons/x';

  let ready = false;
  let bootError = '';
  let retrying = false;
  let update = null; // {available, latest, url, assetUrl?, notes?} when a newer release exists
  let showNotes = false;
  let installStarted = false;

  async function installRelease() {
    if (!update?.assetUrl || installStarted) return;
    installStarted = true;
    const err = await native.installFromUrl(update.assetUrl);
    if (err) {
      toast(err, 'error');
      installStarted = false;
    }
  }

  async function boot() {
    bootError = '';
    retrying = true;
    try {
      await initApi();
      connectWS(applyMessage, (up) => wsConnected.set(up));
      ready = true;
    } catch (e) {
      bootError = e.message;
    }
    retrying = false;
  }

  let updatedTo = ''; // set when this launch is the first on a new build
  let updatedFrom = '';
  let whatsNew = []; // releases newer than the version we came from
  let showWhatsNew = false;

  function openWhatsNew() {
    showWhatsNew = true;
    updatedTo = '';
  }

  // Moving around with a controller, or the arrow keys the same way, when
  // that is on (lib/controller.js). The focus ring is drawn plainly then:
  // with no pointer, it is the only way to see where you are.
  $: controllerActive = controllerOn($appearance.controller, { deviceType: $settings?.deviceType, used: $padUsed });
  $: document.documentElement.dataset.controller = controllerActive ? 'on' : 'off';
  // The document language follows the chosen locale ('system' resolved); a
  // wrong lang makes Windows render some Han characters with Japanese shapes.
  $: document.documentElement.lang = resolveLocale($locale);
  // Keep the system tray's menu in the same language as the window.
  $: globalThis.window?.go?.main?.App?.SetLocale?.(resolveLocale($locale));
  // The highlight on what the keyboard or the controller has selected.
  onMount(() => startFocusRing());
  // The pad is not read at all with controller navigation Off, so a mode
  // changed in Settings is checked again here.
  let controller;
  onMount(() => {
    controller = startController({
      isOn: () => controllerActive,
      wantsPad: () => $appearance.controller !== 'off',
      pads: padSource(native.controller()),
      actions: {
        back: () => $view.name !== 'home' && navigate('home'),
        menu: (el) => el?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true })),
        palette: () => paletteOpen.set(true),
        page: (delta) => navigate(pageStep($view.name, delta))
      }
    });
    return controller;
  });
  $: $appearance.controller, controller?.wake();

  // A save emptied here waits on an answer before anything syncs: said once,
  // loudly, when it starts waiting (lib/emptied.js).
  let emptiedBefore = null;
  const stopEmptied = games.subscribe((all) => {
    const { now, fresh } = newlyEmptied(emptiedBefore, all);
    emptiedBefore = now;
    for (const g of fresh) {
      toast($t('app.emptiedBody', { name: emptiedName(g) }), 'warning', {
        ttl: 15000,
        action: { label: $t('app.choose'), run: () => navigate('game', { gameId: g.id }) }
      });
      demandAttention('emptied', {
        title: g.name,
        body: $t('app.emptiedBody', { name: emptiedName(g) }),
        game: g
      });
    }
  });
  onDestroy(stopEmptied);

  onMount(async () => {
    // The tray's "Open Activity" and the like: the desktop shell asks for a
    // page by name. Absent in a browser.
    globalThis.runtime?.EventsOn?.('navigate', (page) => navigate(page));
    // A desktop notification clicked: where it was about (lib/notify.js).
    globalThis.runtime?.EventsOn?.('notification-open', (target) => {
      try {
        const { view, params } = JSON.parse(target);
        if (view) navigate(view, params ?? {});
      } catch {
        // Not one of ours.
      }
    });
    await boot();
    // First launch after an update (including peer-to-peer, which carries
    // no release notes): announce it and offer the embedded changelog.
    try {
      const g = await native.updateGreeting();
      if (g?.updatedFrom) {
        const info = await native.appInfo();
        updatedTo = info?.version ?? '';
        updatedFrom = g.updatedFrom;
        // Only what changed since the version they were actually on — a
        // first-run wall of every historical release is not a greeting.
        whatsNew = (await native.whatsNew()) ?? [];
      }
    } catch {}
    // Non-blocking: never let an update check affect startup. Re-check
    // every 6h too — the app lives in the tray for weeks at a time.
    const check = async () => {
      try {
        const res = await native.checkUpdate();
        if (res?.available) {
          update = res;
          availableUpdate.set(res);
        }
      } catch {}
    };
    await check();
    setInterval(check, 6 * 3600 * 1000);
  });

  const views = {
    home: Home,
    game: GameDetail,
    devices: Devices,
    // 'internet' is kept as an alias so any deep-link opens Devices on its
    // Over-the-internet tab (Internet Sync now lives there).
    internet: Devices,
    cloud: CloudBackup,
    settings: Settings,
    changelog: Changelog,
    activity: ActivityLog
  };

  // A new page opens at its top. The page area is one scroller shared by every
  // page, so without this the next page opened as far down as the last had
  // been scrolled — Activity half-way down because Settings was. Only a change
  // of page: something that changes within one (a dialog it opens) keeps its
  // place.
  let mainEl;
  let shownPage = '';
  $: if (mainEl && $view.name !== shownPage) {
    if (shownPage) mainEl.scrollTop = 0;
    shownPage = $view.name;
  }
</script>

<div class="shell">
  <TitleBar />
  {#if $appUpdate && $appUpdate.state !== 'error'}
    <div class="update-banner installing">
      <span class="with-icon">
        {#if $appUpdate.state === 'downloading'}
          <Download size={16} /> {$t('app.updatingDownloading', { n: $appUpdate.percentage ?? 0 })}
        {:else if $appUpdate.state === 'installing'}
          <Wrench size={16} /> {$t('app.installingUpdate')}
        {:else}
          <RefreshCw size={16} /> {$t('app.restartingVersion')}
        {/if}
        <em>{$t('app.restartsItself')}</em>
      </span>
    </div>
  {:else if update}
    <div class="update-banner">
      <span class="with-icon"><Sparkles size={16} /> {$t('app.updateAvailable', { latest: update.latest, current: update.current })}</span>
      <div class="update-actions">
        {#if update.notes}
          <button class="btn small ghost" on:click={() => (showNotes = !showNotes)}>
            {showNotes ? $t('app.hideNotes') : $t('app.whatsNew')}
          </button>
        {/if}
        {#if update.assetUrl}
          <button class="btn small primary" disabled={installStarted} on:click={installRelease}>
            {installStarted ? $t('app.starting') : $t('app.installRestart')}
          </button>
        {:else if update.flatpak}
          <button class="btn small primary" on:click={() => native.openExternal(update.url)}>{$t('app.getFlatpak')}</button>
        {:else}
          <button class="btn small primary" on:click={() => native.openExternal(update.url)}>{$t('app.download')}</button>
        {/if}
        <button class="btn small ghost icon" on:click={() => (update = null)} aria-label={$t('common.dismiss')} title={$t('common.dismiss')}><X size={15} /></button>
      </div>
    </div>
    {#if showNotes && update.notes}
      <div class="update-notes">{update.notes}</div>
    {/if}
  {:else if updatedTo}
    <div class="update-banner">
      <span class="with-icon"><Sparkles size={16} /> {$t('app.updatedTo', { version: updatedTo })}</span>
      <div class="update-actions">
        <button class="btn small primary" on:click={openWhatsNew}>{$t('app.whatsNew')}</button>
        <button class="btn small ghost icon" on:click={() => (updatedTo = '')} aria-label={$t('common.dismiss')} title={$t('common.dismiss')}><X size={15} /></button>
      </div>
    </div>
  {/if}
  {#if showWhatsNew}
    <WhatsNewModal
      releases={whatsNew}
      version={updatedTo || ''}
      from={updatedFrom}
      onClose={() => (showWhatsNew = false)}
    />
  {/if}
  <div class="body">
    {#if bootError}
      <div class="boot-error">
        <img class="boot-logo" src={logoUrl} alt="OpenSave" />
        <h2>{$t('app.failedToStart')}</h2>
        <p>{bootError}</p>
        <button class="btn primary" disabled={retrying} on:click={boot}>
          {retrying ? $t('app.retrying') : $t('app.retry')}
        </button>
        <p class="boot-hint">
          {$t('app.detailsSaved')}
        </p>
      </div>
    {:else if ready}
      <Sidebar />
      <main bind:this={mainEl}>
        <!-- At the top of the page rather than floating over it: floating, they
             sat on the page's own header buttons for as long as they were
             shown. These wait for an answer; they should not take anything away
             while they do. -->
        {#if $cloudOffers.length > 0 || $newGames.length > 0}
          <div class="notices">
            <CloudOfferBanner />
            <NewGamesBanner />
          </div>
        {/if}
        <!-- Keyed by page, so arriving somewhere new plays the short rise in
             app.css (still, with animations off); moving between two games
             is the same page and does not. The page being left fades as the
             next rises, both in one grid cell so neither pushes the other
             down while they overlap. -->
        <div class="views">
          {#key $view.name}
            <div class="view" out:pageOut>
              <svelte:component this={views[$view.name] ?? Home} params={$view.params} />
            </div>
          {/key}
        </div>
      </main>
    {:else}
      <div class="boot-loading">
        <img class="boot-logo pulse" src={logoUrl} alt="OpenSave" />
        <span>{$t('app.startingOpenSave')}</span>
      </div>
    {/if}
  </div>
  <StatusBar />
  <Toasts />
  <ConflictModal />
  <LocationConflictModal />
  <ConfirmDialog />
  <ContextMenu />
  <Shortcuts />
  <RestoreDialog />
  <DropOverlay />
  <CollectionsDialog />
  {#if ready}<PairingBanner />{/if}
</div>

<style>
  .notices {
    display: flex;
    flex-direction: column;
    gap: 8px;
    /* As wide as the page below it. A narrower card, at the left edge or
       centred, did not line up with anything on a wide window. */
    margin-bottom: 18px;
  }
  .shell {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .body {
    flex: 1;
    display: flex;
    min-height: 0;
  }
  main {
    flex: 1;
    overflow-y: auto;
    padding: 24px 28px;
    min-width: 0;
  }
  .views {
    display: grid;
  }
  .view {
    grid-area: 1 / 1;
    min-width: 0;
    animation: arrive 0.2s cubic-bezier(0.2, 0.7, 0.2, 1) backwards;
  }
  .boot-loading,
  .boot-error {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 10px;
    color: var(--text-dim);
  }
  .boot-error p {
    color: var(--danger);
    max-width: 480px;
    text-align: center;
  }
  .boot-error .btn {
    margin-top: 6px;
  }
  .boot-hint {
    color: var(--text-dim) !important;
    font-size: 0.8rem;
  }
  .update-banner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 16px;
    background: var(--accent-soft);
    border-bottom: 1px solid var(--accent);
    color: var(--text);
    font-size: 0.86rem;
    flex-shrink: 0;
  }
  .update-actions {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .update-banner.installing em {
    color: var(--text-dim);
    font-style: normal;
    margin-left: 8px;
    font-size: 0.8rem;
  }
  .update-notes {
    max-height: 180px;
    overflow-y: auto;
    white-space: pre-wrap;
    padding: 10px 16px;
    background: var(--bg-raised);
    border-bottom: 1px solid var(--border);
    color: var(--text-dim);
    font-size: 0.82rem;
    flex-shrink: 0;
  }
  .boot-logo {
    width: 72px;
    height: 72px;
    border-radius: 18px;
    margin-bottom: 6px;
  }
  .pulse {
    animation: pulse 1.6s ease-in-out infinite;
  }
  @keyframes pulse {
    0%, 100% { opacity: 0.45; transform: scale(0.97); }
    50% { opacity: 1; transform: scale(1); }
  }
</style>
