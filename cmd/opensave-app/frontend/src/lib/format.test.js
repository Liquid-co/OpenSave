import { describe, expect, it } from 'vitest';
import { fmtSize, fmtTime, playLength, plural } from './format.js';
import { locale } from './i18n.js';

// The plural tests assert English wording; pin the language so the suite does
// not depend on the machine it runs on.
locale.set('en');

describe('fmtSize', () => {
  it('shows bytes below a kilobyte, KB below a megabyte and MB from one', () => {
    expect(fmtSize(0)).toBe('0 B');
    expect(fmtSize(185)).toBe('185 B');
    expect(fmtSize(1024)).toBe('1.0 KB');
    expect(fmtSize(1536)).toBe('1.5 KB');
    expect(fmtSize(1048575)).toBe('1024.0 KB');
    expect(fmtSize(1048576)).toBe('1.0 MB');
    expect(fmtSize(5 * 1048576 + 104858)).toBe('5.1 MB');
    expect(fmtSize(1073741823)).toBe('1024.0 MB');
    expect(fmtSize(10215702528)).toBe('9.5 GB');
  });
});

describe('fmtTime', () => {
  it('is a dash when there is no time', () => {
    expect(fmtTime('')).toBe('—');
    expect(fmtTime(null)).toBe('—');
  });
  it('formats a real time in the locale', () => {
    const t = '2026-09-24T07:43:24.176Z';
    expect(fmtTime(t)).toBe(new Date(t).toLocaleString());
  });
});

describe('plural', () => {
  it('uses the singular only for one', () => {
    expect(plural(1, 'game')).toBe('1 game');
    expect(plural(0, 'game')).toBe('0 games');
    expect(plural(2, 'copy', 'copies')).toBe('2 copies');
  });
});

describe('playLength', () => {
  it('says how long, in hours and minutes', () => {
    expect(playLength(45 * 60000)).toBe('45 min');
    expect(playLength(3 * 3600000)).toBe('3 h');
    expect(playLength(14 * 3600000 + 20 * 60000)).toBe('14 h 20 min');
    expect(playLength(undefined)).toBe('0 min');
  });
  it('says it in the language of the app', () => {
    locale.set('zh-Hans');
    expect(playLength(75 * 60000)).toBe('1 小时 15 分钟');
    locale.set('zh-Hant');
    expect(playLength(4 * 3600000)).toBe('4 小時');
    locale.set('en');
  });
});
