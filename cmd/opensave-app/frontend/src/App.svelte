<script>
  import { onMount, onDestroy, tick } from 'svelte';
  import { initApi, connectWS, native, api } from './lib/api.js';
  import { startSharedLook } from './lib/sharedlook.js';
  import { runGameAction } from './lib/gameactions.js';
  import { putBack, returningTo } from './lib/place.js';
  import { applyMessage, wsConnected, view, toast, showAbout, cloudOffers, navigate, goBack, settings, games, availableUpdate, lookEvent } from './lib/stores.js';
  import { justUpdated, updateNotice } from './lib/update.js';
  import { startController, controllerOn, padUsed, pageStep } from './lib/controller.js';
  import { padSource } from './lib/padsource.js';
  import { deckLayoutOn, deckOn, deckTabStep, gameTabStep, needsYouOpen, sectionStep, typing, isTextField, scrollerOf } from './lib/decklayout.js';
  import { openDialogs, openLayers } from './lib/dialogs.js';
  import { closeSettings } from './lib/settingsmenu.js';
  import DeckHeader from './components/deck/DeckHeader.svelte';
  import DeckHints from './components/deck/DeckHints.svelte';
  import DeckNeedsYou from './components/deck/DeckNeedsYou.svelte';
  import DeckHome from './views/DeckHome.svelte';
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
  import ConflictDialog from './components/ConflictDialog.svelte';
  import PairingBanner from './components/PairingBanner.svelte';
  import CloudOfferBanner from './components/CloudOfferBanner.svelte';
  import UpdateNotice from './components/UpdateNotice.svelte';
  import ConfirmDialog from './components/ConfirmDialog.svelte';
  import ContextMenu from './components/ContextMenu.svelte';
  import Shortcuts from './components/Shortcuts.svelte';
  import RestoreDialog from './components/RestoreDialog.svelte';
  import DropOverlay from './components/DropOverlay.svelte';
  import CollectionsDialog from './components/CollectionsDialog.svelte';

  import Home from './views/Home.svelte';
  import GameDetail from './views/GameDetail.svelte';
  import Devices from './views/Devices.svelte';
  import Backups from './views/Backups.svelte';
  import SettingsMenu from './components/SettingsMenu.svelte';
  import { settingsMenu } from './lib/settingsmenu.js';
  import Changelog from './views/Changelog.svelte';
  import ActivityLog from './views/ActivityLog.svelte';

  let ready = false;
  let stopSharedLook = null;
  onDestroy(() => stopSharedLook?.());
  let bootError = '';
  let retrying = false;

  async function boot() {
    bootError = '';
    retrying = true;
    try {
      await initApi();
      connectWS(applyMessage, (up) => wsConnected.set(up));
      // "Same look on my other devices" (lib/sharedlook.js), once the daemon answers.
      stopSharedLook ??= startSharedLook({ api, events: lookEvent });
      ready = true;
    } catch (e) {
      bootError = e.message;
    }
    retrying = false;
  }

  // Moving around with a controller, or the arrow keys the same way, when
  // that is on (lib/controller.js). The focus ring is drawn plainly then:
  // with no pointer, it is the only way to see where you are.
  // The Steam Deck layout (lib/decklayout.js): the controller drives it.
  $: deck = deckLayoutOn($appearance.deckLayout, { deviceType: $settings?.deviceType });
  $: deckOn.set(deck);
  $: document.documentElement.dataset.deck = deck ? 'on' : 'off';
  $: controllerActive = deck || controllerOn($appearance.controller, { deviceType: $settings?.deviceType, used: $padUsed });
  $: document.documentElement.dataset.controller = controllerActive ? 'on' : 'off';
  // The document language follows the chosen locale ('system' resolved); a
  // wrong lang makes Windows render some Han characters with Japanese shapes.
  $: document.documentElement.lang = resolveLocale($locale);
  // The highlight on what the keyboard or the controller has selected.
  onMount(() => startFocusRing());
  // Leaving the Deck's Settings page shows the page that was under it again:
  // focus goes there, so the next A does something.
  let settingsWas = false;
  $: settingsChanged(!!$settingsMenu);
  function settingsChanged(open) {
    if (deck && settingsWas && !open) tick().then(refocusPage);
    settingsWas = open;
  }
  function focusPageStart() {
    if ($settingsMenu) return; // Settings puts it on its own list
    const now = document.activeElement;
    if (now && now !== document.body && now.isConnected && document.querySelector('main')?.contains(now)) return;
    const main = document.querySelector('main');
    // A page can say where it starts ([data-deck-start]: the game's Play, the
    // spotlight); otherwise its first control.
    const el =
      main?.querySelector('[data-deck-start] button:not([disabled])') ??
      main?.querySelector('button:not([disabled]), a[href], input:not([disabled]):not([type="hidden"]), [tabindex="0"]');
    el?.focus();
  }
  // Any page arriving on the Deck, by a tab, a game, a link or B.
  let shownView = null;
  $: if (deck && ready && $view !== shownView) {
    shownView = $view;
    tick().then(() => tick()).then(focusPageStart);
  }
  function refocusPage() {
    const main = document.querySelector('main');
    if (!main || (document.activeElement && document.activeElement !== document.body)) return;
    const el = main.querySelector('[data-deck-start] button:not([disabled])') ?? main.querySelector('button:not([disabled]), a[href], [tabindex="0"]');
    el?.focus();
  }
  // Whether a text field has the focus, for the Deck's hint about its keyboard.
  onMount(() => {
    const check = () => typing.set(isTextField(document.activeElement));
    document.addEventListener('focusin', check);
    document.addEventListener('focusout', () => setTimeout(check));
    return () => document.removeEventListener('focusin', check);
  });
  // The pad is not read at all with controller navigation Off, so a mode
  // changed in Settings is checked again here.
  let controller;
  onMount(() => {
    controller = startController({
      isOn: () => controllerActive,
      wantsPad: () => $appearance.controller !== 'off',
      pads: padSource(native.controller()),
      actions: {
        // From a game to where it was opened from; from any other page to the Library.
        back: () => ($view.name === 'game' ? goBack() : $view.name !== 'home' && navigate('home')),
        // On a game's page on the Deck, X is that game's options and Y takes
        // a snapshot of it (DeckGameV3).
        menu: (el) => {
          const options = deck && $view.name === 'game' && !$settingsMenu && !$openDialogs ? document.querySelector('[data-game-options]') : null;
          if (options) return options.click();
          el?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
        },
        palette: () => {
          // Y in the Deck's Settings: its own search.
          if (deck && $settingsMenu && !$openDialogs) return document.querySelector('.spage .search input')?.focus();
          const game = deck && $view.name === 'game' && !$settingsMenu && !$openDialogs ? $games[$view.params?.gameId] : null;
          if (game) return runGameAction('snapshot', game);
          paletteOpen.set(true);
        },
        // L2 / R2: Settings' sections on the Deck; elsewhere a screenful up or down.
        trigger: (delta) => {
          if (deck && $settingsMenu && !$openDialogs) return sectionStep.set({ delta, at: Date.now() });
          const box = scrollerOf(document.activeElement, document.querySelector('main'));
          box?.scrollBy({ top: delta * box.clientHeight * 0.8, behavior: 'smooth' });
        },
        // The right stick reads on without moving the selection.
        scroll: (dy) => scrollerOf(document.activeElement, document.querySelector(deck && $settingsMenu ? '.spage .body' : 'main'))?.scrollBy({ top: dy }),
        // On the Deck the Menu button is what needs you, and L1/R1 step
        // through the tabs along the top, or a game's own tabs on its page.
        start: () => (deck ? needsYouOpen.update((v) => !v) : paletteOpen.set(true)),
        page: (delta) => {
          if (!deck) return navigate(pageStep($view.name, delta));
          if ($view.name === 'game' && !$settingsMenu) return gameTabStep.set({ delta, at: Date.now() });
          const next = deckTabStep($settingsMenu ? 'settings' : $view.name, delta);
          if ($settingsMenu && next !== 'settings') closeSettings();
          navigate(next);
          // On the new page, something selected at once: A does something,
          // and the ring shows where you are.
          tick().then(() => tick()).then(focusPageStart);
        }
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
      toast('', 'warning', {
        title: emptiedName(g),
        detail: $t('app.emptiedToast'),
        game: g.id,
        ttl: 15000,
        action: { label: $t('app.choose'), run: () => navigate('game', { gameId: g.id }) }
      });
      demandAttention('emptied', {
        title: emptiedName(g),
        body: $t('app.emptiedBody'),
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
        if (info?.version) justUpdated.set({ to: info.version, from: g.updatedFrom });
      }
    } catch {}
    // Non-blocking: never let an update check affect startup. Re-check
    // every 6h too — the app lives in the tray for weeks at a time.
    const check = async () => {
      try {
        const res = await native.checkUpdate();
        if (res?.available) availableUpdate.set(res);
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
    cloud: Backups,
    changelog: Changelog,
    activity: ActivityLog
  };

  // A new page opens at its top. The page area is one scroller shared by every
  // page, so without this the next page opened as far down as the last had
  // been scrolled — Activity half-way down because Settings was. Only a change
  // of page, or of game: something that changes within one (a dialog it opens)
  // keeps its place. One gone back to is put back as it was left, once it is
  // there and has put the focus where it would otherwise start.
  let mainEl;
  let letGo = null;
  function pageArrived() {
    letGo?.();
    letGo = null;
    mainEl.scrollTop = 0;
    const place = returningTo();
    if (place) tick().then(() => tick()).then(() => place === returningTo() && (letGo = putBack(mainEl, place)));
  }
  let shownPage = '';
  // How much room the notices above the page take, for the cover behind the
  // Library and a game's header (LibraryBackdrop) to reach up behind them —
  // otherwise it began below them, with a hard edge under the card.
  let noticesHeight = 0;
  // The Library lists the saves on offer with everything else that needs you
  // (NeedsYou); its Steam Deck layout has no such list.
  $: offersShown = $cloudOffers.length > 0 && (deck || $view.name !== 'home');
  $: noticesShown = !!$updateNotice || offersShown;
  $: noticesSpace = noticesShown ? noticesHeight + 18 : 0;
  $: pageNow = `${$view.name} ${$view.params?.gameId ?? ''}`;
  $: if (mainEl && pageNow !== shownPage) {
    if (shownPage) pageArrived();
    shownPage = pageNow;
  }
</script>

<div class="shell">
  {#if deck}<DeckHeader />{:else}<TitleBar />{/if}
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
      {#if !deck}<Sidebar />{/if}
      <!-- The page and its toasts: they sit at the bottom centre of the page,
           above the status bar and never over the sidebar. -->
      <div class="page">
      <main bind:this={mainEl} style="--notices: {noticesSpace}px">
        <!-- At the top of the page rather than floating over it: floating, they
             sat on the page's own header buttons for as long as they were
             shown. These wait for an answer; they should not take anything away
             while they do. -->
        {#if noticesShown}
          <div class="notices" bind:offsetHeight={noticesHeight}>
            <UpdateNotice />
            {#if offersShown}<CloudOfferBanner />{/if}
          </div>
        {/if}
        <!-- Keyed by page, so arriving somewhere new plays the short rise in
             app.css (still, with animations off); moving between two games
             is the same page and does not. The page being left goes at once
             and the next is there at once: nothing waits on an animation to
             be seen, so a click answers even when frames come slowly.
             And by language, for the dates on it (lib/i18n.js, dateLocale). -->
        <!-- Behind the Deck's Settings page: out of reach of the D-pad. -->
        <div class="views" aria-hidden={deck && $settingsMenu ? 'true' : undefined} inert={deck && $settingsMenu ? true : undefined}>
          {#key `${$view.name} ${$locale}`}
            <div class="view">
              <svelte:component this={deck && $view.name === 'home' ? DeckHome : views[$view.name] ?? Home} params={$view.params} />
            </div>
          {/key}
        </div>
      </main>
      <Toasts />
      </div>
    {:else}
      <div class="boot-loading">
        <img class="boot-logo pulse" src={logoUrl} alt="OpenSave" />
        <span>{$t('app.startingOpenSave')}</span>
      </div>
    {/if}
  </div>
  {#if deck}<DeckHints view={$view.name} layer={$needsYouOpen ? 'needs' : $openDialogs > 0 || $openLayers > 0 ? 'dialog' : $settingsMenu ? 'settings' : ''} textField={$typing} />{:else}<StatusBar />{/if}
  {#if ready && deck && $needsYouOpen}<DeckNeedsYou />{/if}
  {#if !ready || bootError}<Toasts floating />{/if}
  {#if ready}<ConflictDialog />{/if}
  <ConfirmDialog />
  <ContextMenu />
  <Shortcuts />
  <RestoreDialog />
  <DropOverlay />
  <CollectionsDialog />
  {#if ready && $settingsMenu}<SettingsMenu page={deck} />{/if}
  {#if ready}<PairingBanner />{/if}
</div>

<style>
  /* Above the page's cover art, which reaches up behind them, and under its
     menus, which open over them. */
  .notices {
    position: relative;
    z-index: 1;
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
  .page {
    position: relative;
    flex: 1;
    min-width: 0;
    display: flex;
  }
  main {
    /* The stacking context a page's cover art (z-index -1) sits at the back
       of. Not one per page: its menus could then never open over the notices
       above it. */
    isolation: isolate;
    flex: 1;
    overflow-y: auto;
    /* Kept on a page that does not scroll, so every page's right edge is in
       the same place. */
    scrollbar-gutter: stable;
    /* A bar that stays at the top of a page (GameDetail) reaches out over them. */
    --page-top: 24px;
    --page-side: 28px;
    padding: var(--page-top) var(--page-side);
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
    font-size: var(--text-xs);
  }
  .boot-logo {
    width: 72px;
    height: 72px;
    border-radius: calc(18px * var(--round, 1));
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
