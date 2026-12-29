<script>
  // A colour picker for any accent: a wheel — hue around it, saturation out
  // from its centre — and beside it the colour itself, its hex and how bright
  // it is. Opened by the Appearance section and the theme editor from a button
  // of theirs. on:pick says what was chosen; on:close, that it was left
  // instead: Escape, or a press anywhere else.
  //
  // Drawn at the top of the page, as the app's lists are (ui/Select), and
  // wide rather than tall: hung inside the settings, it was given whatever
  // height the panel had left under its button, and the wheel was squeezed
  // into it.
  import { createEventDispatcher, onDestroy, onMount, tick } from 'svelte';
  import { hsvToHex, hexToHsv, normalizeHex, onAccent } from '../../lib/appearance.js';
  import { t } from '../../lib/i18n.js';
  import { boxOf, pageSize, placeFrom, scrollerOf } from '../../lib/pagesize.js';
  import { pressElsewhere } from '../../lib/elsewhere.js';
  import { portal } from '../../lib/portal.js';
  import { holdsLayer } from '../../lib/dialogs.js';
  import { giveFocusBack } from '../../lib/focusback.js';
  import { unfold } from '../../lib/motion.js';

  export let initial = '#8a63f4';
  /** Which edge of its button it lines up with. */
  export let align = 'right';
  /** What choosing says: adding a colour to the accents, or using one. */
  export let confirm = '';

  const dispatch = createEventDispatcher();
  let { h, s, v } = hexToHsv(initial);
  let wheel;
  let hexText = hsvToHex(h, s, v);
  let dragging = false;

  $: hex = hsvToHex(h, s, v);
  $: if (!hexFocused) hexText = hex;
  // The marker sits where the colour is: angle from the top, clockwise, as
  // the conic gradient draws hue; distance from the centre for saturation.
  $: markerX = 50 + 50 * s * Math.sin((h * Math.PI) / 180);
  $: markerY = 50 - 50 * s * Math.cos((h * Math.PI) / 180);
  let hexFocused = false;

  function pickAt(e) {
    const r = wheel.getBoundingClientRect();
    const dx = e.clientX - (r.left + r.width / 2);
    const dy = e.clientY - (r.top + r.height / 2);
    h = ((Math.atan2(dx, -dy) * 180) / Math.PI + 360) % 360;
    s = Math.min(1, Math.hypot(dx, dy) / (r.width / 2));
  }

  function down(e) {
    dragging = true;
    wheel.setPointerCapture?.(e.pointerId);
    pickAt(e);
  }
  const move = (e) => dragging && pickAt(e);
  const up = () => (dragging = false);

  // Arrows move around the wheel (left/right) and in and out (up/down).
  function wheelKey(e) {
    const step = e.shiftKey ? 15 : 3;
    if (e.key === 'ArrowLeft') h = (h - step + 360) % 360;
    else if (e.key === 'ArrowRight') h = (h + step) % 360;
    else if (e.key === 'ArrowUp') s = Math.min(1, s + step / 100);
    else if (e.key === 'ArrowDown') s = Math.max(0, s - step / 100);
    else return;
    e.preventDefault();
  }

  function typed() {
    const n = normalizeHex(hexText);
    if (n) ({ h, s, v } = hexToHsv(n));
  }

  // ── Where it is ──
  // Beside its button: the control in the element this is written in.
  let mark;
  let pop;
  let at = null;
  let side = align;
  let placedBy = '';
  let stopPresses;
  let view;
  let opener;
  let gone = false;
  const spot = () => {
    const c = boxOf(mark.parentElement);
    const { width, height } = pageSize();
    return [c.left, c.top, width, height].join(' ');
  };
  function put() {
    placedBy = spot();
    const control = boxOf(mark.parentElement);
    const size = { width: pop.offsetWidth, height: pop.offsetHeight };
    // Its button can have wrapped to the start of a line, where a panel lined
    // up with its right edge reaches out over whatever is beside the page.
    const over = control.right - size.width < boxOf(scrollerOf(mark)).left;
    side = align === 'right' && !over ? 'right' : 'left';
    at = placeFrom(control, size, { align: side });
  }
  // It keeps to its button while the page glides to a stop or the window is
  // resized, and goes once the button has gone from view.
  function follow() {
    if (gone || !mark?.isConnected) return;
    if (spot() !== placedBy) put();
    requestAnimationFrame(follow);
  }
  onMount(async () => {
    opener = document.activeElement;
    const control = mark.parentElement;
    stopPresses = pressElsewhere(pop, { close: () => dispatch('close'), control });
    put();
    let seen = false;
    view = new IntersectionObserver(([e]) => {
      if (e.isIntersecting) seen = true;
      else if (seen) dispatch('close');
    });
    view.observe(control);
    follow();
    // Once it is where it goes: focused before that, the page scrolls to
    // where it was.
    await tick();
    wheel?.focus({ preventScroll: true });
  });
  onDestroy(() => {
    gone = true;
    stopPresses?.destroy();
    view?.disconnect();
    giveFocusBack(opener, pop);
  });

  function popKey(e) {
    // Closes this alone: the window it is open in closes on Escape too.
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      dispatch('close');
    } else if (e.key === 'Tab') {
      // Round and round in here: it is drawn after everything else on the
      // page, so there is nothing to go on to.
      const all = [...pop.querySelectorAll('[tabindex="0"], input, button')];
      const end = e.shiftKey ? all[0] : all.at(-1);
      if (document.activeElement !== end) return;
      e.preventDefault();
      (e.shiftKey ? all.at(-1) : all[0]).focus();
    }
  }
</script>

<span hidden bind:this={mark}></span>
<div
  class="wheel-pop"
  use:portal
  use:holdsLayer
  bind:this={pop}
  style:left={at ? `${at.left}px` : null}
  style:top={at ? `${at.top}px` : null}
  style:max-height={at ? `${at.room}px` : null}
  role="dialog"
  tabindex="-1"
  aria-label={$t('colourWheel.aria')}
  on:keydown={popKey}
  in:unfold|global={{ origin: `top ${side}`, duration: 140, y: -4 }}
  out:unfold|global={{ origin: `${at?.up ? 'bottom' : 'top'} ${side}`, duration: 110, y: at?.up ? 4 : -4 }}
>
  <div
    class="wheel"
    bind:this={wheel}
    role="slider"
    tabindex="0"
    aria-label={$t('colourWheel.wheel')}
    aria-valuetext={hex}
    aria-valuenow={Math.round(h)}
    aria-valuemin="0"
    aria-valuemax="360"
    style="--dim: {1 - v}"
    on:pointerdown={down}
    on:pointermove={move}
    on:pointerup={up}
    on:pointercancel={up}
    on:keydown={wheelKey}
  >
    <span class="marker" style="left: {markerX}%; top: {markerY}%; background: {hex}"></span>
  </div>

  <div class="side">
    <span class="preview" style="background: {hex}; color: {onAccent(hex)}" aria-hidden="true">Aa</span>
    <input
      class="hex"
      aria-label={$t('colourWheel.hex')}
      spellcheck="false"
      maxlength="7"
      bind:value={hexText}
      on:input={typed}
      on:focus={() => (hexFocused = true)}
      on:blur={() => ((hexFocused = false), (hexText = hex))}
      on:keydown={(e) => e.key === 'Enter' && dispatch('pick', hex)}
    />
    <label class="value">
      <span class="what">{$t('colourWheel.brightness')}<span class="much">{Math.round(v * 100)}%</span></span>
      <input type="range" min="0" max="1" step="0.01" bind:value={v} style="--full: {hsvToHex(h, s, 1)}" />
    </label>
    <div class="actions">
      <button type="button" class="btn small ghost" on:click={() => dispatch('close')}>{$t('common.cancel')}</button>
      <button type="button" class="btn small primary" on:click={() => dispatch('pick', hex)}>{confirm || $t('colourWheel.add')}</button>
    </div>
  </div>
</div>

<style>
  /* As the app's own lists and menus are drawn (ui/Select). */
  .wheel-pop {
    position: fixed;
    left: 0;
    top: 0;
    z-index: 140;
    box-sizing: border-box;
    display: flex;
    gap: 18px;
    padding: 16px;
    background: var(--bg-raised);
    border: 1px solid var(--border-strong);
    border-radius: calc(14px * var(--round, 1));
    box-shadow: var(--shadow);
    overflow-y: auto;
    overscroll-behavior: contain;
    outline: none;
  }
  .wheel {
    position: relative;
    /* A circle whatever room there is. */
    flex: none;
    width: 184px;
    height: 184px;
    border-radius: 50%;
    cursor: crosshair;
    touch-action: none;
    /* White at the centre fading out to the full hue at the rim, darkened
       as a whole by the brightness beside it. */
    background:
      radial-gradient(closest-side, #fff, rgba(255, 255, 255, 0)),
      conic-gradient(#f00, #ff0, #0f0, #0ff, #00f, #f0f, #f00);
    forced-color-adjust: none;
  }
  .wheel::after {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: 50%;
    background: rgba(0, 0, 0, var(--dim));
    /* A soft edge, so the rim reads against a dark panel and a light one. */
    box-shadow: inset 0 0 0 1px rgba(127, 127, 127, 0.35);
    pointer-events: none;
  }
  .wheel:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 3px;
  }
  .marker {
    position: absolute;
    z-index: 1;
    box-sizing: border-box;
    width: 20px;
    height: 20px;
    border-radius: 50%;
    transform: translate(-50%, -50%);
    border: 3px solid #fff;
    box-shadow:
      0 0 0 1px rgba(0, 0, 0, 0.3),
      0 2px 6px rgba(0, 0, 0, 0.4);
    pointer-events: none;
  }

  .side {
    display: flex;
    flex-direction: column;
    gap: 10px;
    width: 188px;
    min-width: 0;
  }
  /* What the colour looks like with words on it, as a button would be. */
  .preview {
    flex: none;
    display: grid;
    place-items: center;
    height: 40px;
    border-radius: calc(9px * var(--round, 1));
    box-shadow: inset 0 0 0 1px rgba(127, 127, 127, 0.25);
    font-size: var(--text-md);
    font-weight: 600;
    forced-color-adjust: none;
  }
  .hex {
    flex: none;
    box-sizing: border-box;
    width: 100%;
    height: 36px;
    padding: 0 12px;
    background: var(--bg);
    border: 1px solid var(--border-strong);
    border-radius: calc(9px * var(--round, 1));
    color: var(--text);
    font-family: var(--font-mono, ui-monospace, monospace);
    font-size: var(--text-md);
  }
  .value {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-top: 2px;
  }
  .what {
    display: flex;
    justify-content: space-between;
    font-size: var(--text-sm);
    color: var(--text-dim);
  }
  .much {
    color: var(--text-faint);
    font-variant-numeric: tabular-nums;
  }
  /* As the theme editor's sliders, its track running from black to the
     colour at its brightest. */
  .value input {
    appearance: none;
    -webkit-appearance: none;
    width: 100%;
    height: 6px;
    margin: 0;
    border-radius: 999px;
    background: linear-gradient(90deg, #000, var(--full));
    box-shadow: 0 0 0 1px rgba(127, 127, 127, 0.25);
    cursor: pointer;
    forced-color-adjust: none;
  }
  .value input::-webkit-slider-thumb {
    -webkit-appearance: none;
    width: 18px;
    height: 18px;
    border-radius: 50%;
    background: #fff;
    box-shadow:
      0 0 0 1px rgba(0, 0, 0, 0.25),
      0 2px 6px rgba(0, 0, 0, 0.35);
    transition: transform 0.15s;
  }
  .value input:active::-webkit-slider-thumb {
    transform: scale(1.15);
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
    margin-top: auto;
  }
</style>
