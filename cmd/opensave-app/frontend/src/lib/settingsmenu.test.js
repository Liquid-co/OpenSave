import { describe, it, expect } from 'vitest';
import { get } from 'svelte/store';
import { sectionFor, searchSettings, SETTINGS_INDEX, SECTIONS, HAS_TRAY, settingsMenu, settingsSection, openSettings, closeSettings } from './settingsmenu.js';
import en from '../locales/en.json';
import hans from '../locales/zh-Hans.json';
import hant from '../locales/zh-Hant.json';

const t = (key) => en[key] ?? key;

describe('sectionFor', () => {
  it('takes a section, an old tab name, or starts at General', () => {
    expect(sectionFor({ section: 'appearance' })).toBe('appearance');
    expect(sectionFor({ tab: 'storage' })).toBe('storage');
    expect(sectionFor({ tab: 'support' })).toBe('about');
    expect(sectionFor({ tab: 'nonsense' })).toBe('general');
    expect(sectionFor()).toBe('general');
  });
});

describe('the menu', () => {
  it('opens on a section, and at a setting when asked, and closes', () => {
    openSettings({ tab: 'storage', focus: 'maxAuto' });
    expect(get(settingsMenu)).toEqual({ section: 'storage', focus: 'maxAuto' });
    closeSettings();
    expect(get(settingsMenu)).toBe(null);
  });
  it('keeps its section while it closes, and opens on the one asked for', () => {
    openSettings({ section: 'about' });
    closeSettings();
    expect(get(settingsSection)).toBe('about');
    openSettings();
    expect(get(settingsSection)).toBe('general');
    closeSettings();
  });
});

describe('SETTINGS_INDEX', () => {
  it('names a section that exists and words every language has, for every setting', () => {
    for (const catalog of [en, hans, hant]) {
      for (const e of SETTINGS_INDEX) {
        expect(SECTIONS).toContain(e.section);
        for (const key of [e.label, e.words, e.hint, e.group].filter(Boolean)) expect(catalog[key], key).toBeTruthy();
      }
      for (const s of SECTIONS) expect(catalog[`settings.section.${s}`], s).toBeTruthy();
    }
  });
  it('has no words for a setting that is not there', () => {
    const known = new Set(SETTINGS_INDEX.map((e) => e.words));
    expect(Object.keys(en).filter((k) => k.startsWith('settings.words.') && !known.has(k))).toEqual([]);
  });
  it('gives every setting its own id', () => {
    const ids = SETTINGS_INDEX.map((e) => e.id);
    expect(new Set(ids).size).toBe(ids.length);
  });
});

describe('searchSettings', () => {
  it('finds a setting by the words of its name, any case', () => {
    const found = searchSettings('DEVICE name', t).map((e) => e.id);
    expect(found[0]).toBe('deviceName');
  });
  it('puts matches by name before matches in an explanation', () => {
    const found = searchSettings('snapshots', t);
    const firstHint = found.findIndex((e) => !t(e.label).toLowerCase().includes('snapshots'));
    const lastName = found.map((e) => t(e.label).toLowerCase().includes('snapshots')).lastIndexOf(true);
    expect(found.length).toBeGreaterThan(1);
    if (firstHint !== -1) expect(lastName).toBeLessThan(firstHint);
  });
  it('matches the start of a word, not the middle of one', () => {
    const found = searchSettings('port', t).map((e) => e.id);
    expect(found).toContain('port');
    expect(found).not.toContain('support');
  });
  it('matches writing without spaces anywhere in it', () => {
    const zh = { 'settings.advanced.daemonPort': '守护进程端口' };
    const tz = (k) => zh[k] ?? t(k);
    expect(searchSettings('端口', tz).map((e) => e.id)).toContain('port');
  });
  // The rows say little; what they used to say, and what other apps call the
  // same thing, still finds them.
  it.each([
    ['bandwidth', 'speedLimit'],
    ['throttle', 'speedLimit'],
    ['daemon', 'port'],
    ['WebSocket', 'relayUrl'],
    ['WAN', 'hostRelay'],
    ['router', 'hostRelay'],
    ['retention', 'maxAuto'],
    ['prune', 'autoDelete'],
    ['auto-delete', 'autoDelete'],
    ['manual', 'maxManual'],
    ['snapshots folder', 'snapshotsFolder'],
    ['pre-sync', 'safetyFolder'],
    ['checksum', 'canRestore'],
    ['deduplicate', 'shareFiles'],
    ['boot', 'startOnBoot'],
    ['tray', 'startOnBoot'],
    ...(HAS_TRAY ? [['tray', 'closeToTray'], ['minimize', 'closeToTray'], ['quit', 'closeToTray']] : []),
    ['zoom', 'size'],
    ['columns', 'tilesPerRow'],
    ['exclude', 'excludePaths'],
    ['scanner', 'scanPaths'],
    ['translation', 'pathTranslation'],
    ['pattern', 'pathTranslation'],
    ['untrack', 'reset'],
    ['reset tracking', 'reset'],
    ['app id', 'matchByAppId'],
    ['gamepad', 'controller'],
    ['mute', 'quietWhilePlaying'],
    ['conflict', 'notify-conflicts'],
    ['donate', 'support']
  ])('still finds a setting by an older or another name: %s', (asked, id) => {
    expect(searchSettings(asked, t).map((e) => e.id)).toContain(id);
  });
  it('finds a setting by its section too, and nothing for nothing', () => {
    expect(searchSettings('controller', t).some((e) => e.section === 'controller')).toBe(true);
    expect(searchSettings('   ', t)).toEqual([]);
    expect(searchSettings('zzqqxx', t)).toEqual([]);
  });
});
