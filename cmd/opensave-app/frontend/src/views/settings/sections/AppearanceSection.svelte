<script>
  // Appearance, for this device: theme, accent, the game page's own colours,
  // the Library's background, the sidebar, size, motion and the Library's
  // look. Applied as they are chosen (lib/appearance.js); none of it waits on
  // the daemon.
  import Select from '../../../components/ui/Select.svelte';
  import SettingGroup from '../../../components/ui/SettingGroup.svelte';
  import SettingRow from '../../../components/ui/SettingRow.svelte';
  import Switch from '../../../components/ui/Switch.svelte';
  import Segmented from '../../../components/ui/Segmented.svelte';
  import LibraryViewOptions from '../../home/LibraryViewOptions.svelte';
  import AccentWheel from '../AccentWheel.svelte';
  import Check from 'lucide-svelte/icons/check';
  import Moon from 'lucide-svelte/icons/moon';
  import Sun from 'lucide-svelte/icons/sun';
  import MonitorCog from 'lucide-svelte/icons/monitor-cog';
  import Plus from 'lucide-svelte/icons/plus';
  import X from 'lucide-svelte/icons/x';
  import { appearance, THEMES, ACCENTS, SCALES, BACKDROPS, THEME_ACCENT, SYSTEM_ACCENT, onAccent, accentHex, withCustomAccent, withoutCustomAccent, lookOf } from '../../../lib/appearance.js';
  import { themeFromLook } from '../../../lib/customthemes.js';
  import { readThemeFile } from '../../../lib/themefiles.js';
  import { toast, systemAccentColour } from '../../../lib/stores.js';
  import ThemeEditor from '../ThemeEditor.svelte';
  import Upload from 'lucide-svelte/icons/upload';
  import { hasBoth } from '../../../lib/themes.js';
  import { forcedColors } from '../../../lib/motion.js';
  import { deckOn } from '../../../lib/decklayout.js';
  import ThemeCards from '../ThemeCards.svelte';
  import { systemReducesMotion } from '../../../lib/motion.js';
  import { sidebar, chooseSidebar, SIDEBAR_MODES } from '../../../lib/shell.js';
  import { t } from '../../../lib/i18n.js';
  import { native } from '../../../lib/api.js';

  const set = (patch) => appearance.update((v) => ({ ...v, ...patch }));
  const themeIcons = { dark: Moon, light: Sun, system: MonitorCog };

  $: themeOptions = Object.keys(THEMES).map((id) => ({ id, label: $t('appearance.theme.' + id), icon: themeIcons[id] }));
  // The look in use, for the theme's own accent and for saying which kind a
  // one-kind theme is.
  $: inUse = lookOf($appearance, globalThis.matchMedia?.('(prefers-color-scheme: dark)').matches ?? true);
  $: look = inUse.look;
  $: themeName = inUse.theme ? inUse.theme.name : $t('theme.name.' + $appearance.family);

  // ── Making and changing themes ──
  // The editor takes the section's place until it is done with (saved or
  // not); an imported theme opens in it first, to be looked at before it is
  // kept.
  let editing = null; // {theme, isNew}
  let top;
  function edit(theme, isNew) {
    editing = { theme, isNew };
    top?.closest('.body')?.scrollTo({ top: 0 });
  }
  let fileInput;
  async function imported(e) {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = '';
    const { theme, error } = await readThemeFile(file);
    if (error) toast($t(error), 'error');
    else edit(theme, true);
  }
  $: both = hasBoth($appearance.family);
  $: backdropOptions = Object.keys(BACKDROPS).map((id) => ({ id, label: $t('appearance.backdrop.' + id) }));
  $: sidebarOptions = SIDEBAR_MODES.map((id) => ({ id, label: $t('shell.sidebar.' + id) }));

  // The colour wheel, open beside its button until a colour is added or it
  // is dismissed: Escape, or a click anywhere else.
  let wheelOpen = false;
  let pickerEl;
  const addColour = (e) => {
    appearance.update((v) => withCustomAccent(v, e.detail));
    wheelOpen = false;
  };
  const removeColour = (hex) => appearance.update((v) => withoutCustomAccent(v, hex));
  function outside(e) {
    if (wheelOpen && pickerEl && !pickerEl.contains(e.target)) wheelOpen = false;
  }

  // The way back to the classic interface (cmd/opensave-app/interface.go),
  // while this one is being tried. Offered only in the app, and only in a
  // build that has it. The window reloads into it, so the call comes back
  // only if the switch was refused.
  let interfaces = null;
  native
    .interfaces()
    .then((v) => (interfaces = v))
    .catch(() => {});
  async function useClassic() {
    try {
      await native.useInterface('classic');
    } catch (e) {
      toast($t('settings.interface.failed', { error: e?.message ?? String(e) }), 'error');
    }
  }
</script>

<svelte:window on:pointerdown={outside} on:keydown={(e) => wheelOpen && e.key === 'Escape' && (e.stopPropagation(), (wheelOpen = false))} />

<span bind:this={top}></span>
{#if editing}
  <ThemeEditor theme={editing.theme} isNew={editing.isNew} on:done={() => (editing = null)} />
{:else}
{#if interfaces?.available?.includes('classic')}
  <SettingGroup title={$t('settings.interface.title')}>
    <SettingRow id="interface" label={$t('settings.interface.classic')} hint={$t('settings.interface.classicHint')}>
      <button class="btn small" on:click={useClassic}>{$t('settings.interface.useClassic')}</button>
    </SettingRow>
  </SettingGroup>
{/if}
<SettingGroup title={$t('settings.appearance.theme')}>
  <SettingRow id="theme" label={$t('settings.appearance.themes')} hint={$t('settings.appearance.themesHint')} under>
    <div class="theme-tools">
      <button class="btn small ghost" on:click={() => fileInput.click()}><Upload size={14} />{$t('themeEditor.import')}</button>
      <input class="file" type="file" accept=".opensave-theme,.json,application/json" bind:this={fileInput} on:change={imported} />
    </div>
    {#if $forcedColors}<p class="hc-note">{$t('settings.appearance.highContrast')}</p>{/if}
    <ThemeCards on:create={() => edit({ ...themeFromLook(look), name: '' }, true)} on:edit={(e) => edit(e.detail, false)} />
  </SettingRow>
  <SettingRow id="sameLook" label={$t('settings.appearance.sameLook')} hint={$t('settings.appearance.sameLookHint')}>
    <Switch checked={$appearance.sameLook} label={$t('settings.appearance.sameLook')} on:change={(e) => set({ sameLook: e.detail })} />
  </SettingRow>
  <SettingRow id="lightDark" label={$t('settings.appearance.lightDark')} hint={both ? $t('settings.appearance.lightDarkHint') : $t(look.kind === 'dark' ? 'settings.appearance.onlyDark' : 'settings.appearance.onlyLight', { theme: themeName })}>
    <Segmented options={themeOptions} value={$appearance.theme} disabled={!both} label={$t('settings.appearance.lightDark')} on:change={(e) => set({ theme: e.detail })} />
  </SettingRow>
  <SettingRow id="accent" label={$t('settings.appearance.accent')} under>
    <div class="swatches" role="radiogroup" aria-label={$t('settings.appearance.accent')}>
      <button
        class="swatch own"
        role="radio"
        aria-checked={$appearance.accent === THEME_ACCENT}
        aria-label={$t('settings.appearance.themeAccent')}
        title={$t('settings.appearance.themeAccent')}
        style="--swatch: {look.accent}; --swatch-on: {onAccent(look.accent)}"
        on:click={() => set({ accent: THEME_ACCENT })}
      >
        {#if $appearance.accent === THEME_ACCENT}<Check size={14} strokeWidth={3} />{:else}<span class="own-mark">T</span>{/if}
      </button>
      {#if $systemAccentColour || $appearance.accent === SYSTEM_ACCENT}
        {@const sys = $systemAccentColour || look.accent}
        <button
          class="swatch own"
          role="radio"
          aria-checked={$appearance.accent === SYSTEM_ACCENT}
          aria-label={$t('settings.appearance.systemAccent')}
          title={$t('settings.appearance.systemAccentHint')}
          style="--swatch: {sys}; --swatch-on: {onAccent(sys)}"
          on:click={() => set({ accent: SYSTEM_ACCENT })}
        >
          {#if $appearance.accent === SYSTEM_ACCENT}<Check size={14} strokeWidth={3} />{:else}<span class="own-mark">W</span>{/if}
        </button>
      {/if}
      <span class="sep" aria-hidden="true"></span>
      {#each Object.entries(ACCENTS) as [id, a]}
        <button
          class="swatch"
          role="radio"
          aria-checked={$appearance.accent === id}
          aria-label={$t('appearance.accent.' + id)}
          title={$t('appearance.accent.' + id)}
          style="--swatch: {a.hex}; --swatch-on: {onAccent(a.hex)}"
          on:click={() => set({ accent: id })}
        >
          {#if $appearance.accent === id}<Check size={14} strokeWidth={3} />{/if}
        </button>
      {/each}
      {#each $appearance.customAccents as hex (hex)}
        <span class="custom">
          <button
            class="swatch"
            role="radio"
            aria-checked={$appearance.accent === hex}
            aria-label={$t('settings.appearance.yourColour', { hex })}
            title={$t('settings.appearance.colourDeleteHint', { hex })}
            style="--swatch: {hex}; --swatch-on: {onAccent(hex)}"
            on:click={() => set({ accent: hex })}
            on:keydown={(e) => (e.key === 'Delete' || e.key === 'Backspace') && removeColour(hex)}
          >
            {#if $appearance.accent === hex}<Check size={14} strokeWidth={3} />{/if}
          </button>
          <button class="remove" tabindex="-1" aria-label={$t('settings.appearance.removeColour', { hex })} title={$t('settings.appearance.remove')} on:click={() => removeColour(hex)}>
            <X size={10} strokeWidth={3} />
          </button>
        </span>
      {/each}
      <span class="picker" bind:this={pickerEl}>
        <button
          class="swatch wheel-button"
          aria-label={$t('settings.appearance.pickAnyColour')}
          title={$t('settings.appearance.pickAnyColour')}
          aria-haspopup="dialog"
          aria-expanded={wheelOpen}
          on:click={() => (wheelOpen = !wheelOpen)}
        >
          <Plus size={14} strokeWidth={3} />
        </button>
        {#if wheelOpen}
          <AccentWheel initial={accentHex($appearance.accent, look.accent)} on:pick={addColour} on:close={() => (wheelOpen = false)} />
        {/if}
      </span>
    </div>
  </SettingRow>
  <SettingRow id="coverColours" label={$t('settings.appearance.coverColours')} hint={$t('settings.appearance.coverColoursHint')}>
    <Switch checked={$appearance.coverColours} label={$t('settings.appearance.coverColours')} on:change={(e) => set({ coverColours: e.detail })} />
  </SettingRow>
</SettingGroup>

<SettingGroup title={$t('settings.appearance.layout')}>
  <SettingRow id="backdrop" label={$t('settings.appearance.backdrop')}>
    <Segmented options={backdropOptions} value={$appearance.backdrop} label={$t('settings.appearance.backdrop')} on:change={(e) => set({ backdrop: e.detail })} />
  </SettingRow>
  <SettingRow id="backdropCycle" label={$t('settings.appearance.backdropCycle')} hint={$t('settings.appearance.backdropCycleHint')}>
    <Switch checked={$appearance.backdropCycle} disabled={$appearance.backdrop !== 'cover'} label={$t('settings.appearance.backdropCycle')} on:change={(e) => set({ backdropCycle: e.detail })} />
  </SettingRow>
  <!-- The Steam Deck layout has no sidebar, and its own Library. -->
  {#if !$deckOn}
    <SettingRow id="sidebar" label={$t('settings.appearance.sidebar')}>
      <Segmented options={sidebarOptions} value={$sidebar.mode} label={$t('settings.appearance.sidebar')} on:change={(e) => sidebar.update((v) => chooseSidebar(v, e.detail))} />
    </SettingRow>
  {/if}
  <SettingRow id="size" label={$t('settings.appearance.size')} control="s-scale">
    <Select
      id="s-scale"
      value={$appearance.scale}
      options={SCALES.map((s) => ({ value: s, label: `${Math.round(s * 100)}%${s === 1 ? ` ${$t('settings.appearance.scaleDefault')}` : ''}` }))}
      on:change={(e) => set({ scale: e.detail })}
    />
  </SettingRow>
  <SettingRow id="animations" label={$t('settings.appearance.animations')}>
    <svelte:fragment slot="hint">
      {$t('settings.appearance.animationsHint')}
      {#if $systemReducesMotion}{$t('settings.appearance.reducedMotion')}{/if}
    </svelte:fragment>
    <Switch checked={$appearance.motion} label={$t('settings.appearance.animations')} on:change={(e) => set({ motion: e.detail })} />
  </SettingRow>
</SettingGroup>

{#if !$deckOn}
  <SettingGroup title={$t('settings.general.library')}>
    <SettingRow id="library" label={$t('settings.appearance.libraryLayout')} hint={$t('settings.general.libraryHint')} under>
      <LibraryViewOptions />
    </SettingRow>
  </SettingGroup>
{/if}
{/if}

<style>
  .theme-tools {
    display: flex;
    justify-content: flex-end;
    margin: -34px 0 8px;
  }
  .file {
    display: none;
  }
  .swatches {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    padding: 3px 0;
  }
  .swatch {
    width: 28px;
    height: 28px;
    border-radius: 50%;
    border: none;
    background: var(--swatch);
    color: var(--swatch-on);
    display: grid;
    place-items: center;
    cursor: pointer;
    box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.15);
    transition: transform 0.16s cubic-bezier(0.2, 0.7, 0.2, 1.4);
  }
  .swatch:hover {
    transform: scale(1.08);
  }
  .swatch:active {
    transform: scale(0.92);
    transition-duration: 0.06s;
  }
  .swatch :global(svg) {
    animation: tick-pop 0.24s cubic-bezier(0.2, 0.7, 0.2, 1.5) backwards;
  }
  @keyframes tick-pop {
    from {
      transform: scale(0.3);
    }
  }
  .swatch[aria-checked='true'] {
    box-shadow:
      0 0 0 2px var(--bg-raised),
      0 0 0 4px var(--swatch);
  }
  /* The theme's own: its colour, marked so it reads as "whatever the theme
     has" rather than one more colour. */
  /* At full strength: dimmed, the letter fell under 4.5:1 on its swatch. */
  .hc-note {
    margin: 0 0 12px;
    font-size: var(--text-md);
    color: var(--text-dim);
  }
  .own-mark {
    font-size: var(--text-xs);
    font-weight: 800;
  }
  .sep {
    width: 1px;
    height: 20px;
    align-self: center;
    margin: 0 2px;
    background: var(--border-strong);
  }
  .custom,
  .picker {
    position: relative;
    display: inline-flex;
  }
  .remove {
    position: absolute;
    top: -5px;
    right: -5px;
    width: 15px;
    height: 15px;
    padding: 0;
    border-radius: 50%;
    border: 1px solid var(--border-strong);
    background: var(--bg-raised);
    color: var(--text-dim);
    display: grid;
    place-items: center;
    cursor: pointer;
    opacity: 0;
    transition: opacity 0.12s;
  }
  .custom:hover .remove,
  .custom:focus-within .remove {
    opacity: 1;
  }
  .wheel-button {
    background:
      radial-gradient(closest-side, rgba(255, 255, 255, 0.55), rgba(255, 255, 255, 0)),
      conic-gradient(#f00, #ff0, #0f0, #0ff, #00f, #f0f, #f00);
    color: #fff;
  }
  .wheel-button :global(svg) {
    filter: drop-shadow(0 0 2px rgba(0, 0, 0, 0.7));
    animation: none;
  }
  .wheel-button[aria-expanded='true'] {
    box-shadow:
      0 0 0 2px var(--bg-raised),
      0 0 0 4px var(--border-strong);
  }
</style>
