<script>
  // A newer save for one of your games is in your cloud backup, put there by
  // another of your devices, and this one has not taken it.
  //
  // Peer-to-peer sync tells you this by doing it: a device that comes online
  // hands over what changed. The cloud mirror was one-way — every device
  // uploaded, none looked — so a save made on a machine that is now switched
  // off could only be found by opening the cloud screen and knowing to look.
  // The daemon now checks, takes what it safely can on its own, and asks
  // about the rest here.
  import { fly as flyIn } from 'svelte/transition';
  import { gated } from '../lib/motion.js';
  // Instant with animations off; see lib/motion.js.
  const fly = gated(flyIn);
  import { cloudOffers, toast } from '../lib/stores.js';
  import { api } from '../lib/api.js';
  import { t, segments } from '../lib/i18n.js';
  import { timeAgoParts } from '../lib/timeago.js';

  // timeAgo's facts as a catalog key and its params, ready for $t.
  const agoKey = (at, now = Date.now()) => {
    const p = timeAgoParts(at, now);
    if (p.kind === 'invalid') return { text: p.text };
    const { kind, ...params } = p;
    return { key: 'timeAgo.' + kind, params };
  };
  import CloudDownload from 'lucide-svelte/icons/cloud-download';

  let busy = '';

  $: where = {
    google_drive: 'Google Drive',
    onedrive: 'OneDrive',
    dropbox: 'Dropbox',
    webdav: $t('cloudOffer.where.webdav'),
    local: $t('cloudOffer.where.local')
  };

  const key = (o) => `${o.gameId}:${o.snapshotId}`;

  async function bring(offer) {
    if (busy) return;
    busy = key(offer);
    try {
      await api.post('/api/cloud/offers/accept', { gameId: offer.gameId, snapshotId: offer.snapshotId });
      toast($t('cloudOffer.acceptedToast', { device: offer.deviceName, game: offer.gameName }), 'success');
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      busy = '';
    }
  }

  async function later(offer) {
    if (busy) return;
    busy = key(offer);
    try {
      await api.post('/api/cloud/offers/dismiss', { gameId: offer.gameId, snapshotId: offer.snapshotId });
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      busy = '';
    }
  }
</script>

{#if $cloudOffers.length > 0}
  <div class="offer-wrap" transition:fly={{ y: -90, duration: 320 }}>
      {#each $cloudOffers as offer (key(offer))}
        {@const w = agoKey(offer.savedAt)}
        <div class="offer-card" class:diverged={offer.diverged} transition:fly={{ y: -20, duration: 200 }}>
          <div class="offer-icon"><CloudDownload size={19} /></div>
          <div class="offer-body">
            <div class="offer-title">
              {#each segments($t('cloudOffer.title'), { device: offer.deviceName, game: offer.gameName }, ['device', 'game']) as part}{#if part.bold}<strong>{part.text}</strong>{:else}{part.text}{/if}{/each}
            </div>
            <div class="offer-sub">
              {$t('cloudOffer.sub', { when: w.text ?? $t(w.key, w.params), place: where[offer.provider] ?? $t('cloudOffer.where.cloud') })}
            </div>
          {#if offer.diverged}
            <!-- Not "since the two last matched": two devices meeting through
                 the cloud for the first time never matched at all, and that
                 is the commonest way to see this card. -->
            <div class="offer-warn">
              {$t('cloudOffer.diverged', { device: offer.deviceName })}
            </div>
          {/if}
        </div>
        <div class="offer-actions">
          <button class="btn small" disabled={!!busy} on:click={() => later(offer)}>{$t('cloudOffer.notNow')}</button>
          <button class="btn small primary" disabled={!!busy} on:click={() => bring(offer)}>
            {busy === key(offer) ? $t('cloudOffer.bringing') : $t('cloudOffer.bring')}
          </button>
        </div>
      </div>
    {/each}
  </div>
{/if}

<style>
  /* Placed by App.svelte's notice stack. */
  .offer-wrap {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .offer-card {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 10px 14px;
    background: var(--bg-raised);
    border: 1px solid var(--accent);
    border-radius: var(--radius-lg);
    box-shadow: 0 12px 40px rgba(0, 0, 0, 0.55), 0 0 0 1px var(--accent-soft);
  }
  .offer-card.diverged {
    border-color: var(--warn);
  }
  .offer-icon {
    flex-shrink: 0;
    width: 36px;
    height: 36px;
    border-radius: calc(10px * var(--round, 1));
    display: grid;
    place-items: center;
    background: var(--accent-soft);
    color: var(--accent-text);
  }
  /* The buttons go under the text when a narrow window leaves the text
     too little room beside them. */
  .offer-card {
    flex-wrap: wrap;
    row-gap: 8px;
  }
  .offer-body {
    flex: 1 1 320px;
    min-width: 0;
  }
  .offer-title {
    font-size: var(--text-md);
  }
  .offer-sub {
    font-size: var(--text-xs);
    color: var(--text-faint);
    margin-top: 2px;
  }
  .offer-warn {
    font-size: var(--text-xs);
    color: var(--text-dim, var(--text-faint));
    margin-top: 6px;
  }
  /* Side by side, as in NewGamesBanner. */
  .offer-actions {
    display: flex;
    gap: 8px;
    margin-left: auto;
    flex-shrink: 0;
  }
</style>
