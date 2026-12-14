import { describe, it, expect } from 'vitest';
import { deckLayoutOn, deckTabStep, deckHints, DECK_TABS } from './decklayout.js';

describe('the Steam Deck layout', () => {
  it('is on by itself on a Steam Deck or a handheld, or when set', () => {
    expect(deckLayoutOn('auto', { deviceType: 'deck' })).toBe(true);
    expect(deckLayoutOn('auto', { deviceType: 'desktop' })).toBe(false);
    expect(deckLayoutOn('auto', { deviceType: 'handheld' })).toBe(true);
    expect(deckLayoutOn('on', { deviceType: 'desktop' })).toBe(true);
    expect(deckLayoutOn('off', { deviceType: 'deck' })).toBe(false);
  });
  it('steps through the tabs round the ends, a game counting as the Library', () => {
    expect(deckTabStep('home', 1)).toBe('activity');
    expect(deckTabStep('home', -1)).toBe('settings');
    expect(deckTabStep('settings', 1)).toBe('home');
    expect(deckTabStep('game', 1)).toBe('activity');
    expect(DECK_TABS[0]).toBe('home');
  });
  it('says what the buttons do where you are', () => {
    expect(deckHints('home').map((h) => h[0])).toEqual(['A', 'X', 'Y', '☰', 'B']);
    expect(deckHints('game').map((h) => h[0])).toContain('L1 R1');
    expect(deckHints('home', 'needs').map((h) => h[0])).toEqual(['A', 'B']);
  });
  it('in Settings: sections on L2/R2, search on Y; the keyboard when typing', () => {
    expect(deckHints('home', 'settings').map((h) => h[0])).toEqual(['A', 'L2 R2', 'Y', 'B']);
    expect(deckHints('home', 'settings', { textField: true })[0][0]).toBe('STEAM + X');
    expect(deckHints('home', 'needs', { textField: true }).map((h) => h[0])).toEqual(['A', 'B']);
  });
});
