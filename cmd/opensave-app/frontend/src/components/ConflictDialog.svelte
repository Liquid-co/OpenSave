<script>
  // A save that changed on two devices at once (ConflictV4): which one to
  // carry on from. One question, two choices, and beside each only what the
  // records say: play since the last sync, when each last played, what only
  // it has, its size, and every file that differs. Nothing is picked for you,
  // and the button says exactly what happens. The save not chosen is never
  // deleted, and the dialog says where it goes.
  //
  // It opens when you choose to answer it: from Needs you, the game's page,
  // the toast or the desktop notification (navigate('conflict', …)). Several
  // conflicts at once used to open as one dialog after another, each in the
  // way until put off. Closing it is deciding later: the game waits in Needs
  // you, and nothing of it syncs with that device until then.
  //
  // The same dialog answers a game's other save locations. Those have no
  // Keep both: it puts the other copy on a branch, and branches belong to the
  // whole game, not to one of its folders.
  import { tick } from 'svelte';
  import { holdsDialog } from '../lib/dialogs.js';
  import { dialogOut } from '../lib/motion.js';
  import { backdropClose } from '../lib/backdrop.js';
  import { conflicts, locationConflicts, conflictOpen, resolveToastKey, games, peers, settings, toast, navigate } from '../lib/stores.js';
  import { api, gameCover } from '../lib/api.js';
  import { demandAttention } from '../lib/notify.js';
  import { t } from '../lib/i18n.js';
  import { fmtSize, playLength } from '../lib/format.js';
  import { whenLabel } from '../lib/snapshots.js';
  import { isHandheld } from '../lib/devices.js';
  import { deviceSlots } from '../lib/activityview.js';
  import { conflictTags, clockNote, playStrip, fileSides, choiceOutcome } from '../lib/conflictview.js';
  import CoverImage from './CoverImage.svelte';
  import DefaultCover from './ui/DefaultCover.svelte';
  import Chevron from './ui/Chevron.svelte';
  import X from 'lucide-svelte/icons/x';
  import Monitor from 'lucide-svelte/icons/monitor';
  import Gamepad2 from 'lucide-svelte/icons/gamepad-2';
  import ShieldCheck from 'lucide-svelte/icons/shield-check';
  import Clock from 'lucide-svelte/icons/clock';
  import GitBranch from 'lucide-svelte/icons/git-branch';

  // ── Which conflict is open ──
  const keyOf = (c) => (c ? `${c.gameId}\u0000${c.root ?? ''}` : '');
  $: open = $conflictOpen;
  $: entry = findEntry(open, $conflicts, $locationConflicts);
  function findEntry(want, all, locs) {
    if (!want?.gameId) return null;
    if (want.root) {
      const c = (locs ?? []).find((l) => l.gameId === want.gameId && l.root === want.root);
      return c ? { kind: 'location', gameId: c.gameId, root: c.root, data: c } : null;
    }
    const c = all?.[want.gameId];
    if (c) return { kind: 'game', gameId: want.gameId, root: '', data: c };
    // Asked for a game whose only conflict is in one of its other locations.
    const loc = (locs ?? []).find((l) => l.gameId === want.gameId);
    return loc ? { kind: 'location', gameId: loc.gameId, root: loc.root, data: loc } : null;
  }
  // Answered elsewhere (here from the CLI, or gone with the device): the
  // dialog has nothing left to ask, so it goes.
  $: if (open && !entry && settled) conflictOpen.set(null);
  // conflicts arrive with the first state; until then an empty list is not
  // an answer.
  $: settled = $games && Object.keys($games).length > 0;

  const close = () => conflictOpen.set(null);

  $: game = entry ? $games[entry.gameId] : null;
  $: gameName = game?.name ?? entry?.gameId ?? '';
  $: c = entry?.data;
  $: peerId = c?.peer?.ID ?? c?.peer?.id ?? '';
  $: peerName = c?.peer?.Name ?? c?.peer?.name ?? $t('conflict.otherDevice');
  $: peerType = $peers[peerId]?.deviceType;
  $: slots = deviceSlots($settings?.deviceName ?? '', Object.values($peers ?? {}));
  $: hereColour = `var(--device-${slots.get($settings?.deviceName ?? '') ?? 0}, var(--device-other))`;
  $: peerColour = `var(--device-${slots.get(peerName) ?? 5}, var(--device-other))`;
  $: hereIcon = isHandheld($settings?.deviceType) ? Gamepad2 : Monitor;
  $: peerIcon = isHandheld(peerType) ? Gamepad2 : Monitor;

  // ── The choice ──
  // Nothing is picked for you. A new conflict starts with no choice made.
  let choice = null;
  let shownKey = '';
  $: if (keyOf(entry) !== shownKey) {
    shownKey = keyOf(entry);
    choice = null;
    facts = null;
    showFiles = true;
    if (entry) loadFacts(entry, peerId);
  }

  // ── What the records say ──
  let facts = null;
  let factsFor = '';
  async function loadFacts(e, peer) {
    const key = keyOf(e);
    factsFor = key;
    const q = new URLSearchParams({ peer });
    if (e.root) q.set('root', e.root);
    try {
      const f = await api.get(`/api/games/${encodeURIComponent(e.gameId)}/conflict-facts?${q}`);
      if (factsFor === key) facts = f;
    } catch {
      // Without them each play fact says Not recorded, which is true of what
      // this dialog knows.
      if (factsFor === key) facts = { here: {}, peer: {}, lastSyncedMs: 0, sharedBefore: [] };
    }
  }
  $: loading = !!entry && !facts;
  $: tags = conflictTags(facts);
  $: clock = clockNote(facts);
  $: strip = playStrip(facts);
  $: shared = new Set(facts?.sharedBefore ?? []);
  $: neverSynced = !!facts && !facts.lastSyncedMs;

  // ── The files ──
  $: diffFiles = c?.diffFiles ?? [];
  $: diffTotal = c?.diffTotal ?? diffFiles.length;
  $: onlyLocal = c?.onlyLocalTotal ?? diffFiles.filter((d) => d.status === 'only-local').length;
  $: onlyRemote = c?.onlyRemoteTotal ?? diffFiles.filter((d) => d.status === 'only-remote').length;
  let showFiles = true;
  const isFolder = (d) => (d.localSize ?? -1) < 0 && (d.remoteSize ?? -1) < 0;
  // Each takes what it reads as arguments, so the template redraws when the
  // facts arrive: a function that only reads them from around it does not.
  function cell(d, side, f, sharedPaths) {
    const sides = fileSides(d, sharedPaths, !!f?.lineageKnown);
    const what = sides[side];
    const ms = side === 'local' ? d.localMtimeMs : d.remoteMtimeMs;
    const size = side === 'local' ? d.localSize : d.remoteSize;
    if (what === 'absent') return { text: $t('conflictDialog.cellAbsent'), faint: true };
    if (what === 'removed') return { text: $t('conflictDialog.cellRemoved'), faint: true };
    if (isFolder(d)) return { text: $t('conflictDialog.cellFolder') };
    const when = ms ? whenLabel(ms) : '';
    if (what === 'new') return { text: when ? $t('conflictDialog.cellNew', { time: when }) : $t('conflictDialog.cellNoTime') };
    const parts = [when, size >= 0 ? fmtSize(size) : ''].filter(Boolean);
    return { text: parts.join(' · ') || $t('conflictDialog.cellNoTime') };
  }

  // ── Facts per side ──
  function playFacts(f, side) {
    if (!f) return null;
    return side === 'local' ? f.here ?? {} : f.peer ?? {};
  }
  function sizeOf(stats) {
    if (stats?.files === 0) return $t('conflictDialog.empty');
    return typeof stats?.totalBytes === 'number' ? fmtSize(stats.totalBytes) : '—';
  }
  function stripLabel(name, p) {
    const played = p?.recorded
      ? $t('conflictDialog.stripPlayed', { length: playLength(p.playedMs), when: p.playingNow ? $t('conflictDialog.playingNow') : whenLabel(p.lastPlayedMs) })
      : $t('conflictDialog.stripNone');
    return $t('conflictDialog.stripAria', { device: name, played });
  }
  const pct = (x) => (x * 100).toFixed(3) + '%';

  // ── What a choice does ──
  $: outcome = choiceOutcome(choice, c);
  $: note = !choice
    ? $t('conflictDialog.notePick')
    : entry?.kind === 'location'
      ? choice === 'local'
        ? $t('conflictDialog.noteLocationLocal', { root: entry.root, peer: peerName })
        : $t('conflictDialog.noteLocationRemote', { root: entry.root, game: gameName })
      : choice === 'local'
        ? $t('conflictDialog.noteLocal', { peer: peerName, game: gameName })
        : outcome?.removes > 0
          ? $t('conflictDialog.noteRemoteRemoves', { n: outcome.removes, game: gameName })
          : $t('conflictDialog.noteRemote', { game: gameName });
  $: primaryText = !choice
    ? $t('conflictDialog.pickFirst')
    : choice === 'local'
      ? $t('conflictDialog.continueLocal')
      : $t('conflictDialog.continueRemote', { peer: peerName });

  let busy = false;
  async function resolve(which) {
    const how = choiceOutcome(which, c);
    if (!entry || !how || busy) return;
    busy = true;
    const e = entry;
    try {
      if (e.kind === 'location') {
        await api.post(`/api/games/${encodeURIComponent(e.gameId)}/resolve-location-conflict`, {
          peerId,
          root: e.root,
          resolution: how.resolution
        });
      } else {
        await api.post(`/api/games/${encodeURIComponent(e.gameId)}/resolve-conflict`, { peerId, resolution: how.resolution });
      }
      // The answer runs in the background (a pull can take a while); what it
      // came to arrives as its own toast (stores.js).
      if (how.resolution === 'keep-remote') {
        toast($t('conflictDialog.applying', { peer: peerName, game: gameName }), 'progress', {
          game: game ?? undefined,
          key: resolveToastKey(e.gameId, e.root)
        });
      }
      close();
    } catch (err) {
      toast(err.message, 'error');
    } finally {
      busy = false;
    }
  }

  // ── Telling you one is waiting ──
  // Once each: a chime and the window brought up (as a pairing request is),
  // the desktop notification when OpenSave is not in front, and a toast with
  // Review. Then it waits in Needs you.
  let seen = null;
  $: announce($conflicts, $locationConflicts, settled);
  function announce(all, locs, ready) {
    if (!ready) return;
    const now = [
      ...Object.entries(all ?? {}).map(([gameId, v]) => ({ gameId, root: '', peer: v.peer })),
      ...(locs ?? []).map((l) => ({ gameId: l.gameId, root: l.root, peer: l.peer }))
    ];
    const keys = new Set(now.map(keyOf));
    if (seen === null) {
      // Those already waiting when the app opened are in Needs you; the
      // first state is not news.
      seen = keys;
      return;
    }
    const fresh = now.filter((x) => !seen.has(keyOf(x)));
    seen = keys;
    for (const x of fresh) {
      const g = $games[x.gameId];
      const name = g?.name ?? $t('conflict.aGame');
      const peer = x.peer?.Name ?? x.peer?.name ?? $t('conflict.otherDevice');
      const detail = x.root ? $t('conflictDialog.attentionLocation', { root: x.root, peer }) : $t('conflictDialog.attentionDetail', { peer });
      const params = x.root ? { gameId: x.gameId, root: x.root } : { gameId: x.gameId };
      demandAttention('conflicts', { title: $t('conflictDialog.attention', { game: name }), body: detail, game: g, open: { view: 'conflict', params } });
      toast(detail, 'warning', {
        key: `conflict:${keyOf(x)}`,
        game: g ?? undefined,
        title: $t('conflictDialog.attention', { game: name }),
        detail,
        action: { label: $t('conflictDialog.review'), run: () => navigate('conflict', params) }
      });
    }
  }

  // Focus comes into the dialog as it opens, so Escape and the arrows work
  // straight away and a screen reader is told where it is.
  let panel;
  $: if (entry && panel) focusPanel();
  async function focusPanel() {
    await tick();
    if (panel && !panel.contains(document.activeElement)) panel.focus();
  }
  function onKey(e) {
    if (e.key === 'Escape') {
      e.stopPropagation();
      close();
    }
  }
</script>

{#if entry && c}
  <div class="overlay" out:dialogOut|global use:backdropClose={close} on:keydown={onKey} role="presentation">
    <section
      class="panel"
      bind:this={panel}
      tabindex="-1"
      role="dialog"
      aria-modal="true"
      aria-labelledby="conflict-q"
      aria-describedby="conflict-why"
      use:holdsDialog
    >
      <header class="head">
        <span class="cover" aria-hidden="true">
          <DefaultCover name={gameName} />
          {#if game}<CoverImage src={gameCover(game, true)} alt="" />{/if}
        </span>
        <div class="titles">
          <div class="game">{gameName}</div>
          <h2 id="conflict-q">
            {entry.kind === 'location'
              ? $t('conflictDialog.questionLocation', { root: entry.root, game: gameName })
              : $t('conflictDialog.question', { game: gameName })}
          </h2>
          <p id="conflict-why" class="why">
            {entry.kind === 'location'
              ? $t('conflictDialog.whyLocation', { root: entry.root })
              : neverSynced
                ? $t('conflictDialog.whyNever')
                : $t('conflictDialog.why')}
          </p>
        </div>
        <button class="shut" on:click={close} title={$t('conflictDialog.decideLater')} aria-label={$t('conflictDialog.decideLater')}><X size={18} /></button>
      </header>

      <div class="body">
        <!-- Play since the last sync, each device on its own lane. -->
        <div class="since">
          <div class="since-head">
            <span class="since-title">{neverSynced ? $t('conflictDialog.recorded') : $t('conflictDialog.since')}</span>
            <span class="cap">
              {#if loading}{$t('conflictDialog.checking')}{:else if neverSynced}{$t('conflictDialog.neverSynced')}{:else if facts?.lastSyncedMs}{whenLabel(facts.lastSyncedMs)}{/if}
            </span>
          </div>
          <div class="lanes" role="img" aria-label="{stripLabel($t('conflictDialog.thisDevice'), facts?.here)} {stripLabel(peerName, facts?.peer)}">
            <span class="lane-name">{$t('conflictDialog.thisDevice')}</span>
            <div class="lane" class:pending={loading}>
              {#each strip?.local ?? [] as s}
                <span class="run" style="left: {pct(s.left)}; width: max(4px, {pct(s.width)}); background: {hereColour}"></span>
              {/each}
            </div>
            <span class="lane-name" title={peerName}>{peerName}</span>
            <div class="lane" class:pending={loading}>
              {#each strip?.remote ?? [] as s}
                <span class="run" style="left: {pct(s.left)}; width: max(4px, {pct(s.width)}); background: {peerColour}"></span>
              {/each}
            </div>
            <span></span>
            <div class="axis" aria-hidden="true">
              <span>{strip ? whenLabel(strip.from) : ''}</span>
              <span>{$t('conflictDialog.now')}</span>
            </div>
          </div>
          {#if clock}
            <p class="clock"><Clock size={14} />{$t(clock.ahead ? 'conflictDialog.clockAhead' : 'conflictDialog.clockBehind', { device: peerName, n: clock.minutes })}</p>
          {/if}
        </div>

        <fieldset class="picks">
          <legend class="sr-only">{$t('conflictDialog.legend')}</legend>
          {#each ['local', 'remote'] as side}
            {@const p = playFacts(facts, side)}
            {@const stats = side === 'local' ? c.localStats : c.remoteStats}
            {@const only = side === 'local' ? onlyLocal : onlyRemote}
            <label class="pick" class:on={choice === side}>
              <input type="radio" name="conflict-keep" value={side} bind:group={choice} disabled={busy} />
              <div class="ph">
                <span class="radio" aria-hidden="true"></span>
                <span class="dev" style="color: {side === 'local' ? hereColour : peerColour}"><svelte:component this={side === 'local' ? hereIcon : peerIcon} size={18} /></span>
                <span class="who">{side === 'local' ? $t('conflictDialog.thisDevice') : peerName}</span>
                <span class="tags">
                  {#each tags[side] as tag}
                    <span class="tag" style="--tone: {side === 'local' ? hereColour : peerColour}">{tag === 'most' ? $t('conflictDialog.tagMost') : $t('conflictDialog.tagRecent')}</span>
                  {/each}
                </span>
              </div>
              <dl class="facts">
                <dt>{neverSynced ? $t('conflictDialog.played') : $t('conflictDialog.playedSince')}</dt>
                <dd class="big">
                  {#if !p}<span class="wait">{$t('conflictDialog.checking')}</span>
                  {:else if p.recorded}{playLength(p.playedMs)}
                  {:else}<span class="unknown" title={$t('conflictDialog.notRecordedTitle')}>{$t('conflictDialog.notRecorded')}</span>{/if}
                </dd>
                <dt>{$t('conflictDialog.lastPlayed')}</dt>
                <dd>
                  {#if !p}<span class="wait">{$t('conflictDialog.checking')}</span>
                  {:else if p.playingNow}{$t('conflictDialog.playingNow')}
                  {:else if p.recorded}{whenLabel(p.lastPlayedMs)}
                  {:else}<span class="unknown" title={$t('conflictDialog.notRecordedTitle')}>{$t('conflictDialog.notRecorded')}</span>{/if}
                </dd>
                {#if only > 0}
                  <dt>{$t('conflictDialog.onlyOn')}</dt>
                  <dd>{$t('conflictDialog.files', { n: only })}</dd>
                {/if}
                <dt>{$t('conflictDialog.saveSize')}</dt>
                <dd title={typeof stats?.files === 'number' ? $t('conflictDialog.files', { n: stats.files }) : ''}>{sizeOf(stats)}</dd>
              </dl>
            </label>
          {/each}
        </fieldset>

        {#if diffFiles.length > 0}
          <div class="files">
            <button class="files-head" aria-expanded={showFiles} on:click={() => (showFiles = !showFiles)}>
              <Chevron open={showFiles} />
              <span class="files-title">{$t('conflictDialog.filesTitle')}</span>
              <span class="cap">
                {$t('conflictDialog.filesCount', { n: diffTotal })}{#if diffTotal > diffFiles.length}. {$t('conflictDialog.filesCapped', { shown: diffFiles.length, total: diffTotal })}{/if}
              </span>
            </button>
            {#if showFiles}
              <div class="table-wrap">
                <table>
                  <thead>
                    <tr><th scope="col">{$t('conflictDialog.colFile')}</th><th scope="col">{$t('conflictDialog.thisDevice')}</th><th scope="col">{peerName}</th></tr>
                  </thead>
                  <tbody>
                    {#each diffFiles as d (d.path)}
                      {@const l = cell(d, 'local', facts, shared)}
                      {@const r = cell(d, 'remote', facts, shared)}
                      <tr>
                        <td class="path" title={d.path}>{d.path}</td>
                        <td class:faint={l.faint}>{l.text}</td>
                        <td class:faint={r.faint}>{r.text}</td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            {/if}
          </div>
        {/if}
      </div>

      <footer class="foot">
        <span class="note" class:danger={choice === 'remote' && outcome?.many}>
          <ShieldCheck size={18} />
          <span>{note}</span>
        </span>
        <div class="actions">
          <button class="btn ghost" on:click={close} title={$t('conflictDialog.decideLaterTitle', { peer: peerName })}>{$t('conflictDialog.decideLater')}</button>
          {#if entry.kind === 'game'}
            <button class="btn" disabled={busy} on:click={() => resolve('both')} title={$t('conflictDialog.keepBothTitle', { peer: peerName })}>
              <GitBranch size={15} />{$t('conflictDialog.keepBoth')}
            </button>
          {/if}
          <button class="btn primary" class:danger={choice === 'remote' && outcome?.many} disabled={!choice || busy} on:click={() => resolve(choice)}>{primaryText}</button>
        </div>
      </footer>
    </section>
  </div>
{/if}

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 90;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 32px;
    background: var(--overlay);
  }
  .panel {
    --r: calc(16px * var(--round, 1));
    width: min(880px, 100%);
    max-height: 100%;
    display: flex;
    flex-direction: column;
    outline: none;
    background: var(--bg-raised);
    border: 1px solid var(--border-strong);
    border-radius: var(--r);
    box-shadow: var(--shadow);
    overflow: hidden;
  }

  .head {
    flex-shrink: 0;
    display: flex;
    align-items: flex-start;
    gap: 16px;
    padding: 22px 20px 16px 24px;
  }
  .cover {
    position: relative;
    width: 44px;
    height: 60px;
    flex: none;
    overflow: hidden;
    border-radius: calc(6px * var(--round, 1));
    box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.1);
    background: var(--bg-active);
  }
  .cover :global(img) {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .titles {
    flex: 1;
    min-width: 0;
  }
  .game {
    font-size: var(--text-md);
    font-weight: 600;
    color: var(--text-dim);
  }
  h2 {
    font-size: var(--text-xl);
    font-weight: 600;
    line-height: 1.25;
    letter-spacing: -0.005em;
  }
  .why {
    margin-top: 4px;
    font-size: var(--text-md);
    color: var(--text-dim);
    max-width: 62ch;
  }
  .shut {
    width: 34px;
    height: 34px;
    flex: none;
    display: grid;
    place-items: center;
    border: none;
    border-radius: calc(10px * var(--round, 1));
    background: transparent;
    color: var(--text-dim);
    cursor: pointer;
  }
  .shut:hover {
    background: var(--bg-hover);
    color: var(--text);
  }

  .body {
    flex: 1 1 auto;
    min-height: 0;
    overflow-y: auto;
    padding: 0 24px 18px;
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  /* ── Since they last synced ── */
  .since {
    padding: 12px 16px;
    border-radius: calc(12px * var(--round, 1));
    background: var(--bg);
    border: 1px solid var(--border);
  }
  .since-head {
    display: flex;
    align-items: baseline;
    gap: 10px;
    margin-bottom: 8px;
  }
  .since-title {
    font-size: var(--text-md);
    font-weight: 600;
  }
  .cap {
    font-size: var(--text-sm);
    color: var(--text-faint);
    font-weight: 400;
  }
  .lanes {
    display: grid;
    grid-template-columns: minmax(80px, 120px) 1fr;
    column-gap: 12px;
    row-gap: 7px;
    align-items: center;
  }
  .lane-name {
    font-size: var(--text-md);
    color: var(--text-dim);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .lane {
    position: relative;
    height: 16px;
    border-radius: calc(4px * var(--round, 1));
    background: var(--bg-active);
    overflow: hidden;
  }
  .lane.pending {
    opacity: 0.6;
  }
  .run {
    position: absolute;
    top: 3px;
    bottom: 3px;
    border-radius: calc(3px * var(--round, 1));
  }
  .axis {
    display: flex;
    justify-content: space-between;
    font-size: var(--text-xs);
    color: var(--text-faint);
  }
  .clock {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: 10px;
    font-size: var(--text-sm);
    color: var(--warn);
  }

  /* ── The two choices ── */
  .picks {
    border: 0;
    margin: 0;
    padding: 0;
    min-width: 0;
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
    gap: 14px;
  }
  .pick {
    position: relative;
    display: flex;
    flex-direction: column;
    min-width: 0;
    border-radius: calc(14px * var(--round, 1));
    border: 2px solid var(--border-strong);
    background: var(--bg-raised);
    cursor: pointer;
    transition:
      border-color 0.12s,
      background-color 0.12s;
  }
  .pick:hover {
    border-color: var(--text-faint);
  }
  .pick.on {
    border-color: var(--accent);
    background: linear-gradient(0deg, var(--accent-soft), var(--accent-soft)), var(--bg-raised);
  }
  .pick input {
    position: absolute;
    opacity: 0;
    pointer-events: none;
  }
  /* From the keyboard only: a click shows the choice already. */
  .pick:has(input:focus-visible) {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .ph {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 14px 16px 10px;
    min-width: 0;
  }
  .radio {
    width: 20px;
    height: 20px;
    flex: none;
    border-radius: 50%;
    border: 2px solid var(--border-strong);
    display: grid;
    place-items: center;
  }
  .pick.on .radio {
    border-color: var(--accent);
  }
  .pick.on .radio::after {
    content: '';
    width: 10px;
    height: 10px;
    border-radius: 50%;
    background: var(--accent);
  }
  .dev {
    display: grid;
    flex: none;
  }
  .who {
    font-size: var(--text-lg);
    font-weight: 600;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tags {
    margin-left: auto;
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 6px;
  }
  .tag {
    display: inline-flex;
    align-items: center;
    height: 22px;
    padding: 0 9px;
    border-radius: 999px;
    font-size: var(--text-sm);
    font-weight: 600;
    white-space: nowrap;
    color: var(--text);
    background: color-mix(in srgb, var(--tone) 22%, transparent);
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--tone) 45%, transparent);
  }
  .facts {
    display: grid;
    grid-template-columns: auto 1fr;
    column-gap: 16px;
    row-gap: 8px;
    margin: 0;
    padding: 4px 16px 16px;
  }
  .facts dt {
    font-size: var(--text-md);
    color: var(--text-faint);
  }
  .facts dd {
    margin: 0;
    font-size: var(--text-md);
    font-weight: 600;
    text-align: right;
  }
  .facts dd.big {
    font-size: var(--text-base);
  }
  .unknown,
  .wait {
    font-weight: 400;
    color: var(--text-faint);
  }
  .unknown {
    text-decoration: underline dotted;
    text-underline-offset: 3px;
    cursor: help;
  }

  /* ── Files that differ ── */
  .files {
    border-radius: calc(12px * var(--round, 1));
    background: var(--bg);
    border: 1px solid var(--border);
    overflow: hidden;
  }
  .files-head {
    width: 100%;
    display: flex;
    align-items: baseline;
    gap: 8px;
    padding: 10px 14px;
    border: none;
    background: transparent;
    color: var(--text);
    font: inherit;
    text-align: left;
    cursor: pointer;
  }
  .files-head :global(svg) {
    align-self: center;
  }
  .files-title {
    font-size: var(--text-md);
    font-weight: 600;
  }
  /* Five rows, then it scrolls. */
  .table-wrap {
    max-height: 214px;
    overflow-y: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    table-layout: fixed;
    font-size: var(--text-md);
  }
  th {
    position: sticky;
    top: 0;
    z-index: 1;
    background: var(--bg);
    font-size: var(--text-sm);
    font-weight: 600;
    color: var(--text-faint);
    text-align: left;
    padding: 6px 14px;
  }
  th:first-child {
    width: 44%;
  }
  td {
    padding: 7px 14px;
    border-top: 1px solid var(--border);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  td.path {
    font-family: Consolas, 'Cascadia Mono', ui-monospace, monospace;
    font-size: var(--text-sm);
  }
  td.faint {
    color: var(--text-faint);
  }

  /* ── The decision ── */
  .foot {
    flex-shrink: 0;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 12px 16px;
    padding: 14px 20px 14px 24px;
    border-top: 1px solid var(--border);
    background: var(--bg-sidebar);
  }
  .note {
    flex: 1 1 280px;
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: var(--text-md);
    color: var(--text-dim);
  }
  .note :global(svg) {
    flex: none;
    color: var(--success);
  }
  .note.danger :global(svg) {
    color: var(--warn);
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 8px;
    margin-left: auto;
  }
</style>
