<script>
  // Files that shouldn't sync: how many rules there are, and behind Edit, the
  // files actually in the game's folders to tick, with the rules they come to
  // underneath.
  //
  // A rule box on its own asks you to type a filename you have to already
  // know, for a folder you cannot see, in a syntax you have to learn — and
  // gives no answer until the file turns up on another machine days later.
  // The list marks each file with the verdict the sync engine itself would
  // reach, so the rule and its effect are on screen together.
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
    countRules,
    restoreRules
  } from '../../lib/ignorerules.js';
  import { askConfirm } from '../../lib/stores.js';
  import { collapse } from '../../lib/motion.js';
  import { t } from '../../lib/i18n.js';
  import SettingRow from '../../components/ui/SettingRow.svelte';
  import Spinner from '../../components/ui/Spinner.svelte';
  import Chevron from '../../components/ui/Chevron.svelte';
  import Switch from '../../components/ui/Switch.svelte';
  import Info from 'lucide-svelte/icons/info';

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

  // What the list holds, beside Edit.
  $: rules = countRules(value);
  $: holds = isOnlyChosen(value) ? $t('game.ignore.chosen') : rules ? $t('game.ignore.rules', { n: rules }) : $t('game.ignore.none');

  let open = false;
  let legend = false;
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

  // "Sync only the files I choose". With it on, the count of what is excluded
  // is the thing to watch — a list that excludes every file syncs nothing and
  // makes every restore a no-op — so the files are read whenever it is on,
  // editor open or not.
  $: onlyChosen = isOnlyChosen(value);
  $: watching = open || onlyChosen;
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
    // Opening it reads the files at once; typing waits for a pause.
    const wait = lastPreviewed === null ? 0 : 250;
    lastPreviewed = text;
    clearTimeout(previewTimer);
    previewTimer = setTimeout(() => refresh(text), wait);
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

  const LEGEND = [
    ['Config.gs', 'game.ignore.legend.name'],
    ['/Config.gs', 'game.ignore.legend.top'],
    ['*.log', 'game.ignore.legend.ending'],
    ['logs/', 'game.ignore.legend.folder'],
    ['!keep.log', 'game.ignore.legend.except']
  ];
</script>

<SettingRow label={tr('title')} hint={tr('hint')} more={tr('more')}>
  <span class="holds">{holds}</span>
  <button class="btn small edit" aria-expanded={open} aria-label="{$t('game.ignore.edit')}: {tr('title')}" on:click={() => (open = !open)}>{$t('game.ignore.edit')}<Chevron {open} /></button>
  <svelte:fragment slot="below">
    {#if noneSync}<p class="warn" role="alert">{tr('onlyChosenNone')}</p>{/if}
    {#if open}
      <div class="editor" transition:collapse>
        <div class="head">
          <span class="cap">{tr('tick')}</span>
          {#if saveFiles?.length}<span class="count">{$t('game.ignore.count', { n: excludedCount, total: saveFiles.length })}{#if truncated}{$t('game.ignore.truncated', { n: saveFiles.length })}{/if}</span>{/if}
        </div>
        {#if filesError}
          <p class="state err">{filesError}</p>
        {:else if !saveFiles}
          <p class="state"><Spinner size={13} />{$t('game.ignore.reading')}</p>
        {:else if saveFiles.length === 0}
          <p class="state">{$t('game.ignore.empty')}</p>
        {:else}
          <div class="files">
            {#each saveFiles as f (f.location + '/' + f.path)}
              <label class="file" class:excluded={isExcluded(f)}>
                <input type="checkbox" checked={isExcluded(f)} disabled={alwaysRestored(f)} on:change={() => toggleFile(f)} />
                <span class="path">{#if f.location}<span class="loc">{f.location}</span>{/if}{f.path}</span>
                {#if alwaysRestored(f)}<span class="tag">{$t('game.restore.alwaysRestored')}</span>{:else if f.excluded}<span class="tag">{tr('leftOut')}</span>{/if}
              </label>
            {/each}
          </div>
        {/if}

        <div class="only">
          <div class="only-text">
            <span>{tr('onlyChosen')}</span>
            {#if onlyChosen}<span class="sub">{tr('onlyChosenHint')}</span>{/if}
          </div>
          <Switch bind:checked={switchOn} label={tr('onlyChosen')} on:change={toggleOnlyChosen} />
        </div>

        <div class="head">
          <label class="cap" for="rules-{field}">{$t('game.ignore.rulesLabel')}</label>
          <button type="button" class="about" class:open={legend} aria-expanded={legend} aria-label={$t('settings.moreAbout', { name: $t('game.ignore.rulesLabel') })} title={$t('common.more')} on:click={() => (legend = !legend)}><Info size={15} /></button>
        </div>
        {#if legend}
          <div class="legend" transition:collapse>
            <dl>
              {#each LEGEND as [rule, means]}<dt><code>{rule}</code></dt><dd>{$t(means)}</dd>{/each}
            </dl>
            {#if severalFolders}<p>{$t('game.ignore.allFolders')}</p>{/if}
          </div>
        {/if}
        <textarea id="rules-{field}" class="box" rows="3" spellcheck="false" placeholder={'Config.gs\n*.log\nlogs/'} bind:value></textarea>
        {#if hasNegation}<p class="warn">{$t('game.restore.negationWarning')}</p>{/if}
      </div>
    {/if}
  </svelte:fragment>
</SettingRow>

<style>
  .holds {
    font-size: var(--text-md);
    color: var(--text-dim);
    white-space: nowrap;
  }
  .edit {
    gap: 5px;
  }
  .editor {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px 0 8px;
  }
  .head {
    display: flex;
    align-items: center;
    min-height: 24px;
  }
  .cap {
    font-size: var(--text-md);
    font-weight: 600;
    color: var(--text-dim);
  }
  .count {
    margin-left: auto;
    font-size: var(--text-md);
    color: var(--text-faint);
  }
  .state {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: var(--text-md);
    color: var(--text-dim);
  }
  .err {
    color: var(--danger-text);
  }
  .files {
    max-height: 296px;
    overflow-y: auto;
    border: 1px solid var(--border);
    border-radius: calc(10px * var(--round, 1));
    background: var(--bg);
  }
  .file {
    display: flex;
    align-items: center;
    gap: 10px;
    min-height: 36px;
    padding: 6px 12px;
    border-top: 1px solid var(--border);
    cursor: pointer;
    font-size: var(--text-sm);
  }
  .file:first-child {
    border-top: 0;
  }
  .file:hover {
    background: var(--bg-hover);
  }
  .path {
    flex: 1;
    min-width: 0;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    word-break: break-all;
  }
  /* The location a file lives in, when the game has more than its save
     folder — the same filename can appear in two of them. */
  .loc {
    margin-right: 6px;
    padding: 0 6px;
    border-radius: 999px;
    background: var(--btn-bg);
    color: var(--text-dim);
    font-family: var(--font-ui, inherit);
    font-size: var(--text-xs);
  }
  /* Only on what is left out: said of every file, it says nothing. */
  .tag {
    flex: none;
    font-size: var(--text-sm);
    color: var(--text-faint);
  }
  .excluded .path {
    text-decoration: line-through;
    color: var(--text-faint);
  }
  .excluded .tag {
    color: var(--warn);
  }
  .only {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 6px 0;
  }
  .only-text {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    font-weight: 600;
  }
  .sub {
    font-size: var(--text-md);
    font-weight: 400;
    color: var(--text-dim);
  }
  .about {
    display: grid;
    place-items: center;
    width: 24px;
    height: 24px;
    margin-left: 4px;
    padding: 0;
    border: 0;
    border-radius: 50%;
    background: transparent;
    color: var(--text-faint);
    cursor: pointer;
  }
  .about:hover,
  .about.open {
    background: var(--bg-hover);
    color: var(--text);
  }
  :global(:root[data-deck='on']) .about {
    width: 38px;
    height: 38px;
  }
  .legend {
    font-size: var(--text-md);
    color: var(--text-dim);
  }
  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 4px 16px;
    margin: 0;
    padding: 2px 0 4px;
  }
  dd {
    margin: 0;
  }
  dt code {
    color: var(--text);
  }
  .legend p {
    padding-bottom: 4px;
  }
  .box {
    width: 100%;
    padding: 10px 12px;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: var(--text-sm);
    line-height: 1.6;
    resize: vertical;
  }
  .warn {
    padding: 2px 0 4px;
    font-size: var(--text-md);
    color: var(--warn);
  }
</style>
