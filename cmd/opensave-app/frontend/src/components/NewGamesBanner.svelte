<script>
  // Games installed since the last look, with saves nothing is keeping yet.
  //
  // The save scan only ran when someone pressed the button, so a new game sat
  // untracked until they thought to — usually after losing something. The
  // daemon now scans in the background and says so here. It never tracks on
  // its own: Review opens the scan, where the person chooses.
  import { fly as flyIn } from 'svelte/transition';
  import { gated } from '../lib/motion.js';
  // Instant with animations off; see lib/motion.js.
  const fly = gated(flyIn);
  import { newGames, navigate, toast } from '../lib/stores.js';
  import { notifyPrefs } from '../lib/notifyprefs.js';
  import { api, coverURL } from '../lib/api.js';
  import { t, segments } from '../lib/i18n.js';
  import Gamepad2 from 'lucide-svelte/icons/gamepad-2';

  let busy = false;

  $: names = $newGames.map((g) => g.name);
  // The games themselves, by their covers: up to three, fanned.
  $: covers = $newGames.slice(0, 3).map((g) => ({ name: g.name, src: coverURL(g.appId, true, g.name) }));
  let broken = new Set();
  $: shown = names.slice(0, 3);
  $: more = names.length - shown.length;

  async function dismiss() {
    if (busy) return;
    busy = true;
    try {
      await api.post('/api/presets/new/dismiss', {});
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      busy = false;
    }
  }

  async function review() {
    // The scan lists them with everything else, so the card has done its job.
    navigate('home', { scan: Date.now() });
    await dismiss();
  }

  const list = (items, rest) => {
    const all = rest > 0 ? [...items, $t('newGames.more', { n: rest })] : items;
    if (all.length === 1) return all[0];
    return all.slice(0, -1).join($t('newGames.listSep')) + $t('newGames.listAnd') + all[all.length - 1];
  };
</script>

{#if $newGames.length > 0 && $notifyPrefs.newGames}
  <div class="new-card" transition:fly={{ y: -20, duration: 200 }}>
    <div class="new-art" aria-hidden="true" style="--n: {covers.length}">
      {#each covers as c, i (c.name)}
        <span class="art" style="--i: {i}">
          {#if c.src && !broken.has(c.src)}<img src={c.src} alt="" loading="lazy" on:error={() => (broken = new Set([...broken, c.src]))} />{:else}<Gamepad2 size={14} />{/if}
        </span>
      {/each}
    </div>
    <div class="new-body">
      <div class="new-title">
        {#if names.length === 1}
          {#each segments($t('newGames.titleOne'), { name: names[0] }, ['name']) as part}{#if part.bold}<strong>{part.text}</strong>{:else}{part.text}{/if}{/each}
        {:else}
          {#each segments($t('newGames.titleMany'), { count: names.length }, ['count']) as part}{#if part.bold}<strong>{part.text}</strong>{:else}{part.text}{/if}{/each}
        {/if}
      </div>
      <div class="new-sub">
        {#if names.length > 1}{list(shown, more)} · {/if}{$t('newGames.subNothing')}
      </div>
    </div>
    <div class="new-actions">
      <button class="btn small" disabled={busy} on:click={dismiss}>{$t('common.dismiss')}</button>
      <button class="btn small primary" disabled={busy} on:click={review}>{$t('newGames.review')}</button>
    </div>
  </div>
{/if}

<style>
  /* The same card as the update notice (UpdateNotice): raised, in the
     accent's outline, part of the page rather than floating over it. */
  .new-card {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 10px 10px 10px 14px;
    background: var(--bg-raised);
    border: 1px solid var(--accent);
    border-radius: var(--radius-lg);
    box-shadow:
      0 4px 14px rgba(0, 0, 0, 0.28),
      0 0 0 1px var(--accent-soft);
  }
  /* Covers overlapping a little, the first in front. */
  .new-art {
    flex-shrink: 0;
    position: relative;
    width: calc(28px + (var(--n) - 1) * 14px);
    height: 38px;
  }
  .art {
    position: absolute;
    top: 0;
    left: calc(var(--i) * 14px);
    z-index: calc(3 - var(--i));
    width: 28px;
    height: 38px;
    display: grid;
    place-items: center;
    border-radius: calc(5px * var(--round, 1));
    background: var(--accent-soft);
    color: var(--accent-text);
    box-shadow: 0 0 0 2px var(--bg-raised), 0 2px 6px rgba(0, 0, 0, 0.35);
    overflow: hidden;
  }
  .art img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  /* The buttons go under the text when a narrow window leaves the text
     too little room beside them. */
  .new-card {
    flex-wrap: wrap;
    row-gap: 8px;
  }
  .new-body {
    flex: 1 1 320px;
    min-width: 0;
  }
  .new-title {
    font-size: var(--text-md);
  }
  .new-sub {
    font-size: var(--text-xs);
    color: var(--text-faint);
    margin-top: 2px;
  }
  /* Side by side: stacked, the two buttons made the card twice the height
     of its text. */
  .new-actions {
    display: flex;
    gap: 8px;
    margin-left: auto;
    flex-shrink: 0;
  }
</style>
