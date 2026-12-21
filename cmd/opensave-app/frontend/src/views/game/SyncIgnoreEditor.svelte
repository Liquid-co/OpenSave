<script>
  // Files that shouldn't sync: a pattern box, and a list of what is actually
  // in the game's folders to tick instead.
  //
  // The pattern box on its own asks you to type a filename you have to
  // already know, for a folder you cannot see, in a syntax you have to learn
  // — and gives no answer until the file turns up on another machine days
  // later. The list marks each file with the verdict the sync engine itself
  // would reach, so the rule and its effect are on screen together.
  //
  // The same editor edits the restore list (field="restore"): what a restore on
  // this device leaves alone, read after the sync list (baseRules), so its
  // verdicts are those of the two together (daemon.RestoreIgnoreText).
  import { onDestroy } from 'svelte';
  import { api } from '../../lib/api.js';
  import {
    addExclusion,
    addNegation,
    removeDirectExclusion,
    isOnlyChosen,
    setOnlyChosen,
    hasRules,
    restoreRules
  } from '../../lib/ignorerules.js';
  import { askConfirm } from '../../lib/stores.js';
  import { t } from '../../lib/i18n.js';
  import Spinner from '../../components/ui/Spinner.svelte';
  import Chevron from '../../components/ui/Chevron.svelte';
  import MoreInfo from '../../components/ui/MoreInfo.svelte';
  import Switch from '../../components/ui/Switch.svelte';

  export let game;
  /** The rule text being edited; saved with the rest of the form. */
  export let value = '';
  /** Whether the game has folders besides its save folder. */
  export let severalFolders = false;
  /** Whether one of those is the game's registry location. */
  export let hasRegistry = false;
  /** "sync" for the list of files that shouldn't sync, "restore" for the
   *  restore list. */
  export let field = 'sync';
  /** For the restore list: the sync list it is read after, as being edited. */
  export let baseRules = '';

  $: restoreList = field === 'restore';
  // Declared reactively, so markup that calls them follows a change of
  // language and of field (lib/followed.test.js).
  $: tr = (key, params) => $t((restoreList ? 'game.restore.' : 'game.ignore.') + key, params);
  // A restore always writes the registry location back (snapshot.Keep), so its
  // rows are never "left alone", whatever the lines say.
  $: alwaysRestored = (f) => restoreList && f.location === 'registry';
  $: isExcluded = (f) => f.excluded && !alwaysRestored(f);
  // The rules a verdict is asked for: the restore list is read after the sync
  // list, so the two are sent together.
  $: rulesFor = (text) => (restoreList ? restoreRules(baseRules, text) : (text ?? ''));
  $: hasNegation = restoreList && /^\s*!/m.test(value ?? '');

  let showFiles = false;
  let saveFiles = null;
  let truncated = false;
  let filesError = '';
  $: excludedCount = (saveFiles ?? []).filter(isExcluded).length;

  // Ask the daemon to judge a rule list against the real folders. The rules
  // are sent rather than saved first: the point of a verdict is watching it
  // change as you type, and saving to find out would mean writing a rule to
  // discover whether it was the rule you meant.
  async function refresh(rulesText) {
    try {
      const q = encodeURIComponent(rulesText ?? '');
      const res = await api.get(`/api/games/${game.id}/save-files?rules=${q}`);
      saveFiles = res?.files ?? [];
      truncated = !!res?.truncated;
      filesError = '';
    } catch (e) {
      filesError = e.message;
    }
  }

  async function togglePicker() {
    showFiles = !showFiles;
    if (showFiles && saveFiles === null) await refresh(rulesFor(value));
  }

  // "Sync and restore only the files I choose". With it on, the count of what
  // is excluded is the thing to watch — a list that excludes every file syncs
  // nothing and makes every restore a no-op — so the files are read whenever
  // it is on, picker open or not.
  $: onlyChosen = isOnlyChosen(value);
  $: watching = showFiles || onlyChosen;
  $: noneSync = onlyChosen && !!saveFiles?.length && !truncated && excludedCount === saveFiles.length;

  // The switch shows the list's state; it is set back when the question
  // below is turned down, since the list did not change then.
  let switchOn = false;
  $: switchOn = onlyChosen;

  async function toggleOnlyChosen() {
    if (!onlyChosen && hasRules(value)) {
      const ok = await askConfirm(tr('onlyChosenConfirm'), {
        title: tr('onlyChosenConfirmTitle'),
        confirmText: $t('game.ignore.onlyChosenConfirmAction')
      });
      if (!ok) {
        switchOn = onlyChosen;
        return;
      }
    }
    // The registry line keeps registry saves syncing; restores write the
    // registry location back whatever the restore list says.
    value = setOnlyChosen(value, !onlyChosen, hasRegistry && !restoreList);
  }

  // Typing in the box re-judges the list, but not on every keystroke.
  let previewTimer = null;
  let lastPreviewed = null;
  onDestroy(() => clearTimeout(previewTimer));
  $: if (watching && rulesFor(value) !== lastPreviewed) {
    const text = rulesFor(value);
    lastPreviewed = text;
    clearTimeout(previewTimer);
    previewTimer = setTimeout(() => refresh(text), 250);
  }

  // Ticking a file adds its pattern. Unticking removes the lines that name it
  // outright — and if it is still caught after that, by a wildcard or a folder
  // rule, adds a "!" exception, which is the only thing that can rescue one
  // file from a broader rule without abandoning the rule.
  //
  // Whether it is still caught is a question only the daemon can answer: it
  // holds the matcher the sync engine itself uses. The text editing around
  // that answer lives in ../../lib/ignorerules.js, where it is tested.
  async function toggleFile(f) {
    let text;
    if (!f.excluded) {
      text = addExclusion(value, f.path);
    } else {
      text = removeDirectExclusion(value, f.path);
      await refresh(rulesFor(text));
      const still = (saveFiles ?? []).find((x) => x.path === f.path && x.location === f.location);
      if (still?.excluded) text = addNegation(text, f.path);
    }
    value = text;
    lastPreviewed = rulesFor(text);
    await refresh(rulesFor(text));
  }
</script>

<div class="section">
  <h4>{tr('title')}</h4>
  <!-- What it is, then how the patterns work one click away: printed in full
       it was three paragraphs of grey around one box. -->
  <p class="hint">
    {tr('desc')}
    <MoreInfo>
      {$t('game.ignore.patterns1')}<code>.gitignore</code>{$t('game.ignore.patterns2')}<code>Config.gs</code>{$t('game.ignore.patterns3')}<code>/Config.gs</code>{$t('game.ignore.patterns4')}<code>*.log</code>{$t('game.ignore.patterns5')}<code>logs/</code>{$t('game.ignore.patterns6')}<code>!keep.log</code>{$t('game.ignore.patterns7')}
      {#if restoreList}
        {$t('game.restore.hint')}
      {:else}
        <strong>{$t('game.ignore.leftAlone1')}</strong>{$t('game.ignore.leftAlone2')}
      {/if}
    </MoreInfo>
  </p>
  {#if hasNegation}
    <p class="hint warn">{$t('game.restore.negationWarning')}</p>
  {/if}
  <textarea
    class="box"
    rows="4"
    spellcheck="false"
    aria-label={tr('title')}
    placeholder={'Config.gs\n*.log\nlogs/'}
    bind:value
  ></textarea>

  <div class="switch-row">
    <span class="switch-text">
      {tr('onlyChosen')}
      {#if onlyChosen}
        <span class="hint">{$t('game.ignore.onlyChosenHint1')}<code>!*.sav</code>{$t('game.ignore.onlyChosenHint2')}</span>
      {/if}
    </span>
    <Switch bind:checked={switchOn} label={tr('onlyChosen')} on:change={toggleOnlyChosen} />
  </div>
  {#if noneSync}
    <p class="hint warn">{tr('onlyChosenNone')}</p>
  {/if}

  <div class="picker-head">
    <button class="btn small" aria-expanded={showFiles} on:click={togglePicker}>
      <Chevron open={showFiles} /> {$t('game.ignore.pick')}
    </button>
    {#if watching && saveFiles}
      <span class="hint picker-count">
        {tr(restoreList ? 'count' : 'excludedCount', { n: excludedCount, total: saveFiles.length })}
        {#if truncated}{$t('game.ignore.truncated', { n: saveFiles.length })}{/if}
        <MoreInfo>
          {$t('game.ignore.tickHint1')}<code>!</code>{$t('game.ignore.tickHint2')}
          {#if severalFolders}
            {$t('game.ignore.multiFolder1')}<strong>{$t('game.ignore.multiFolderStrong')}</strong>{$t('game.ignore.multiFolder2')}
          {/if}
        </MoreInfo>
      </span>
    {/if}
  </div>

  {#if showFiles}
    {#if filesError}
      <p class="hint err">{filesError}</p>
    {:else if !saveFiles}
      <p class="hint"><Spinner size={13} /> {$t('game.ignore.reading')}</p>
    {:else if saveFiles.length === 0}
      <p class="hint">{$t('game.ignore.empty')}</p>
    {:else}
      <div class="picker">
        {#each saveFiles as f (f.location + '/' + f.path)}
          <label class="file-row" class:excluded={isExcluded(f)}>
            <input
              type="checkbox"
              checked={isExcluded(f)}
              disabled={alwaysRestored(f)}
              on:change={() => toggleFile(f)}
            />
            <span class="file-name">
              {#if f.location}<span class="file-loc">{f.location}</span>{/if}{f.path}
            </span>
            <span class="verdict">
              {#if alwaysRestored(f)}{$t('game.restore.alwaysRestored')}
              {:else if restoreList}{f.excluded ? $t('game.restore.leftAlone') : $t('game.restore.writtenBack')}
              {:else}{f.excluded ? $t('game.ignore.wontSync') : $t('game.ignore.syncs')}{/if}
            </span>
          </label>
        {/each}
      </div>
    {/if}
  {/if}
</div>

<style>
  .section {
    margin-top: 18px;
    padding-top: 16px;
    border-top: 1px solid var(--border);
  }
  h4 {
    font-size: var(--text-md);
    font-weight: 600;
    margin-bottom: 6px;
  }
  .box {
    width: 100%;
    margin-top: 10px;
    padding: 10px 12px;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: var(--text-sm);
    line-height: 1.6;
    resize: vertical;
  }
  .picker-head {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-top: 12px;
    flex-wrap: wrap;
  }
  .picker-count {
    margin-top: 0;
  }
  .picker {
    margin-top: 10px;
    max-height: 300px;
    overflow-y: auto;
    border: 1px solid var(--border);
    border-radius: calc(10px * var(--round, 1));
    background: var(--bg);
  }
  .file-row {
    display: flex;
    align-items: center;
    gap: 10px;
    min-height: 36px;
    padding: 6px 12px;
    border-bottom: 1px solid var(--border);
    cursor: pointer;
    font-size: var(--text-sm);
  }
  .file-row:last-child {
    border-bottom: 0;
  }
  .file-row:hover {
    background: var(--bg-elev, rgba(127, 127, 127, 0.06));
  }
  .file-name {
    flex: 1;
    min-width: 0;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    word-break: break-all;
  }
  /* The location a file lives in, when the game has more than its save
     folder — the same filename can appear in two of them. */
  .file-loc {
    margin-right: 6px;
    padding: 0 6px;
    border-radius: 999px;
    background: var(--btn-bg);
    color: var(--text-dim);
    font-family: var(--font-ui, inherit);
    font-size: var(--text-xs);
  }
  /* The engine's verdict, as a tag: amber when it stays put. */
  .verdict {
    flex: 0 0 auto;
    padding: 0 8px;
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-size: var(--text-xs);
    line-height: 1.6;
    color: var(--text-faint);
  }
  .file-row.excluded .file-name {
    text-decoration: line-through;
    color: var(--text-faint);
  }
  .file-row.excluded .verdict {
    border-color: rgba(var(--warn-rgb), 0.45);
    color: var(--warn);
  }
  .err {
    color: var(--danger, var(--danger));
  }
  .switch-row {
    display: flex;
    align-items: center;
    gap: 14px;
    margin-top: 12px;
  }
  .switch-text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-weight: 600;
    font-size: var(--text-md);
  }
  .switch-text .hint {
    font-weight: 400;
  }
  .warn {
    color: var(--warn, var(--accent-text));
  }
</style>
