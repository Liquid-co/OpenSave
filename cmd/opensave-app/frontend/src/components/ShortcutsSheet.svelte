<script>
  // "?": every keyboard shortcut, from the same list the handler uses.
  import Keyboard from 'lucide-svelte/icons/keyboard';
  import Modal from './ui/Modal.svelte';
  import { SHORTCUTS, PAGES, PAGE_LABEL_KEYS } from '../lib/shortcuts.js';
  import { t as i18n } from '../lib/i18n.js';
  import { appearance } from '../lib/appearance.js';

  export let onClose = () => {};
  const isMac = /Mac/i.test(globalThis.navigator?.platform ?? '');
  const show = (keys) => (isMac ? keys.replace('Alt ←', '⌘ [').replace('Ctrl', '⌘') : keys);

  // The entries' wording is written in lib/shortcuts.js, in English; the same
  // entries are said here from their keys, translated. The Ctrl 1…6 entries
  // name pages, by the same keys the sidebar shows them by.
  const WHAT = {
    'Ctrl K': 'shortcuts.jumpTo',
    'Ctrl F': 'shortcuts.searchPage',
    'Ctrl B': 'shortcuts.sidebar',
    'Ctrl ,': 'shortcuts.openSettings',
    'Alt ←': 'shortcuts.back',
    '← → ↑ ↓': 'shortcuts.moveGames',
    'Shift F10': 'shortcuts.actionsForGame',
    '?': 'shortcuts.thisList',
    Esc: 'shortcuts.closeDialog'
  };
  // Under "Go to" a page is said by its name alone.
  const what = (translate, keys) => {
    const n = /^Ctrl ([1-9])$/.exec(keys);
    if (n && PAGES[Number(n[1]) - 1]) return translate(PAGE_LABEL_KEYS[PAGES[Number(n[1]) - 1].id]);
    return translate(WHAT[keys] ?? keys);
  };

  // In groups, so the list is read by what you want to do: a flat column of
  // fifteen was a list to search.
  const GROUP_OF = (keys) =>
    /^Ctrl [1-9]$/.test(keys) || keys === 'Ctrl ,' || keys === 'Alt ←' ? 'goTo' : keys === 'Ctrl K' || keys === 'Ctrl F' ? 'find' : keys === '← → ↑ ↓' || keys === 'Shift F10' ? 'library' : 'anywhere';
  const GROUPS = ['find', 'goTo', 'library', 'anywhere'];
  const inUse = SHORTCUTS.filter(([keys]) => keys !== 'Alt ←' || $appearance.keepPlace);
  const grouped = GROUPS.map((g) => [g, inUse.filter(([keys]) => GROUP_OF(keys) === g)]).filter(([, list]) => list.length);
</script>

<Modal title={$i18n('shortcuts.title')} icon={Keyboard} {onClose} width={640} height="auto">
  <div class="groups">
    {#each grouped as [group, list] (group)}
      <section>
        <h3>{$i18n('shortcuts.group.' + group)}</h3>
        <dl>
          {#each list as [keys]}
            <dt>{#each show(keys).split(' ') as k}<kbd>{k}</kbd>{/each}</dt>
            <dd>{what($i18n, keys)}</dd>
          {/each}
        </dl>
      </section>
    {/each}
  </div>
</Modal>

<style>
  .groups {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
    gap: 20px 28px;
    padding: 18px 22px 22px;
  }
  h3 {
    margin-bottom: 8px;
    font-size: var(--text-xs);
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--text-faint);
  }
  dl {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: 8px 14px;
    align-items: center;
  }
  dt {
    display: flex;
    gap: 4px;
  }
  dd {
    color: var(--text-dim);
    font-size: var(--text-md);
  }
  kbd {
    min-width: 24px;
    text-align: center;
    font: inherit;
    font-size: var(--text-xs);
    font-weight: 600;
    padding: 3px 7px;
    border: 1px solid var(--border-strong);
    border-bottom-width: 2px;
    border-radius: calc(6px * var(--round, 1));
    background: var(--bg);
    color: var(--text);
  }
</style>
