<script>
  // What each button of a gamepad does, in the order someone reaches for
  // them, as rows of the settings menu: what it does, then the button. The
  // Steam Deck layout gives Menu and Y jobs of their own (lib/decklayout.js).
  import { t } from '../../lib/i18n.js';
  import { deckOn } from '../../lib/decklayout.js';

  $: moves = { keys: [$t('settings.controller.dpad'), $t('settings.controller.leftStick'), $t('settings.controller.arrowKeys')], does: $t('settings.controller.move') };
  $: BUTTONS = $deckOn
    ? [
        moves,
        { keys: ['A'], does: $t('settings.controller.press') },
        { keys: ['B'], does: $t('settings.controller.close') },
        { keys: ['X'], does: $t('settings.controller.deckX') },
        { keys: ['Y'], does: $t('settings.controller.deckY') },
        { keys: ['☰'], does: $t('settings.controller.deckMenu') },
        { keys: ['L1', 'R1'], does: $t('settings.controller.deckTabs') },
        { keys: ['L2', 'R2'], does: $t('settings.controller.deckTriggers') },
        { keys: [$t('settings.controller.rightStick')], does: $t('settings.controller.deckScroll') }
      ]
    : [
        moves,
        { keys: ['A'], does: $t('settings.controller.press') },
        { keys: ['B'], does: $t('settings.controller.close') },
        { keys: ['X'], does: $t('settings.controller.menu') },
        { keys: ['Y', 'Start'], does: $t('settings.controller.quickSwitcher') },
        { keys: ['LB', 'RB'], does: $t('settings.controller.page') }
      ];
</script>

<dl id="set-controllerButtons">
  {#each BUTTONS as b}
    <div>
      <dt>{b.does}</dt>
      <dd>{#each b.keys as k}<kbd>{k}</kbd>{/each}</dd>
    </div>
  {/each}
</dl>

<style>
  dl {
    padding: 6px 18px;
    border-radius: calc(11px * var(--round, 1));
    transition: background 0.6s;
  }
  dl:global(.found) {
    background: rgba(var(--accent-rgb), 0.1);
    transition: none;
  }
  div {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px 24px;
    min-height: 38px;
  }
  dd {
    flex: none;
    display: flex;
    gap: 6px;
  }
  kbd {
    min-width: 28px;
    padding: 2px 8px;
    border: 1px solid var(--border-strong);
    border-bottom-width: 2px;
    border-radius: calc(6px * var(--round, 1));
    background: var(--bg);
    color: var(--text);
    font: inherit;
    font-size: var(--text-sm);
    font-weight: 600;
    text-align: center;
    white-space: nowrap;
  }
</style>
