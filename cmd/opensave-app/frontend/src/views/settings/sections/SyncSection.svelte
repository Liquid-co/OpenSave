<script>
  // Sync: what happens when a game is new here, how games are matched with
  // your other devices, and how fast saves may move over the internet.
  import Select from '../../../components/ui/Select.svelte';
  import SettingGroup from '../../../components/ui/SettingGroup.svelte';
  import SettingRow from '../../../components/ui/SettingRow.svelte';
  import Switch from '../../../components/ui/Switch.svelte';
  import { t } from '../../../lib/i18n.js';

  export let draft;
  export let save = () => {};

  const flip = (key) => (e) => {
    draft[key] = e.detail;
    save();
  };
  // In KB/s, 0 being no limit. A speed set another way is listed too.
  const SPEEDS = [0, 100, 500, 1024, 5120, 10240];
  $: speeds = SPEEDS.includes(draft.speedLimit) ? SPEEDS : [...SPEEDS, draft.speedLimit].sort((a, b) => a - b);
  const inWords = (kb) => (kb >= 1024 ? `${+(kb / 1024).toFixed(1)} MB/s` : `${kb} KB/s`);
</script>

<SettingGroup title={$t('settings.sync.newGames')}>
  <SettingRow id="autoSyncOnTrack" label={$t('settings.sync.autoSyncOnTrack')} hint={$t('settings.sync.autoSyncOnTrackHint')}>
    <Switch checked={draft.autoSyncOnTrack} label={$t('settings.sync.autoSyncOnTrack')} on:change={flip('autoSyncOnTrack')} />
  </SettingRow>
  <SettingRow id="detectNewGames" label={$t('settings.sync.detectNewGames')} hint={$t('settings.sync.detectNewGamesHint')}>
    <Switch checked={draft.detectNewGames} label={$t('settings.sync.detectNewGames')} on:change={flip('detectNewGames')} />
  </SettingRow>
  <SettingRow id="unknownGame" label={$t('settings.sync.unknownGameLabel')} hint={$t('settings.sync.unknownGameHint')} more={$t('settings.sync.unknownGameMore')} control="s-unknown-game">
    <Select
      id="s-unknown-game"
      bind:value={draft.unknownGameFromPeer}
      options={[
        { value: 'track', label: $t('settings.sync.unknownGame.track') },
        { value: 'ask', label: $t('settings.sync.unknownGame.ask') }
      ]}
    />
  </SettingRow>
</SettingGroup>

<SettingGroup title={$t('settings.sync.acrossDevices')}>
  <SettingRow id="matchByAppId" label={$t('settings.sync.matchByAppId')} hint={$t('settings.sync.matchByAppIdHint')} more={$t('settings.sync.matchByAppIdMore')}>
    <Switch checked={draft.matchByAppId} label={$t('settings.sync.matchByAppId')} on:change={flip('matchByAppId')} />
  </SettingRow>
  <SettingRow id="speedLimit" label={$t('settings.sync.bandwidthLimit')} hint={$t('settings.sync.speedHint')} control="s-limit">
    <Select id="s-limit" bind:value={draft.speedLimit} options={speeds.map((v) => ({ value: v, label: v > 0 ? inWords(v) : $t('settings.sync.noLimit') }))} />
  </SettingRow>
</SettingGroup>
