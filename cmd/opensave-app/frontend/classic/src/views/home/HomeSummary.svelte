<script>
  // One sentence about the whole library, with the facts behind it beside it,
  // where three large counters used to be. Two of those counters — devices
  // online and syncs running — read 0 nearly all the time, which said
  // nothing, and none of them said the thing a person opens the app to
  // check: are my saves safe, and is anything waiting on me.
  //
  // The state is carried by an icon, not a coloured stripe and a dot: the
  // stripe and dot said "status" without saying which, and the same green dot
  // then repeated on every card below.
  import { onDestroy } from 'svelte';
  import Save from 'lucide-svelte/icons/save';
  import TriangleAlert from 'lucide-svelte/icons/triangle-alert';
  import RefreshCw from 'lucide-svelte/icons/refresh-cw';
  import CircleDashed from 'lucide-svelte/icons/circle-dashed';
  import CirclePause from 'lucide-svelte/icons/circle-pause';
  import ChevronRight from 'lucide-svelte/icons/chevron-right';
  import { peers, settings, navigate, syncPause } from '../../lib/stores.js';
  import { pauseLength, resumeSync } from '../../lib/syncpause.js';
  import { providerById } from '../../lib/cloudproviders.js';
  import { librarySummary, latestSnapshotAt } from '../../lib/gamestatus.js';
  import { spaceUsed } from '../../lib/overview.js';
  import { fmtSize } from '../../lib/format.js';
  import { api } from '../../lib/api.js';
  import { timeAgoParts } from '../../lib/timeago.js';
  import { libraryView } from '../../lib/libraryview.js';
  import { t, dateLocale } from '../../lib/i18n.js';
  import RecentActivity from './RecentActivity.svelte';

  // timeAgo's facts as a catalog key and its params, ready for $t.
  const agoKey = (at, now = Date.now()) => {
    const p = timeAgoParts(at, now);
    if (p.kind === 'invalid') return { text: p.text };
    const { kind, ...params } = p;
    return { key: 'timeAgo.' + kind, params };
  };

  /** [{game, status}] for every tracked game, from the library. */
  export let rows = [];

  let now = Date.now();
  const tick = setInterval(() => (now = Date.now()), 30_000);
  onDestroy(() => clearInterval(tick));

  // The drive the snapshots are kept on, when it is nearly full: a snapshot
  // that cannot be written is a save that is not backed up, and nothing else
  // on screen would say why. Asked for now and every few minutes.
  const LOW_SPACE = 1024 ** 3;
  let lowSpace = null;
  // What older snapshots sharing their unchanged files saves, as of the last
  // look: taken off the space used, which is otherwise the snapshots' own
  // sizes added up as they arrive.
  let sharedSaving = 0;
  async function checkSpace() {
    try {
      const r = await api.get('/api/storage');
      lowSpace = r.freeKnown && r.freeBytes < LOW_SPACE ? r.freeBytes : null;
      sharedSaving = r.diskBytes > 0 ? Math.max(0, r.totalBytes - r.diskBytes) : 0;
    } catch {
      lowSpace = null;
    }
  }
  checkSpace();
  const spaceTick = setInterval(checkSpace, 5 * 60_000);
  onDestroy(() => clearInterval(spaceTick));

  const ICONS = { ok: Save, warn: TriangleAlert, busy: RefreshCw, muted: CircleDashed };

  $: summary = librarySummary(rows);

  // The headline's wording is built in lib/gamestatus.js, in English; the
  // same cases, in the same order, are mapped here to translated sentences.
  const by = (state) => rows.filter((r) => r.status.state === state);
  function headlineFor() {
    const missing = by('missing');
    const emptied = by('emptied');
    const conflict = by('conflict');
    const syncing = by('syncing');
    const failed = by('error');
    // From the snapshots, not the state — see librarySummary.
    const empty = rows.filter((r) => latestSnapshotAt(r.game) === null);
    const damaged = rows.flatMap((r) =>
      Object.values(r.game.branches ?? {}).flatMap((b) => (b.snapshots ?? []).filter((s) => s.problem).map(() => r.game))
    );
    const paused = by('paused');
    if (missing.length > 0)
      return missing.length === 1
        ? { key: 'home.summaryLine.missingOne', params: { name: missing[0].game.name } }
        : { key: 'home.summaryLine.missingMany', params: { count: missing.length } };
    if (emptied.length > 0)
      return emptied.length === 1
        ? { key: 'home.summaryLine.emptiedOne', params: { name: emptied[0].game.name } }
        : { key: 'home.summaryLine.emptiedMany', params: { count: emptied.length } };
    if (conflict.length > 0)
      return conflict.length === 1
        ? conflict[0].status.there
          ? conflict[0].status.there.length > 1
            ? { key: 'notifications.waiting.thereMany', params: { game: conflict[0].game.name, n: conflict[0].status.there.length } }
            : { key: 'notifications.waiting.there', params: { game: conflict[0].game.name, device: conflict[0].status.there[0] } }
          : { key: 'home.summaryLine.conflictOne', params: { name: conflict[0].game.name } }
        : { key: 'home.summaryLine.conflictMany', params: { count: conflict.length } };
    if (syncing.length > 0)
      return syncing.length === 1
        ? { key: 'home.summaryLine.syncingOne', params: { name: syncing[0].game.name } }
        : { key: 'home.summaryLine.syncingMany', params: { count: syncing.length } };
    if (failed.length > 0) {
      const again = failed.filter((r) => !r.status.refused);
      if (again.length === 1) return { key: 'home.summaryLine.failedOne', params: { name: again[0].game.name } };
      if (again.length > 1) return { key: 'home.summaryLine.failedMany', params: { count: again.length } };
      return failed.length === 1
        ? { key: 'home.summaryLine.refusedOne', params: { name: failed[0].game.name } }
        : { key: 'home.summaryLine.refusedMany', params: { count: failed.length } };
    }
    if (damaged.length > 0)
      return damaged.length === 1
        ? { key: 'home.summaryLine.damagedOne', params: { name: damaged[0].name } }
        : { key: 'home.summaryLine.damagedMany', params: { count: damaged.length } };
    if (empty.length > 0)
      return empty.length === 1
        ? { key: 'home.summaryLine.emptyOne', params: { count: empty.length } }
        : { key: 'home.summaryLine.emptyMany', params: { count: empty.length } };
    if (paused.length > 0)
      return paused.length === 1
        ? { key: 'home.summaryLine.pausedOne', params: { count: paused.length } }
        : { key: 'home.summaryLine.pausedMany', params: { count: paused.length } };
    return rows.length === 1
      ? { key: 'home.summaryLine.backedUpOne', params: {} }
      : { key: 'home.summaryLine.backedUpMany', params: { count: rows.length } };
  }
  $: headline = headlineFor(rows);
  // The pause's countdown starts from the moment it changes.
  $: if ($syncPause) now = Date.now();
  // A pause outranks the quiet states, not a decision waiting or a sync in
  // flight: those still need seeing while it lasts.
  $: paused = $syncPause.paused;
  $: quiet = summary.tone === 'ok' || summary.tone === 'muted';
  $: tone = lowSpace !== null && quiet ? 'warn' : paused && quiet ? 'paused' : summary.tone;
  $: icon = tone === 'paused' ? CirclePause : tone === 'warn' ? TriangleAlert : ICONS[summary.tone];

  $: paired = Object.values($peers);
  $: online = paired.filter((p) => p.status === 'online');
  $: devices =
    paired.length === 0
      ? $t('home.summary.nonePaired')
      : paired.length === 1
        ? `${paired[0].name} · ${online.length ? $t('home.summary.online') : $t('home.summary.offline')}`
        : $t('home.summary.devicesOnline', { online: online.length, paired: paired.length });

  // Set up, not just switched on: a fresh install has backup on with no
  // folder chosen, which backs up nothing.
  $: cloudOn = !!$settings?.cloudSync?.ready;
  // The provider's name in the reader's language ("cloud.provider." keys;
  // see lib/cloudproviders.js for the ids).
  $: cloud = cloudOn
    ? ($settings?.cloudSync?.provider && providerById($settings.cloudSync.provider) ? $t('cloud.provider.' + $settings.cloudSync.provider) : $t('home.summary.cloudOn'))
    : $settings?.cloudSync?.enabled
      ? $t('home.summary.cloudNotSetUp')
      : $t('home.summary.cloudOff');

  $: space = spaceUsed(Object.fromEntries(rows.map((r) => [r.game.id, r.game])));

  $: newest = rows.reduce((best, r) => {
    const at = latestSnapshotAt(r.game);
    return at && (!best || at > best.at) ? { at, name: r.game.name } : best;
  }, null);
  $: newestAgo = newest ? agoKey(newest.at, now) : null;
</script>

<section class="summary tone-{tone}">
  <div class="state">
    <div class="state-icon" class:spin={tone === 'busy'}><svelte:component this={icon} size={20} strokeWidth={2} /></div>
    <div class="state-text">
      <p class="headline" role="status">{$t(headline.key, headline.params)}</p>
      {#if lowSpace !== null}
        <p class="detail warn">
          {$t('home.summary.lowSpace', { size: fmtSize(lowSpace) })}
          <button class="inline-link" on:click={() => navigate('settings', { tab: 'storage' })}>{$t('home.summary.seeSpace')}</button>
        </p>
      {/if}
      {#if paused}
        <p class="detail">{$t('home.summary.pausedDetail', { length: pauseLength($syncPause, now) })}</p>
      {/if}
    </div>
    {#if paused}
      <button class="btn small" on:click={resumeSync}>{$t('home.summary.resumeNow')}</button>
    {/if}
  </div>

  <div class="facts">
    <button class="fact link" on:click={() => navigate('devices')} title={$t('home.summary.devicesTitle')}>
      <span class="label">{$t('home.devices')}</span>
      <span class="value" class:quiet={paired.length === 0}><span class="v">{devices}</span><ChevronRight size={13} class="go" /></span>
    </button>
    <button class="fact link" on:click={() => navigate('cloud')} title={$t('home.summary.cloudBackupTitle')}>
      <span class="label">{$t('home.summary.cloudBackup')}</span>
      <span class="value" class:quiet={!cloudOn}><span class="v">{cloud}</span><ChevronRight size={13} class="go" /></span>
    </button>
    <div
      class="fact"
      title={newest ? $t('home.summary.lastSnapshotTitle', { name: newest.name, when: new Date(newest.at).toLocaleString(dateLocale()) }) : ''}
    >
      <span class="label">{$t('home.summary.lastSnapshot')}</span>
      <span class="value" class:quiet={!newest}><span class="v">{newestAgo ? (newestAgo.text ?? $t(newestAgo.key, newestAgo.params)) : $t('home.summary.noneYet')}</span></span>
    </div>
    <button
      class="fact link"
      on:click={() => navigate('settings', { tab: 'storage' })}
      title={sharedSaving > 0 ? $t('home.summary.sharedSavingTitle', { size: fmtSize(sharedSaving) }) : $t('home.summary.spaceUsedTitle')}
    >
      <span class="label">{$t('home.summary.spaceUsed')}</span>
      <span class="value"><span class="v">{fmtSize(Math.max(0, space - sharedSaving))}</span><ChevronRight size={13} class="go" /></span>
    </button>
  </div>

  {#if $libraryView.overview}
    <RecentActivity />
  {/if}
</section>

<style>
  .summary {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 14px 28px;
    background: var(--bg-raised);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    padding: 16px 18px;
  }

  .state {
    display: flex;
    align-items: center;
    gap: 14px;
    min-width: 0;
    flex: 1 1 320px;
  }
  .state-icon {
    --tint: var(--success-rgb);
    width: 40px;
    height: 40px;
    border-radius: 11px;
    display: grid;
    place-items: center;
    flex-shrink: 0;
    color: rgb(var(--tint));
    background: rgba(var(--tint), 0.12);
  }
  .tone-warn .state-icon,
  .tone-paused .state-icon {
    --tint: var(--warn-rgb);
  }
  .tone-busy .state-icon {
    --tint: var(--accent-rgb);
  }
  .tone-muted .state-icon {
    color: var(--text-dim);
    background: var(--bg-active);
  }
  .state-icon.spin :global(svg) {
    animation: spin 1.6s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .state-icon.spin :global(svg) {
      animation: none;
    }
  }
  .state-text {
    min-width: 0;
  }
  .headline {
    font-size: 1.05rem;
    font-weight: 600;
    letter-spacing: -0.005em;
    line-height: 1.3;
  }
  .detail {
    margin-top: 3px;
    font-size: 0.84rem;
    color: var(--text-dim);
  }
  .state .btn {
    flex-shrink: 0;
  }
  .detail.warn {
    color: var(--warn);
  }
  .inline-link {
    background: none;
    border: none;
    padding: 0;
    font: inherit;
    color: var(--text);
    text-decoration: underline;
    cursor: pointer;
  }

  .facts {
    display: flex;
    align-items: stretch;
    flex-wrap: wrap;
  }
  .fact {
    display: flex;
    flex-direction: column;
    gap: 3px;
    min-width: 0;
    padding: 6px 16px;
    border-left: 1px solid var(--border);
    text-align: left;
  }
  /* The row's ends sit on the card's edges, so the facts line up with the
     icon when they wrap below it in a narrow window. */
  .fact:first-child {
    border-left: none;
    padding-left: 0;
  }
  .fact:last-child {
    padding-right: 0;
  }
  .fact.link {
    background: none;
    border-top: none;
    border-right: none;
    border-bottom: none;
    border-radius: 0;
    font: inherit;
    color: inherit;
    cursor: pointer;
  }
  .label {
    font-size: 0.74rem;
    color: var(--text-faint);
  }
  .value {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    font-size: 0.9rem;
    font-weight: 500;
    color: var(--text);
    max-width: 220px;
  }
  .v {
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .value.quiet {
    color: var(--text-dim);
    font-weight: 400;
  }
  .value :global(.go) {
    flex-shrink: 0;
    color: var(--text-faint);
    opacity: 0;
    transform: translateX(-3px);
    transition:
      opacity 0.12s,
      transform 0.12s;
  }
  .fact.link:hover .value,
  .fact.link:focus-visible .value {
    color: var(--text);
  }
  .fact.link:hover :global(.go),
  .fact.link:focus-visible :global(.go) {
    opacity: 1;
    transform: none;
  }
</style>
