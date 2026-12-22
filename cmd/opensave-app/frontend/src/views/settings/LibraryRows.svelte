<script>
  // How the library looks, as rows of the settings menu. The Library's own
  // View menu (views/home/LibraryViewOptions.svelte) changes the same thing.
  import SettingRow from '../../components/ui/SettingRow.svelte';
  import Segmented from '../../components/ui/Segmented.svelte';
  import Switch from '../../components/ui/Switch.svelte';
  import CoverStyles from '../home/CoverStyles.svelte';
  import { libraryView, TILE_SIZES, COLUMN_CHOICES } from '../../lib/libraryview.js';
  import { t } from '../../lib/i18n.js';

  const set = (patch) => libraryView.update((v) => ({ ...v, ...patch }));
  $: fixed = $libraryView.columns !== 'auto';
  $: columns = COLUMN_CHOICES.map((id) => ({ id, label: id === 'auto' ? $t('home.viewOptions.auto') : String(id) }));
  $: sizes = Object.keys(TILE_SIZES).map((id) => ({ id, label: $t('libraryView.tile.' + id) }));
</script>

<SettingRow id="library" label={$t('home.viewOptions.covers')}>
  <CoverStyles small />
</SettingRow>
<SettingRow id="tilesPerRow" label={$t('home.viewOptions.tilesPerRow')}>
  <Segmented options={columns} value={$libraryView.columns} label={$t('home.viewOptions.tilesPerRow')} on:change={(e) => set({ columns: e.detail })} />
</SettingRow>
<SettingRow id="tileSize" label={$t('home.viewOptions.tileSize')} hint={fixed ? $t('home.viewOptions.fixedNote') : ''}>
  <Segmented options={sizes} value={$libraryView.size} disabled={fixed} label={$t('home.viewOptions.tileSize')} on:change={(e) => set({ size: e.detail })} />
</SettingRow>
<SettingRow id="recentRow" label={$t('home.viewOptions.overview')}>
  <Switch checked={$libraryView.overview} label={$t('home.viewOptions.overview')} on:change={(e) => set({ overview: e.detail })} />
</SettingRow>
