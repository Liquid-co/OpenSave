<script>
  // Using OpenSave from a gamepad, on this device (lib/controller.js): on,
  // off, or when one is in use; the Steam Deck layout; and what the buttons
  // do. Kept with the appearance in local storage: it is about this screen
  // and what is in the hands in front of it.
  import SettingGroup from '../../../components/ui/SettingGroup.svelte';
  import SettingRow from '../../../components/ui/SettingRow.svelte';
  import Segmented from '../../../components/ui/Segmented.svelte';
  import ControllerButtons from '../ControllerButtons.svelte';
  import { t } from '../../../lib/i18n.js';
  import { appearance } from '../../../lib/appearance.js';
  import { settings } from '../../../lib/stores.js';
  import { CONTROLLER_MODES, controllerOn, padUsed } from '../../../lib/controller.js';
  import { DECK_LAYOUTS, deckOn } from '../../../lib/decklayout.js';

  const set = (patch) => appearance.update((a) => ({ ...a, ...patch }));
  $: modes = Object.keys(CONTROLLER_MODES).map((id) => ({ id, label: $t('controller.mode.' + id) }));
  $: layouts = DECK_LAYOUTS.map((id) => ({ id, label: $t('settings.controller.deckLayout.' + id) }));

  // Said only where the choice does not say it: on Automatic, whether it is
  // on now.
  $: active = controllerOn($appearance.controller, { deviceType: $settings?.deviceType, used: $padUsed });
  $: state = $deckOn ? $t('settings.controller.onInDeck') : $appearance.controller !== 'auto' ? '' : $t(active ? 'settings.controller.onNow' : 'settings.controller.auto');
</script>

<SettingGroup>
  <SettingRow id="controller" label={$t('settings.controller.use')} hint={state}>
    <Segmented options={modes} value={$appearance.controller} disabled={$deckOn} label={$t('settings.controller.use')} on:change={(e) => set({ controller: e.detail })} />
  </SettingRow>
  <SettingRow id="deckLayout" label={$t('settings.controller.deckLayout')} hint={$t('settings.controller.deckLayoutHint')}>
    <Segmented options={layouts} value={$appearance.deckLayout} label={$t('settings.controller.deckLayout')} on:change={(e) => set({ deckLayout: e.detail })} />
  </SettingRow>
</SettingGroup>

<SettingGroup title={$t('settings.controller.buttonsAria')}>
  <ControllerButtons />
</SettingGroup>
