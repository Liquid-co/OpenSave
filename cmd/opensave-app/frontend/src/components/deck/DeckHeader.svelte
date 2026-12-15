<script>
  // The top of the Steam Deck layout (DeckHomeV3): the pages as tabs that L1
  // and R1 step through, how syncing stands, and one pill for what needs you,
  // which the Menu button opens. Nothing else lives up here.
  import { view, navigate, peers, syncActivity, syncPause, games, conflicts, locationConflicts, pairingRequests, cloudOffers, newGames } from '../../lib/stores.js';
  import { settingsMenu } from '../../lib/settingsmenu.js';
  import { waitingOnYou } from '../../lib/notifications.js';
  import { syncState } from '../../lib/libraryhome.js';
  import { conflictedIds } from '../../lib/gamestatus.js';
  import { DECK_TABS, needsYouOpen } from '../../lib/decklayout.js';
  import { PAGE_LABEL_KEYS } from '../../lib/shortcuts.js';
  import { t } from '../../lib/i18n.js';
  import CircleCheck from 'lucide-svelte/icons/circle-check';
  import RefreshCw from 'lucide-svelte/icons/refresh-cw';
  import CirclePause from 'lucide-svelte/icons/circle-pause';
  import CloudOff from 'lucide-svelte/icons/cloud-off';
  import Unplug from 'lucide-svelte/icons/unplug';
  import TriangleAlert from 'lucide-svelte/icons/triangle-alert';
  import Bell from 'lucide-svelte/icons/bell';
  import logoUrl from '../../assets/logo.png';

  $: current = $settingsMenu ? 'settings' : $view.name === 'game' ? 'home' : $view.name;
  $: state = syncState({ peers: $peers, activity: $syncActivity, paused: $syncPause.paused, undecided: conflictedIds($conflicts, $locationConflicts).size });
  $: syncText = $t('shell.sync.button.' + state.kind, { n: state.kind === 'choose' ? state.undecided : state.running });
  // The same marks as the desktop's title bar (SyncPanel).
  const ICONS = { synced: CircleCheck, syncing: RefreshCw, paused: CirclePause, alone: Unplug, offline: CloudOff, choose: TriangleAlert };
  $: waiting = waitingOnYou({ games: $games, conflicts: $conflicts, locationConflicts: $locationConflicts, pairingRequests: $pairingRequests, cloudOffers: $cloudOffers, newGames: $newGames });
</script>

<header class="deck-head" data-spatial-skip>
  <img class="mark" src={logoUrl} alt="OpenSave" />
  <span class="glyph" aria-hidden="true">L1</span>
  <div class="tabs" role="tablist" aria-label={$t('deck.pages')}>
    {#each DECK_TABS as id}
      <button role="tab" aria-selected={current === id} class:on={current === id} tabindex="-1" on:click={() => navigate(id)}>{$t(PAGE_LABEL_KEYS[id])}</button>
    {/each}
  </div>
  <span class="glyph" aria-hidden="true">R1</span>
  <span class="grow"></span>
  <span class="sync s-{state.kind}">
    <svelte:component this={ICONS[state.kind]} size={18} />
    {syncText}
  </span>
  {#if waiting.length}
    <button class="pill" tabindex="-1" on:click={() => needsYouOpen.set(true)}>
      <Bell size={17} />{$t('deck.needYou', { n: waiting.length })}<span class="glyph small" aria-hidden="true">☰</span>
    </button>
  {/if}
</header>

<style>
  .deck-head {
    position: relative;
    z-index: 2;
    flex: none;
    height: 60px;
    display: flex;
    align-items: center;
    gap: 22px;
    padding: 0 28px;
  }
  .mark {
    width: 28px;
    height: 28px;
    border-radius: calc(6px * var(--round, 1));
  }
  .tabs {
    display: flex;
    gap: 26px;
  }
  .tabs button {
    height: 60px;
    padding: 0 4px;
    border: 0;
    border-bottom: 3px solid transparent;
    background: transparent;
    color: var(--text-dim);
    font: inherit;
    font-size: var(--text-lg);
    cursor: pointer;
  }
  .tabs button.on {
    color: var(--text);
    font-weight: 600;
    border-bottom-color: var(--accent);
  }
  .grow {
    flex: 1;
  }
  .sync {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: var(--text-base);
    color: var(--text-dim);
  }
  .s-synced :global(svg) {
    color: var(--success);
  }
  .s-syncing :global(svg) {
    color: var(--accent-text);
  }
  .pill {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    height: 38px;
    padding: 0 10px 0 12px;
    border-radius: 999px;
    border: 1px solid rgba(var(--warn-rgb), 0.45);
    background: rgba(var(--warn-rgb), 0.14);
    color: var(--text);
    font: inherit;
    font-size: var(--text-base);
    font-weight: 600;
    cursor: pointer;
  }
  .pill :global(svg) {
    color: var(--warn);
  }
  .glyph {
    display: inline-grid;
    place-items: center;
    min-width: 30px;
    height: 28px;
    padding: 0 7px;
    border-radius: calc(14px * var(--round, 1));
    background: var(--btn-bg-hover);
    color: var(--text);
    font-size: var(--text-sm);
    font-weight: 700;
  }
  .glyph.small {
    min-width: 24px;
    height: 24px;
  }
</style>
