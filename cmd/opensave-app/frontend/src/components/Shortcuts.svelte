<script>
  // The keyboard: listens for the shortcuts in lib/shortcuts.js and owns the
  // two things they open, the Ctrl+K palette and the list of shortcuts.
  import { navigate, goBack } from '../lib/stores.js';
  import { appearance } from '../lib/appearance.js';
  import { backOut } from '../lib/controller.js';
  import { matchShortcut, paletteOpen, shortcutsOpen } from '../lib/shortcuts.js';
  import { sidebar, toggleSidebarHidden } from '../lib/shell.js';
  import { contextMenu } from '../lib/contextmenu.js';
  import CommandPalette from './CommandPalette.svelte';
  import ShortcutsSheet from './ShortcutsSheet.svelte';

  // Ctrl+F finds in whatever is in front: a dialog's search box if a dialog
  // is open, else the page's, else the sidebar's library filter — so it
  // always lands somewhere, and never in a box hidden behind a dialog.
  function find() {
    const dialogs = document.querySelectorAll('.overlay, [role="dialog"]');
    const top = dialogs[dialogs.length - 1];
    const box = top ? top.querySelector('[data-find]') : document.querySelector('[data-find]') ?? document.querySelector('[data-find-fallback]');
    if (!box) return;
    box.focus();
    box.select?.();
  }

  function onKeydown(e) {
    const action = matchShortcut(e);
    if (!action) return;
    // The palette takes its own keys; a second Ctrl+K closes it.
    if ($paletteOpen && action !== 'palette') return;
    if (action === 'back' && !$appearance.keepPlace) return;
    e.preventDefault();
    if (action === 'back') return backOut(goBack);
    contextMenu.set(null);
    if (action === 'palette') paletteOpen.update((open) => !open);
    else if (action === 'help') shortcutsOpen.set(true);
    else if (action === 'find') find();
    else if (action === 'sidebar') sidebar.update(toggleSidebarHidden);
    else if (action.startsWith('go:')) navigate(action.slice(3));
  }

  // The mouse's back button. The press and the release are both kept from the
  // browser, which has a history of its own and would leave the app.
  const MOUSE_BACK = 3;
  function onMouse(e) {
    if (e.button !== MOUSE_BACK) return;
    e.preventDefault();
    if (e.type === 'mouseup' && $appearance.keepPlace) backOut(goBack);
  }
</script>

<svelte:window on:keydown={onKeydown} on:mousedown={onMouse} on:mouseup={onMouse} />

{#if $paletteOpen}
  <CommandPalette
    on:close={() => paletteOpen.set(false)}
    on:help={() => {
      paletteOpen.set(false);
      shortcutsOpen.set(true);
    }}
  />
{/if}
{#if $shortcutsOpen}
  <ShortcutsSheet onClose={() => shortcutsOpen.set(false)} />
{/if}
