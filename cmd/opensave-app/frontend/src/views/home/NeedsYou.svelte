<script>
  // What needs you, at the top of the Library: the bell's own list
  // (lib/needsyou.js), each with the button that deals with it, so nothing
  // has to be opened to find out what it is about. The number beside the
  // heading is the one on the bell and in the sidebar. And the snapshots'
  // drive nearly full, which nothing else on screen would say.
  import { onDestroy } from 'svelte';
  import TriangleAlert from 'lucide-svelte/icons/triangle-alert';
  import Bell from 'lucide-svelte/icons/bell';
  import HardDrive from 'lucide-svelte/icons/hard-drive';
  import { navigate } from '../../lib/stores.js';
  import { needsYou, actionKey, act, putOff } from '../../lib/needsyou.js';
  import { canDismiss } from '../../lib/notifications.js';
  import { api } from '../../lib/api.js';
  import { fmtSize } from '../../lib/format.js';
  import { t } from '../../lib/i18n.js';
  import { collapse } from '../../lib/motion.js';
  import WaitingCover from '../../components/WaitingCover.svelte';

  // More than this and the games below would be pushed off the screen: the
  // rest are behind a button.
  const SHOWN = 4;
  let all = false;
  $: list = all || $needsYou.length <= SHOWN + 1 ? $needsYou : $needsYou.slice(0, SHOWN);

  // The one being dealt with, so a slow answer cannot be asked for twice.
  let busy = '';
  async function run(item, how) {
    if (busy) return;
    busy = item.id;
    try {
      await how(item);
    } finally {
      busy = '';
    }
  }

  // The drive the snapshots are kept on, when it is nearly full: a snapshot
  // that cannot be written is a save that is not backed up. Asked for now and
  // every few minutes.
  const LOW_SPACE = 1024 ** 3;
  let lowSpace = null;
  async function checkSpace() {
    try {
      const r = await api.get('/api/storage');
      lowSpace = r.freeKnown && r.freeBytes < LOW_SPACE ? r.freeBytes : null;
    } catch {
      lowSpace = null;
    }
  }
  checkSpace();
  const spaceTick = setInterval(checkSpace, 5 * 60_000);
  onDestroy(() => clearInterval(spaceTick));
</script>

{#if $needsYou.length > 0}
  <div class="room" transition:collapse>
  <section class="needs" aria-labelledby="needs-you">
    <header>
      {#if $needsYou.some((x) => x.tone === 'warn')}<TriangleAlert size={16} class="mark" />{:else}<Bell size={16} />{/if}
      <h2 id="needs-you">{$t('notifications.needsYou')}</h2>
      <span class="count">{$needsYou.length}</span>
      <span class="same">{$t('home.needs.sameList')}</span>
    </header>
    {#each list as item, i (item.id)}
      <div transition:collapse>
      <div class="row">
        <WaitingCover {item} />
        <div class="text">
          <div class="title">{item.title}</div>
          <div class="line">{item.line}</div>
        </div>
        <div class="acts">
          {#if canDismiss(item)}<button class="btn small ghost" disabled={busy === item.id} on:click={() => run(item, putOff)}>{$t('cloudOffer.notNow')}</button>{/if}
          <button class="btn small" class:primary={i === 0} disabled={busy === item.id} aria-label="{$t(actionKey(item))}: {item.title}" on:click={() => run(item, act)}>{$t(busy === item.id && item.kind === 'offer' ? 'cloudOffer.bringing' : actionKey(item))}</button>
        </div>
      </div>
      </div>
    {/each}
    {#if list.length < $needsYou.length}
      <button class="rest" on:click={() => (all = true)}>{$t('home.needs.showAll', { n: $needsYou.length })}</button>
    {/if}
  </section>
  </div>
{/if}
{#if lowSpace !== null}
  <div class="room" transition:collapse>
  <section class="strip" aria-label={$t('home.needs.spaceLabel')}>
    <HardDrive size={16} class="mark" />
    <span class="head">{$t('home.summary.lowSpace', { size: fmtSize(lowSpace) })}</span>
    <span class="grow"></span>
    <button class="btn small" on:click={() => navigate('settings', { tab: 'storage' })}>{$t('home.summary.seeSpace')}</button>
  </section>
  </div>
{/if}

<style>
  /* The room under each, inside what folds away, so that goes with it. */
  .room {
    padding-bottom: 20px;
  }
  /* Raised and a little see-through, over the cover behind the page. */
  .needs {
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    background: color-mix(in srgb, var(--bg-raised) 90%, transparent);
  }
  header {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 12px 16px;
    color: var(--text-dim);
  }
  header :global(svg) {
    flex-shrink: 0;
  }
  .needs :global(.mark),
  .strip :global(.mark) {
    color: var(--warn);
    flex-shrink: 0;
  }
  h2 {
    font-size: var(--text-base);
    font-weight: 600;
    color: var(--text);
  }
  .count {
    font-size: var(--text-sm);
    font-variant-numeric: tabular-nums;
    color: var(--text-faint);
  }
  .same {
    margin-left: auto;
    font-size: var(--text-sm);
    color: var(--text-faint);
  }
  .row {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 12px 16px;
    border-top: 1px solid var(--border);
  }
  .text {
    flex: 1;
    min-width: 0;
  }
  .title {
    font-size: var(--text-base);
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .line {
    margin-top: 2px;
    font-size: var(--text-md);
    line-height: 1.45;
    color: var(--text-dim);
    overflow-wrap: anywhere;
  }
  .acts {
    display: flex;
    gap: 8px;
    flex-shrink: 0;
  }
  .acts .btn {
    height: 30px;
    padding: 0 12px;
  }
  .rest {
    width: 100%;
    padding: 10px 16px;
    border: 0;
    border-top: 1px solid var(--border);
    border-radius: 0 0 var(--radius-lg) var(--radius-lg);
    background: transparent;
    color: var(--text-dim);
    font: inherit;
    font-size: var(--text-sm);
    font-weight: 600;
    cursor: pointer;
    transition: color 0.15s, background 0.15s;
  }
  .rest:hover {
    color: var(--text);
    background: var(--bg-hover);
  }
  /* In a narrow window the buttons go under the words, in line with them. */
  @container app (max-width: 720px) {
    .same {
      display: none;
    }
    .row {
      flex-wrap: wrap;
    }
    .text {
      flex-basis: calc(100% - 50px);
    }
    .acts {
      margin-left: 50px;
    }
  }
  .strip {
    display: flex;
    align-items: center;
    gap: 12px;
    min-height: 48px;
    padding: 6px 8px 6px 16px;
    border-radius: var(--radius-lg);
    background: rgba(var(--warn-rgb), 0.08);
    border: 1px solid rgba(var(--warn-rgb), 0.3);
    flex-wrap: wrap;
  }
  .head {
    font-weight: 600;
  }
  .grow {
    flex: 1;
  }
</style>
