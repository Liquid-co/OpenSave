<script>
  // ── Games a peer syncs that this device has no folder for ─────────
  //
  // A peer's game lands here when this device cannot vouch for the folder as
  // that game's save folder (CVE-2026-103398), and every unknown game does
  // with "Ask me where to keep it" in Settings. Shown at the top of the page
  // on purpose: an offer nobody notices is worse than a folder guessed
  // slightly wrong, because a wrong guess is at least visible and can be
  // moved afterwards.
  import { gameList, toast } from '../../lib/stores.js';
  import { withUndo, hiddenKeys } from '../../lib/undo.js';
  import { shownNames } from '../../lib/gamename.js';
  import { api, native } from '../../lib/api.js';
  import { collapse } from '../../lib/motion.js';
  import { t, segments } from '../../lib/i18n.js';
  import FolderBrowser from '../../components/FolderBrowser.svelte';

  let offeredGames = [];
  async function load() {
    try {
      const offered = (await api.get('/api/offered-games')) ?? [];
      const names = shownNames(offered.map((o) => o.name));
      offeredGames = offered.map((o, i) => ({ ...o, name: names[i] }));
    } catch {
      offeredGames = [];
    }
  }
  // Refresh with the game list: placing or declining broadcasts a games
  // update, and so does a peer offering something new. The first run of this
  // statement is the initial load.
  $: if ($gameList) load();

  // The system's own picker in the app; the folder navigator in the browser
  // build, which has no other.
  const keyOf = (offer) => offer.gameId + offer.peerId;
  let browsing = ''; // the offer a folder is being chosen for
  async function place(offer) {
    if (!native.isWails()) {
      browsing = browsing === keyOf(offer) ? '' : keyOf(offer);
      return;
    }
    const dir = await native.selectDirectory($t('home.offered.folderPrompt', { name: offer.name }));
    if (dir) placeIn(offer, dir);
  }
  async function placeIn(offer, dir) {
    try {
      await api.post(`/api/offered-games/${offer.gameId}/place`, { path: dir });
      browsing = '';
      toast($t('home.offered.trackedToast', { name: offer.name }), 'success', { game: { name: offer.name, appId: offer.appId } });
      await load();
    } catch (e) {
      toast(e.message, 'error');
    }
  }

  function decline(offer) {
    withUndo({
      message: $t('home.offered.declineToast', { name: offer.name }),
      keys: [`offer:${offer.gameId}`],
      stillThere: () => offeredGames.some((o) => o.gameId === offer.gameId),
      run: async () => {
        await api.post(`/api/offered-games/${offer.gameId}/decline`);
        await load();
      }
    });
  }
  $: shownOffers = offeredGames.filter((o) => !$hiddenKeys.has(`offer:${o.gameId}`));
</script>

{#if shownOffers.length > 0}
  <div class="card offers">
    <h3>{$t('home.offered.title')}</h3>
    <p class="intro">{$t('home.offered.intro', { n: shownOffers.length })}</p>
    {#each shownOffers as offer (keyOf(offer))}
      <div class="row">
        <div class="info">
          <strong>{offer.name}</strong>
          <span class="hint"
            >{#each segments($t('home.offered.pathHint'), { path: offer.peerPath }, ['path']) as part}{#if part.bold}<code
                >{part.text}</code
              >{:else}{part.text}{/if}{/each}</span
          >
        </div>
        <div class="actions">
          <button class="btn primary" on:click={() => place(offer)}>{$t('home.offered.chooseFolder')}</button>
          <button class="btn" on:click={() => decline(offer)}>{$t('home.offered.decline')}</button>
        </div>
      </div>
      {#if browsing === keyOf(offer)}
        <div transition:collapse><FolderBrowser on:pick={(e) => placeIn(offer, e.detail)} /></div>
      {/if}
    {/each}
  </div>
{/if}

<style>
  /* Outlined in the accent because being noticed IS the feature: an offer
     nobody sees leaves a save silently not syncing, which is worse than a
     folder guessed wrong. */
  .offers {
    border-color: var(--accent);
    margin-bottom: 20px; /* as under Needs you */
  }
  .intro {
    color: var(--text-dim);
    font-size: var(--text-sm);
    margin: 0 0 12px;
  }
  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 10px 0;
    border-top: 1px solid var(--border);
  }
  .info {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .info code {
    word-break: break-all;
  }
  .actions {
    display: flex;
    gap: 8px;
    flex-shrink: 0;
  }
</style>
