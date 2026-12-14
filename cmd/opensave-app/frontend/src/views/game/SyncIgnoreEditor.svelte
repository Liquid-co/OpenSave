<script>
  // Files that shouldn't sync: a pattern box, and a list of what is actually
  // in the game's folders to tick instead.
  //
  // The pattern box on its own asks you to type a filename you have to
  // already know, for a folder you cannot see, in a syntax you have to learn
  // — and gives no answer until the file turns up on another machine days
  // later. The list marks each file with the verdict the sync engine itself
  // would reach, so the rule and its effect are on screen together.
  import { onDestroy } from 'svelte';
  import { api } from '../../lib/api.js';
  import { addExclusion, addNegation, removeDirectExclusion } from '../../lib/ignorerules.js';
  import { t } from '../../lib/i18n.js';
  import Spinner from '../../components/ui/Spinner.svelte';
  import Chevron from '../../components/ui/Chevron.svelte';
  import MoreInfo from '../../components/ui/MoreInfo.svelte';

  export let game;
  /** The rule text being edited; saved with the rest of the form. */
  export let value = '';
  /** Whether the game has folders besides its save folder. */
  export let severalFolders = false;

  let showFiles = false;
  let saveFiles = null;
  let truncated = false;
  let filesError = '';
  $: excludedCount = (saveFiles ?? []).filter((f) => f.excluded).length;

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
    if (showFiles && saveFiles === null) await refresh(value ?? '');
  }

  // Typing in the box re-judges the list, but not on every keystroke.
  let previewTimer = null;
  let lastPreviewed = null;
  onDestroy(() => clearTimeout(previewTimer));
  $: if (showFiles && value !== lastPreviewed) {
    lastPreviewed = value;
    clearTimeout(previewTimer);
    const text = value ?? '';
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
      await refresh(text);
      const still = (saveFiles ?? []).find((x) => x.path === f.path && x.location === f.location);
      if (still?.excluded) text = addNegation(text, f.path);
    }
    value = text;
    lastPreviewed = text;
    await refresh(text);
  }
</script>

<div class="section">
  <h4>{$t('game.ignore.title')}</h4>
  <!-- What it is, then how the patterns work one click away: printed in full
       it was three paragraphs of grey around one box. -->
  <p class="hint">
    {$t('game.ignore.desc')}
    <MoreInfo>
      {$t('game.ignore.patterns1')}<code>.gitignore</code>{$t('game.ignore.patterns2')}<code>Config.gs</code>{$t('game.ignore.patterns3')}<code>/Config.gs</code>{$t('game.ignore.patterns4')}<code>*.log</code>{$t('game.ignore.patterns5')}<code>logs/</code>{$t('game.ignore.patterns6')}<code>!keep.log</code>{$t('game.ignore.patterns7')}
      <strong>{$t('game.ignore.stillBackedUp1')}</strong>{$t('game.ignore.stillBackedUp2')}
    </MoreInfo>
  </p>
  <textarea
    class="box"
    rows="4"
    spellcheck="false"
    aria-label={$t('game.ignore.title')}
    placeholder={'Config.gs\n*.log\nlogs/'}
    bind:value
  ></textarea>

  <div class="picker-head">
    <button class="btn small" aria-expanded={showFiles} on:click={togglePicker}>
      <Chevron open={showFiles} /> {$t('game.ignore.pick')}
    </button>
    {#if showFiles && saveFiles}
      <span class="hint picker-count">
        {$t('game.ignore.excludedCount', { n: excludedCount, total: saveFiles.length })}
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
          <label class="file-row" class:excluded={f.excluded}>
            <input type="checkbox" checked={f.excluded} on:change={() => toggleFile(f)} />
            <span class="file-name">
              {#if f.location}<span class="file-loc">{f.location}</span>{/if}{f.path}
            </span>
            <span class="verdict">{f.excluded ? $t('game.ignore.wontSync') : $t('game.ignore.syncs')}</span>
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
</style>
