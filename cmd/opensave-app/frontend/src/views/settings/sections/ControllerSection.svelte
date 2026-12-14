<script>
  // Using OpenSave from a gamepad: on, off, or when one is in use, and what
  // its buttons do. See views/settings/ControllerOptions.svelte.
  import SettingGroup from '../../../components/ui/SettingGroup.svelte';
  import SettingRow from '../../../components/ui/SettingRow.svelte';
  import ControllerOptions from '../ControllerOptions.svelte';
  import { t } from '../../../lib/i18n.js';
  import Segmented from '../../../components/ui/Segmented.svelte';
  import { appearance } from '../../../lib/appearance.js';
  import { DECK_LAYOUTS } from '../../../lib/decklayout.js';

  $: layoutOptions = DECK_LAYOUTS.map((id) => ({ id, label: $t('settings.controller.deckLayout.' + id) }));
</script>

<SettingGroup>
  <SettingRow id="deckLayout" label={$t('settings.controller.deckLayout')} hint={$t('settings.controller.deckLayoutHint')}>
    <Segmented options={layoutOptions} value={$appearance.deckLayout} label={$t('settings.controller.deckLayout')} on:change={(e) => appearance.update((a) => ({ ...a, deckLayout: e.detail }))} />
  </SettingRow>
  <SettingRow id="controller" label={$t('settings.general.controller')} under>
    <ControllerOptions />
  </SettingRow>
</SettingGroup>
