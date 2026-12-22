<script>
  // Whether every snapshot can still be restored, in rows of the settings
  // menu: what the last check found, what to do about it, and how often it
  // happens by itself. See daemon/verify.go and daemon/repair.go.
  import Select from '../../components/ui/Select.svelte';
  import SettingRow from '../../components/ui/SettingRow.svelte';
  import { onMount } from 'svelte';
  import FileCheck from 'lucide-svelte/icons/file-check';
  import TriangleAlert from 'lucide-svelte/icons/triangle-alert';
  import CloudDownload from 'lucide-svelte/icons/cloud-download';
  import Trash2 from 'lucide-svelte/icons/trash-2';
  import { api } from '../../lib/api.js';
  import { games, navigate, toast, askConfirm, settings } from '../../lib/stores.js';
  import { collapse } from '../../lib/motion.js';
  import { timeAgoParts } from '../../lib/timeago.js';
  import { whenLabel } from '../../lib/snapshots.js';
  import { t } from '../../lib/i18n.js';

  let summary = null;
  let checking = false;
  let repairing = false;
  let removing = false;
  let details = false;

  async function load() {
    try {
      summary = await api.get('/api/snapshots/check');
    } catch {
      summary = null;
    }
  }
  onMount(load);

  async function checkNow() {
    checking = true;
    try {
      const report = await api.post('/api/snapshots/check', {});
      summary = report.summary;
      const fixed = report.repaired ? $t('settings.snapshotChecks.repairedSuffix', { n: report.repaired }) : '';
      toast(
        report.damaged.length
          ? $t('settings.snapshotChecks.checkDamagedToast', { damaged: report.damaged.length, checked: report.checked, fixed })
          : $t('settings.snapshotChecks.checkOkToast', { checked: report.checked, fixed }),
        report.damaged.length ? 'error' : 'success'
      );
      settings.update((s) => (s ? { ...s, lastVerifyMs: Date.now() } : s));
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      checking = false;
    }
  }

  // Their cloud copies, where there are whole ones: fetched, checked, and
  // put back where the archives were.
  async function repair() {
    repairing = true;
    try {
      const r = await api.post('/api/snapshots/repair', {});
      const back = r.repaired.length;
      const left = r.remaining.length;
      if (!r.cloudChecked) {
        toast($t('settings.snapshotChecks.repairCloudFail', { error: r.cloudError }), 'error');
      } else if (back && left) {
        toast($t('settings.snapshotChecks.repairPartial', { back, left }), 'success');
      } else if (back) {
        toast($t('settings.snapshotChecks.repairAll', { back }), 'success');
      } else {
        toast($t('settings.snapshotChecks.repairNone'), 'info');
      }
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      repairing = false;
      load();
    }
  }

  async function removeDamaged() {
    const n = summary.damaged.length;
    const ok = await askConfirm(
      $t('settings.snapshotChecks.removeConfirmBody', { n }),
      { title: $t('settings.snapshotChecks.removeConfirmTitle'), confirmText: $t('settings.snapshotChecks.removeConfirmAction', { n }), danger: true }
    );
    if (!ok) return;
    removing = true;
    try {
      const r = await api.post('/api/snapshots/forget-damaged', {});
      toast($t('settings.snapshotChecks.removedToast', { n: r.removed.length }), 'success');
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      removing = false;
      load();
    }
  }

  // What the last check found, in a name and a line.
  $: damaged = summary?.damaged ?? [];
  $: ago = (ms) => {
    const { kind, text, ...params } = timeAgoParts(new Date(ms).toISOString(), Date.now());
    return kind === 'invalid' ? text : $t('timeAgo.' + kind, params);
  };
  $: found = !summary
    ? { label: '—', hint: '' }
    : damaged.length
      ? { label: $t('settings.snapshotChecks.damaged', { n: damaged.length }), hint: $t('settings.snapshotChecks.damagedHint') }
      : summary.lastCheckedMs
        ? {
            label: $t('settings.snapshotChecks.ok'),
            hint: $t(summary.checked >= summary.total ? 'settings.snapshotChecks.okAll' : 'settings.snapshotChecks.okSome', { n: summary.total, checked: summary.checked, when: ago(summary.lastCheckedMs) })
          }
        : { label: $t('settings.snapshotChecks.notChecked'), hint: '' };

  // How often it happens by itself: a daemon setting (verify_every_days),
  // 0 for never.
  const EVERY = { 1: 'everyDay', 3: 'every3Days', 7: 'everyWeek', 14: 'every2Weeks', 30: 'everyMonth' };
  $: every = $settings?.verifyEveryDays ?? 7;
  $: shown = every;
  $: often = [
    { value: 0, label: $t('settings.never') },
    ...[...new Set([...Object.keys(EVERY).map(Number), ...(every > 0 ? [every] : [])])]
      .sort((a, b) => a - b)
      .map((n) => ({ value: n, label: n in EVERY ? $t('settings.snapshotChecks.' + EVERY[n]) : $t('settings.snapshotChecks.everyNDays', { n }) }))
  ];
  async function setEvery(days) {
    try {
      const saved = await api.post('/api/settings', { verifyEveryDays: days });
      settings.set(saved?.deviceName !== undefined ? saved : { ...$settings, verifyEveryDays: days });
    } catch (e) {
      shown = every;
      toast(e.message, 'error');
    }
  }
  $: next = (ms) => {
    const n = Math.round((ms - Date.now()) / 86_400_000);
    return $t('settings.snapshotChecks.' + (n <= 0 ? 'nextSoon' : n === 1 ? 'nextTomorrow' : 'nextIn'), { n });
  };
  $: everyHint =
    every <= 0 ? $t('settings.snapshotChecks.stillChecked') : $settings?.lastVerifyMs ? next($settings.lastVerifyMs + every * 86_400_000) : $t('settings.snapshotChecks.nextSoon');

  $: nameOf = (id) => $games[id]?.name ?? id;
  // The damaged, by game: a list of every row reads as a wall of paths.
  $: byGame = Object.entries(
    damaged.reduce((acc, s) => {
      (acc[s.gameId] ??= []).push(s);
      return acc;
    }, {})
  ).sort((a, b) => b[1].length - a[1].length);
</script>

<SettingRow id="canRestore" label={found.label} hint={found.hint}>
  <span slot="icon" class="mark" class:bad={damaged.length}>
    {#if damaged.length}<TriangleAlert size={18} />{:else}<FileCheck size={18} />{/if}
  </span>
  <button class="btn small" disabled={checking} on:click={checkNow}>{checking ? $t('settings.snapshotChecks.checking') : $t('settings.snapshotChecks.checkNow')}</button>
  <svelte:fragment slot="below">
    {#if damaged.length}
      <div class="damaged">
        <ul>
          {#each byGame as [gameId, list] (gameId)}
            <li>
              <button class="linklike" on:click={() => navigate('game', { gameId, snapshot: list[0].id })}>{nameOf(gameId)}</button>
              <span>{$t('settings.snapshotChecks.countLine', { n: list.length, when: whenLabel(list[list.length - 1].timestamp) })}{list.length > 1 ? $t('settings.snapshotChecks.rangeSuffix', { when: whenLabel(list[0].timestamp) }) : ''}</span>
            </li>
          {/each}
        </ul>
        <div class="fix">
          <button class="btn small primary" disabled={repairing || removing} on:click={repair}>
            <CloudDownload size={14} />{repairing ? $t('settings.snapshotChecks.looking') : $t('settings.snapshotChecks.lookCloud')}
          </button>
          <button class="btn small" disabled={repairing || removing} on:click={removeDamaged}>
            <Trash2 size={14} />{removing ? $t('settings.snapshotChecks.removing') : $t('settings.snapshotChecks.removeHistory')}
          </button>
          <button class="btn small ghost" aria-expanded={details} on:click={() => (details = !details)}>{details ? $t('settings.snapshotChecks.hideDetails') : $t('settings.snapshotChecks.details')}</button>
        </div>
        {#if details}
          <ul transition:collapse>
            {#each damaged as s (s.id)}
              <li class="one">
                <button class="linklike" on:click={() => navigate('game', { gameId: s.gameId, snapshot: s.id })}>{nameOf(s.gameId)} — {whenLabel(s.timestamp)}</button>
                <span class="why">{s.problem}</span>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    {/if}
  </svelte:fragment>
</SettingRow>

<SettingRow id="checkEvery" label={$t('settings.snapshotChecks.checkAuto')} hint={everyHint} control="s-check-every">
  <Select id="s-check-every" bind:value={shown} options={often} on:change={(e) => setEvery(e.detail)} />
</SettingRow>

<style>
  .mark {
    display: grid;
    color: var(--success);
  }
  .mark.bad {
    color: var(--danger);
  }
  .damaged {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 8px 0 4px;
  }
  ul {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--text-md);
  }
  li {
    display: flex;
    align-items: baseline;
    gap: 12px;
    color: var(--text-dim);
  }
  .one {
    flex-direction: column;
    gap: 1px;
  }
  .fix {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
  .why {
    font-size: var(--text-sm);
    color: var(--danger-text);
    word-break: break-all;
  }
  .linklike {
    padding: 0;
    border: 0;
    background: none;
    color: var(--text);
    font: inherit;
    font-weight: 600;
    text-align: left;
    cursor: pointer;
  }
  .linklike:hover {
    color: var(--accent-text);
  }
</style>
