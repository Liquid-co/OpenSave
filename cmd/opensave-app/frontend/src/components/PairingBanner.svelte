<script>
  import { onDestroy } from 'svelte';
  import { fly as flyIn } from 'svelte/transition';
  import { gated } from '../lib/motion.js';
  // Instant with animations off; see lib/motion.js.
  const fly = gated(flyIn);
  import { pairingRequests, toast } from '../lib/stores.js';
  import { api } from '../lib/api.js';
  import { demandAttention } from '../lib/notify.js';
  import { t, segments } from '../lib/i18n.js';
  import Monitor from 'lucide-svelte/icons/monitor';
  import Gamepad2 from 'lucide-svelte/icons/gamepad-2';
  import { isHandheld } from '../lib/devices.js';
  import CheckDigits from './ui/CheckDigits.svelte';
  import { get } from 'svelte/store';
  import { deckOn } from '../lib/decklayout.js';
  import { giveFocusBack } from '../lib/focusback.js';
  import { pairingRoom } from '../lib/dialogs.js';
  // On the Steam Deck the request takes the focus as it arrives, so A answers
  // it once the numbers match; nothing else on screen is reachable as fast.
  // Answered, it gives the focus back to where you were.
  const grab = (node) => {
    if (!get(deckOn)) return;
    const before = document.activeElement;
    setTimeout(() => node.isConnected && node.focus(), 350);
    return { destroy: () => setTimeout(() => giveFocusBack(before)) };
  };

  let busy = false;
  let seen = new Set(); // request ids we've already chimed for

  // React to newly-arrived requests: chime + surface the window so the
  // banner can't be missed when OpenSave is minimised or hidden to tray.
  $: onRequests($pairingRequests);
  function onRequests(list) {
    const fresh = list.filter((r) => !seen.has(r.peerId));
    if (fresh.length > 0) {
      const who = fresh[0].deviceName ?? $t('pairing.aDevice');
      // No toast: the card below says the same, and lay over it.
      demandAttention('pairing', { title: $t('pairing.wantsToPair', { device: who }), body: $t('pairing.openToAccept'), open: { view: 'devices', params: {} } });
    }
    seen = new Set(list.map((r) => r.peerId));
  }

  // The approval carries the numbers on screen, so a request replaced by a
  // newer one a moment ago is not approved unseen (409).
  const approve = (req) => act('/api/peers/approve', { peerId: req.peerId, checkCode: req.checkCode ?? '' }, $t('pairing.pairedWith', { device: req.deviceName }));
  const reject = (req) => act('/api/peers/reject', { peerId: req.peerId }, null);

  async function act(path, body, okMsg) {
    if (busy) return;
    busy = true;
    try {
      await api.post(path, body);
      if (okMsg) toast(okMsg, 'success');
    } catch (e) {
      toast(e.status === 409 ? $t('pairing.checkChanged') : e.message, 'error');
    } finally {
      busy = false;
    }
  }
  const who = (req) => req.deviceName ?? $t('pairing.aDevice');

  // Toasts that are at the top too hang below it (lib/dialogs.js).
  let height = 0;
  $: pairingRoom.set($pairingRequests.length > 0 && height ? height + 8 : 0);
  onDestroy(() => pairingRoom.set(0));
</script>

{#if $pairingRequests.length > 0}
  <!-- In: down from the top, there from its first frame. Out: back up,
       fading as it goes. -->
  <div class="pair-wrap" bind:offsetHeight={height} in:fly={{ y: -90, duration: 320, opacity: 1 }} out:fly={{ y: -90, duration: 220 }}>
    {#each $pairingRequests as req (req.peerId)}
      <div class="pair-card" role="alertdialog" aria-labelledby="pair-{req.peerId}" in:fly={{ y: -20, duration: 200, opacity: 1 }} out:fly={{ y: -20, duration: 180 }}>
        <div class="pair-main">
          <!-- What is asking, by the same tile the Devices page shows it with. -->
          <div class="pair-icon"><svelte:component this={isHandheld(req.deviceType) ? Gamepad2 : Monitor} size={20} /></div>
          <div class="pair-body">
            <div class="pair-title" id="pair-{req.peerId}">
              {#each segments($t('pairing.wantsToPair'), { device: who(req) }, ['device']) as part}{#if part.bold}<strong>{part.text}</strong>{:else}{part.text}{/if}{/each}
            </div>
            <div class="pair-sub">{req.isWan ? $t('pairing.subInternet') : $t('pairing.subFrom', { address: req.address })}</div>
          </div>
        </div>
        {#if req.checkCode}
          <div class="pair-check">
            <CheckDigits code={req.checkCode} size="md" />
            <p>{$t('pairing.checkMatch', { device: who(req) })}</p>
          </div>
        {:else if req.checks}
          <div class="pair-check quiet"><p>{$t('pairing.checkPending')}</p></div>
        {:else if !req.isWan}
          <div class="pair-check quiet"><p>{$t('pairing.noCheck', { device: who(req) })}</p></div>
        {/if}
        <!-- Under what they answer, so the words above have the card's whole
             width: beside them they were cut off mid-sentence. -->
        <div class="pair-actions">
          <button class="btn" disabled={busy} on:click={() => reject(req)}>{$t('pairing.ignore')}</button>
          <button class="btn primary" use:grab disabled={busy} on:click={() => approve(req)}>{$t('pairing.approve')}</button>
        </div>
      </div>
    {/each}
  </div>
{/if}

<style>
  .pair-wrap {
    position: fixed;
    top: calc(var(--titlebar-h) + 10px);
    left: 50%;
    transform: translateX(-50%);
    z-index: 120;
    display: flex;
    flex-direction: column;
    gap: 8px;
    width: min(480px, calc(100 * var(--vw) - 40px));
  }
  .pair-card {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 16px 16px 14px;
    background: var(--bg-raised);
    border: 1px solid var(--accent);
    border-radius: calc(18px * var(--round, 1));
    /* Still, no pulse: the outline, the chime and the window coming to the
       front already say someone is asking. */
    box-shadow: 0 12px 40px rgba(0, 0, 0, 0.55);
  }
  .pair-main {
    display: flex;
    align-items: center;
    gap: 14px;
  }
  .pair-check {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 12px 14px;
    border-radius: calc(12px * var(--round, 1));
    background: var(--bg);
    border: 1px solid var(--border);
  }
  .pair-check p {
    font-size: var(--text-md);
    color: var(--text-dim);
    line-height: 1.4;
  }
  .pair-check.quiet {
    padding: 8px 12px;
  }
  .pair-check.quiet p {
    font-size: var(--text-sm);
    color: var(--text-faint);
  }
  .pair-icon {
    flex-shrink: 0;
    width: 40px;
    height: 40px;
    border-radius: calc(12px * var(--round, 1));
    display: grid;
    place-items: center;
    background: var(--accent-soft);
    color: var(--accent-text);
  }
  .pair-body {
    flex: 1;
    min-width: 0;
  }
  .pair-title {
    font-size: var(--text-base);
    line-height: 1.3;
  }
  .pair-sub {
    font-size: var(--text-sm);
    color: var(--text-faint);
    margin-top: 3px;
    line-height: 1.4;
  }
  .pair-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
  :global([data-deck='on']) .pair-wrap {
    top: 70px;
    width: min(620px, calc(100 * var(--vw) - 40px));
  }
</style>
