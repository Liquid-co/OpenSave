<script>
  // Advanced: the port, where the scan looks and does not, rules that turn
  // one device's paths into this one's, and untracking every game to start
  // over.
  import SettingGroup from '../../../components/ui/SettingGroup.svelte';
  import SettingRow from '../../../components/ui/SettingRow.svelte';
  import FolderBrowser from '../../../components/FolderBrowser.svelte';
  import ArrowRight from 'lucide-svelte/icons/arrow-right';
  import Plus from 'lucide-svelte/icons/plus';
  import X from 'lucide-svelte/icons/x';
  import { api, native } from '../../../lib/api.js';
  import { toast, askConfirm, gameList } from '../../../lib/stores.js';
  import { collapse, rise } from '../../../lib/motion.js';
  import { t } from '../../../lib/i18n.js';

  export let draft;
  export let unsaved = [];
  export let save = () => {};

  // ── Path rules ──
  function addRule() {
    draft.pathTranslations = [...(draft.pathTranslations ?? []), { fromPattern: '', toPattern: '' }];
  }
  function removeRule(i) {
    draft.pathTranslations = draft.pathTranslations.filter((_, idx) => idx !== i);
    save();
  }

  // ── Folders the scan looks in, and skips ──
  const LISTS = [
    { key: 'customScanPaths', id: 'scanPaths', label: 'settings.storage.scanPaths', hint: 'settings.storage.scanPathsHint', dialog: 'settings.storage.scanAddDialog' },
    { key: 'excludePaths', id: 'excludePaths', label: 'settings.storage.excludePaths', hint: 'settings.storage.excludePathsHint', dialog: 'settings.storage.excludeAddDialog' }
  ];
  let browsing = null; // 'customScanPaths' | 'excludePaths' | null
  async function addFolder(key, title) {
    if (!native.isWails()) {
      browsing = browsing === key ? null : key;
      return;
    }
    const dir = await native.selectDirectory(title);
    if (dir) add(key, dir);
  }
  function add(key, dir) {
    if (!(draft[key] ?? []).includes(dir)) draft[key] = [...(draft[key] ?? []), dir];
    browsing = null;
    save();
  }
  function removeFolder(key, i) {
    draft[key] = draft[key].filter((_, idx) => idx !== i);
    save();
  }

  // ── Starting over ──
  // Untracks every game so they can be added again from the right places.
  // Paired devices stop with it (daemon UntrackGame), which is said before
  // it is done. The snapshots on disk stay.
  let resetting = false;
  async function resetTracking() {
    const n = $gameList.length;
    if (n === 0) return;
    const ok = await askConfirm($t('settings.reset.confirmBody'), {
      title: $t('settings.reset.confirmTitle', { n }),
      confirmText: $t('settings.reset.confirmAction'),
      danger: true
    });
    if (!ok) return;
    resetting = true;
    try {
      const res = await api.post('/api/games/untrack-bulk', { all: true });
      toast($t('settings.reset.doneToast', { n: res.untracked }), 'success');
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      resetting = false;
    }
  }
</script>

<SettingGroup title={$t('settings.advanced.finding')}>
  {#each LISTS as l (l.key)}
    <SettingRow id={l.id} label={$t(l.label)} hint={$t(l.hint)}>
      <button class="btn small" class:on={browsing === l.key} on:click={() => addFolder(l.key, $t(l.dialog))}><Plus size={14} />{$t('settings.storage.addFolder')}</button>
      <svelte:fragment slot="below">
        {#if draft[l.key]?.length}
          <div class="list">
            {#each draft[l.key] as p, i (p)}
              <div class="item" in:rise={{ y: 4 }}>
                <code title={p}>{p}</code>
                <button class="icon-btn" title={$t('settings.remove')} aria-label="{$t('settings.remove')}: {p}" on:click={() => removeFolder(l.key, i)}><X size={15} /></button>
              </div>
            {/each}
          </div>
        {/if}
        {#if browsing === l.key}
          <div transition:collapse><FolderBrowser on:pick={(e) => add(l.key, e.detail)} /></div>
        {/if}
      </svelte:fragment>
    </SettingRow>
  {/each}
</SettingGroup>

<SettingGroup title={$t('settings.advanced.betweenDevices')}>
  <SettingRow id="pathTranslation" label={$t('settings.advanced.pathTranslation')} hint={$t('settings.advanced.pathTranslationHint')} more={$t('settings.advanced.pathTranslationMore')}>
    <button class="btn small" on:click={addRule}><Plus size={14} />{$t('settings.advanced.addRule')}</button>
    <svelte:fragment slot="below">
      {#if draft.pathTranslations?.length}
        <div class="list">
          {#each draft.pathTranslations as rule, i}
            <div class="item" in:rise={{ y: 4 }}>
              <input aria-label={$t('settings.advanced.fromPattern')} placeholder="C:\Users\me\Saves" bind:value={rule.fromPattern} spellcheck="false" />
              <span class="arrow"><ArrowRight size={15} /></span>
              <input aria-label={$t('settings.advanced.toPattern')} placeholder="/home/deck/saves" bind:value={rule.toPattern} spellcheck="false" />
              <button class="icon-btn" title={$t('settings.remove')} aria-label={$t('settings.remove')} on:click={() => removeRule(i)}><X size={15} /></button>
            </div>
          {/each}
        </div>
      {/if}
    </svelte:fragment>
  </SettingRow>
  <SettingRow id="port" label={$t('settings.advanced.daemonPort')} hint={$t('settings.advanced.daemonPortHint')} control="s-port">
    <input id="s-port" type="number" class="num" class:invalid={unsaved.includes('port')} bind:value={draft.port} />
  </SettingRow>
</SettingGroup>

<SettingGroup title={$t('settings.reset.title')}>
  <SettingRow id="reset" label={$t('settings.reset.label')} hint={$t('settings.reset.hint')} danger>
    <button class="btn small danger" on:click={resetTracking} disabled={resetting || $gameList.length === 0}>
      {#if resetting}{$t('settings.reset.inProgress')}{:else if $gameList.length === 0}{$t('settings.reset.none')}{:else}{$t('settings.reset.button', { n: $gameList.length })}{/if}
    </button>
  </SettingRow>
</SettingGroup>

<style>
  .num {
    width: 100px;
  }
  .invalid {
    border-color: var(--danger);
  }
  .list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 0 6px;
  }
  .item {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .item input {
    flex: 1;
    min-width: 0;
  }
  .arrow {
    display: grid;
    color: var(--text-faint);
  }
  .item code {
    flex: 1;
    min-width: 0;
    padding: 8px 11px;
    border-radius: calc(8px * var(--round, 1));
    background: var(--bg);
    font-size: var(--text-sm);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    direction: rtl;
    text-align: left;
  }
  .btn.on:not(.primary) {
    border-color: var(--accent);
    color: var(--accent-text);
  }
  .icon-btn {
    flex: none;
    width: 30px;
    height: 30px;
    display: grid;
    place-items: center;
    border: 0;
    border-radius: calc(8px * var(--round, 1));
    background: transparent;
    color: var(--text-faint);
    cursor: pointer;
  }
  .icon-btn:hover {
    background: var(--bg-hover);
    color: var(--text);
  }
</style>
