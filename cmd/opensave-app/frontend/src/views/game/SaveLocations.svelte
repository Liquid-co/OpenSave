<script>
  // More folders: the ones a game saves in besides its save folder, each under
  // a name. The name is what travels between devices; the folder does not.
  //
  // So a location learned from a peer or a backup arrives named but not
  // placed. Those say they aren't syncing, because until a folder is chosen
  // every sync and every restore silently skips them — and silence is exactly
  // what makes that dangerous.
  import { tick } from 'svelte';
  import SettingRow from '../../components/ui/SettingRow.svelte';
  import FolderBrowser from '../../components/FolderBrowser.svelte';
  import Plus from 'lucide-svelte/icons/plus';
  import X from 'lucide-svelte/icons/x';
  import { api, native } from '../../lib/api.js';
  import { withUndo, hiddenKeys } from '../../lib/undo.js';
  import { collapse, rise } from '../../lib/motion.js';
  import { t } from '../../lib/i18n.js';

  export let game;
  export let runner;
  /** Read by the page: the locations besides the save folder. */
  export let locations = [];
  const { busy, run } = runner;

  async function load() {
    try {
      locations = (await api.get(`/api/games/${game.id}/roots`)) ?? [];
    } catch {
      locations = [];
    }
  }
  load();

  // ── A new one: its name, then its folder ──
  let adding = false;
  let newName = '';
  let field;
  async function startAdding() {
    adding = !adding;
    if (!adding) {
      browsing = '';
      return;
    }
    await tick();
    field?.focus();
  }

  // The system's own picker in the app; the folder navigator in the browser
  // build, which has no other.
  let browsing = ''; // the name a folder is being chosen for
  $: browsingFrom = locations.find((l) => l.name === browsing)?.path || game.savePath;
  async function pick(name) {
    const label = String(name ?? '').trim();
    if (!label || $busy) return;
    if (!native.isWails()) {
      browsing = browsing === label ? '' : label;
      return;
    }
    const dir = await native.selectDirectory($t('game.locations.folderFor', { label, game: game.name }));
    if (dir) place(label, dir);
  }
  const place = (label, dir) =>
    run($t('game.locations.nowCovered', { label }), async () => {
      await api.post(`/api/games/${game.id}/roots`, { name: label, path: dir });
      browsing = '';
      newName = '';
      adding = false;
      await load();
    });

  // Its files are left where they are either way; this only stops OpenSave
  // syncing and snapshotting them, and can be undone for a few seconds.
  const keyOf = (name) => `root:${game.id}:${name}`;
  function remove(name) {
    withUndo({
      message: $t('game.locations.removedUndo', { name }),
      keys: [keyOf(name)],
      stillThere: () => locations.some((l) => l.name === name),
      run: async () => {
        await api.del(`/api/games/${game.id}/roots/${encodeURIComponent(name)}`);
        await load();
      }
    });
  }
  $: shownLocations = locations.filter((l) => !$hiddenKeys.has(keyOf(l.name)));
</script>

<SettingRow label={$t('game.locations.title')} hint={$t('game.locations.hint')}>
  <button class="btn small" class:on={adding} aria-expanded={adding} on:click={startAdding}><Plus size={14} />{$t('settings.storage.addFolder')}</button>
  <svelte:fragment slot="below">
    {#if shownLocations.length}
      <div class="list">
        {#each shownLocations as loc (loc.name)}
          <div class="item" in:rise={{ y: 4 }}>
            <span class="name">{loc.name}</span>
            {#if loc.mapped}
              <code title={loc.path}><bdi>{loc.path}</bdi></code>
            {:else}
              <span class="missing">{$t('game.locations.noFolder')}</span>
            {/if}
            <button class="btn small" class:on={browsing === loc.name} disabled={$busy} on:click={() => pick(loc.name)}>{$t(loc.mapped ? 'game.locations.change' : 'game.locations.chooseFolder')}</button>
            <button class="icon-btn" title={$t('game.locations.remove')} aria-label="{$t('game.locations.remove')}: {loc.name}" disabled={$busy} on:click={() => remove(loc.name)}><X size={15} /></button>
          </div>
        {/each}
      </div>
    {/if}
    {#if adding}
      <form class="add" transition:collapse on:submit|preventDefault={() => pick(newName)}>
        <div class="item">
          <input bind:this={field} bind:value={newName} placeholder={$t('game.locations.namePlaceholder')} aria-label={$t('game.locations.namePlaceholder')} spellcheck="false" />
          <button class="btn small primary" disabled={!newName.trim() || $busy}>{$t('game.locations.chooseFolder')}</button>
        </div>
      </form>
    {/if}
    {#if browsing}
      <div transition:collapse>{#key browsing}<FolderBrowser start={browsingFrom} on:pick={(e) => place(browsing, e.detail)} />{/key}</div>
    {/if}
  </svelte:fragment>
</SettingRow>

<style>
  .list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 0 6px;
  }
  .add {
    padding: 8px 0 6px;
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
  .name {
    flex: none;
    min-width: 90px;
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
    font-weight: 600;
  }
  .item code,
  .missing {
    flex: 1;
    min-width: 0;
    padding: 8px 11px;
    border-radius: calc(8px * var(--round, 1));
    background: var(--bg);
    font-size: var(--text-sm);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  /* Cut at the front: the end of a path is the part that tells. */
  .item code {
    direction: rtl;
    text-align: left;
  }
  .missing {
    color: var(--warn);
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
