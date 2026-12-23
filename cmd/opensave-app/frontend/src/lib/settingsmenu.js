// Settings is a menu over the app, not a page (the SettingsV3 board): opened
// on top of wherever you are, and closed back to it. Its sections, which one
// is open, and finding a setting by what it is called.
import { writable } from 'svelte/store';
import { NOTIFY_EVENTS } from './notifyprefs.js';

/** The sections, in the order the menu lists them. */
export const SECTIONS = ['general', 'appearance', 'sync', 'devices', 'cloud', 'notifications', 'storage', 'controller', 'advanced', 'about'];

// The old page's tabs, which links around the app (and a notification's
// saved destination) still name.
const FROM_TAB = { general: 'general', sync: 'sync', storage: 'storage', advanced: 'advanced', support: 'about' };

/** Which section a request means: a section, an old tab, or the first. */
export function sectionFor(params = {}) {
  const asked = params?.section ?? params?.tab;
  if (SECTIONS.includes(asked)) return asked;
  return FROM_TAB[asked] ?? 'general';
}

/** Whether OpenSave can wait in the system tray: not on macOS, where closing
 *  the window quits it (cmd/opensave-app/tray_other.go). */
export const HAS_TRAY = !/Mac/i.test(globalThis.navigator?.platform ?? '');

/** null while closed; {section, focus} while open. `focus` is a setting's
 *  id to bring into view (a search result, a link to one setting). */
export const settingsMenu = writable(null);

/** The section shown. It stays the one the menu was closed on while the menu
 *  goes: showing another by then left the first behind, its timers running. */
export const settingsSection = writable(SECTIONS[0]);
settingsMenu.subscribe((open) => open && settingsSection.set(open.section));

export function openSettings(params = {}) {
  settingsMenu.set({ section: sectionFor(params), focus: params?.focus ?? null });
}
export function closeSettings() {
  settingsMenu.set(null);
}

/**
 * Every setting, by section and by the group it sits in there, as the
 * catalog names it — its label, and its line where it has one: what search
 * looks through. Each id is the row's anchor too (`set-<id>`), so a result
 * can take you to it.
 *
 * The rows say little, so each setting also has other words for itself in
 * the catalog (`settings.words.<id>`), read only by search: what it used to
 * be called, what other apps call it, what a row no longer spells out.
 */
const eventsOf = (kind) => Object.fromEntries(Object.keys(NOTIFY_EVENTS).filter((k) => NOTIFY_EVENTS[k].kind === kind).map((k) => ['notify-' + k, ['notifyPrefs.event.' + k]]));
export const SETTINGS_INDEX = [
  ['general', 'settings.general.thisDevice', {
    deviceName: ['settings.general.deviceName', 'settings.general.deviceNameHint'],
    deviceType: ['settings.general.deviceType', 'settings.general.typeHint'],
    deviceId: ['settings.general.deviceId', 'settings.general.deviceIdHint']
  }],
  ['general', '', {
    language: ['settings.language'],
    startOnBoot: ['settings.general.startOnBoot', 'settings.general.startOnBootHint'],
    ...(HAS_TRAY ? { closeToTray: ['settings.general.closeToTray', 'settings.general.closeToTrayHint'] } : {}),
    betas: ['settings.general.offerBetas', 'settings.general.betasStable'],
    setupGuide: ['settings.general.setupGuide', 'settings.general.setupGuideHint']
  }],

  ['appearance', '', { interface: ['settings.interface.classic', 'settings.interface.classicHint'] }],
  ['appearance', 'settings.appearance.themes', {
    theme: ['settings.appearance.themes'],
    lightDark: ['settings.appearance.lightDark'],
    accent: ['settings.appearance.accent', 'settings.appearance.accentHint'],
    coverColours: ['settings.appearance.coverColours', 'settings.appearance.coverColoursHint'],
    sameLook: ['settings.appearance.sameLook', 'settings.appearance.sameLookHint']
  }],
  ['appearance', 'settings.appearance.layout', {
    backdrop: ['settings.appearance.backdrop', 'settings.appearance.backdropHint'],
    backdropCycle: ['settings.appearance.backdropCycle', 'settings.appearance.backdropCycleHint'],
    sidebar: ['settings.appearance.sidebar'],
    keepPlace: ['settings.appearance.keepPlace', 'settings.appearance.keepPlaceHint'],
    size: ['settings.appearance.size', 'settings.appearance.sizeHint'],
    animations: ['settings.appearance.animations', 'settings.appearance.animationsHint']
  }],
  ['appearance', 'settings.general.library', {
    library: ['home.viewOptions.covers'],
    tilesPerRow: ['home.viewOptions.tilesPerRow'],
    tileSize: ['home.viewOptions.tileSize'],
    recentRow: ['home.viewOptions.overview']
  }],

  ['sync', 'settings.sync.newGames', {
    autoSyncOnTrack: ['settings.sync.autoSyncOnTrack', 'settings.sync.autoSyncOnTrackHint'],
    detectNewGames: ['settings.sync.detectNewGames', 'settings.sync.detectNewGamesHint'],
    unknownGame: ['settings.sync.unknownGameLabel', 'settings.sync.unknownGameHint']
  }],
  ['sync', 'settings.sync.acrossDevices', {
    matchByAppId: ['settings.sync.matchByAppId', 'settings.sync.matchByAppIdHint'],
    speedLimit: ['settings.sync.bandwidthLimit', 'settings.sync.speedHint']
  }],

  ['devices', '', { pairing: ['settings.devices.pairing', 'settings.devices.pairingHint'] }],
  ['devices', 'settings.sync.relay', {
    relayUrl: ['settings.sync.relayUrl', 'settings.sync.relayUrlHint'],
    hostRelay: ['settings.sync.hostRelay', 'settings.sync.hostRelayHint']
  }],

  ['cloud', '', { cloudBackup: ['home.cloudBackup', 'settings.cloud.hint'] }],

  ['notifications', 'settings.notifications.attention', eventsOf('attention')],
  ['notifications', 'settings.notifications.message', eventsOf('message')],
  ['notifications', 'settings.notifications.outside', {
    desktopNotes: ['settings.notifications.desktop', 'settings.notifications.desktopHint'],
    quietWhilePlaying: ['settings.notifications.quiet', 'settings.notifications.quietHint'],
    notifications: ['settings.notifications.example', 'settings.notifications.exampleHint']
  }],

  ['storage', '', {
    spaceUsed: ['settings.storage.spaceUsed'],
    shareFiles: ['settings.storageUsage.shareLabel', 'settings.storageUsage.shareHint'],
    canRestore: ['settings.storage.canRestore'],
    checkEvery: ['settings.snapshotChecks.checkAuto']
  }],
  ['storage', 'settings.storage.keep', {
    maxAuto: ['settings.storage.maxAuto', 'settings.storage.maxAutoHint'],
    maxManual: ['settings.storage.maxManual', 'settings.storage.maxManualHint'],
    applyLimits: ['settings.storage.applyLimits', 'settings.storage.applyLimitsHint'],
    autoDelete: ['settings.storage.autoDelete', 'settings.storage.autoDeleteHint']
  }],
  ['storage', 'settings.storage.folders', {
    snapshotsFolder: ['settings.storage.snapshotsFolder', 'settings.storage.snapshotsFolderHint'],
    safetyFolder: ['settings.storage.safetyFolder', 'settings.storage.safetyFolderHint']
  }],

  ['controller', '', {
    controller: ['settings.controller.use', 'settings.controller.useHint'],
    deckLayout: ['settings.controller.deckLayout', 'settings.controller.deckLayoutHint'],
    controllerButtons: ['settings.controller.buttonsAria']
  }],

  ['advanced', 'settings.advanced.finding', {
    scanPaths: ['settings.storage.scanPaths', 'settings.storage.scanPathsHint'],
    excludePaths: ['settings.storage.excludePaths', 'settings.storage.excludePathsHint']
  }],
  ['advanced', 'settings.advanced.betweenDevices', {
    pathTranslation: ['settings.advanced.pathTranslation', 'settings.advanced.pathTranslationHint'],
    port: ['settings.advanced.daemonPort', 'settings.advanced.daemonPortHint']
  }],
  ['advanced', 'settings.reset.title', { reset: ['settings.reset.label', 'settings.reset.hint'] }],

  ['about', '', {
    version: ['sidebar.nav.whatsNew'],
    support: ['settings.support.title', 'settings.about.why'],
    discord: ['settings.about.discord']
  }]
].flatMap(([section, group, rows]) => Object.entries(rows).map(([id, [label, hint = '']]) => ({ section, group, id, label, hint, words: 'settings.words.' + id })));

// Whether `text` has a word starting with `word`: "port" finds "Daemon
// port", not "Support". Writing without spaces between words (Chinese,
// Japanese) is matched anywhere.
const SPACELESS = /[぀-ヿ㐀-鿿가-힯]/;
const escape = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
function hasWord(text, word) {
  if (SPACELESS.test(word)) return text.includes(word);
  return new RegExp(String.raw`(^|[^\p{L}\p{N}])` + escape(word), 'u').test(text);
}

/**
 * The settings whose name, line, group, section or other words have every
 * word of `query` — at the start of one of theirs — those matching by name
 * first, then in the menu's order. `t` translates a catalog key: search
 * reads the language the app is in.
 */
export function searchSettings(query, t, index = SETTINGS_INDEX) {
  const words = String(query ?? '')
    .toLocaleLowerCase()
    .split(/\s+/)
    .filter(Boolean);
  if (!words.length) return [];
  const found = [];
  index.forEach((entry, order) => {
    const name = t(entry.label).toLocaleLowerCase();
    const rest = [entry.hint, entry.words, entry.group, 'settings.section.' + entry.section]
      .filter(Boolean)
      .map((key) => t(key))
      .join(' ')
      .toLocaleLowerCase();
    if (!words.every((w) => hasWord(name, w) || hasWord(rest, w))) return;
    const byName = words.every((w) => hasWord(name, w));
    found.push({ ...entry, byName, order });
  });
  return found.sort((a, b) => Number(b.byName) - Number(a.byName) || a.order - b.order).map(({ byName, order, ...e }) => e);
}
