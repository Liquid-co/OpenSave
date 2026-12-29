import { describe, it, expect } from 'vitest';
import { waitingOn, acceptedBy, checkDigits, ASK_WINDOW_MS } from './pairing.js';

describe('checkDigits', () => {
  it('splits four digits', () => {
    expect(checkDigits('0482')).toEqual(['0', '4', '8', '2']);
  });
  it('gives nothing for a missing or malformed code', () => {
    for (const c of [undefined, null, '', '482', '48210', 'abcd', 4821]) {
      expect(checkDigits(c)).toEqual(c === 4821 ? ['4', '8', '2', '1'] : []);
    }
  });
});

describe('waitingOn', () => {
  const at = 1_000_000;
  const map = { deck: { name: 'Steam Deck', code: '4821', at } };
  it('is the request while the other device can still accept', () => {
    expect(waitingOn(map, 'deck', at + ASK_WINDOW_MS - 1)?.code).toBe('4821');
  });
  it('is nothing once the window has gone, or for a device never asked', () => {
    expect(waitingOn(map, 'deck', at + ASK_WINDOW_MS)).toBeNull();
    expect(waitingOn(map, 'laptop', at)).toBeFalsy();
    expect(waitingOn(undefined, 'deck', at)).toBeFalsy();
  });
});

describe('acceptedBy', () => {
  const req = { name: '10.0.0.7:8383', at: 1, known: ['old'] };
  const old = { id: 'old', name: 'Laptop', address: '10.0.0.7' };
  const deck = { id: 'deck', name: 'Steam Deck', address: '10.0.0.7' };
  const other = { id: 'other', name: 'PC', address: '10.0.0.9' };
  it('is nobody until a device at that address is paired', () => {
    expect(acceptedBy(req, {}, '10.0.0.7')).toBeNull();
    expect(acceptedBy(req, { old, other }, '10.0.0.7')).toBeNull();
    expect(acceptedBy(null, { deck }, '10.0.0.7')).toBeNull();
  });
  it('is the device that came since, at the address typed in', () => {
    expect(acceptedBy(req, { old, other, deck }, ' 10.0.0.7 ')?.name).toBe('Steam Deck');
    expect(acceptedBy(req, { v6: { id: 'v6', name: 'V6', address: 'fe80::1' } }, '[fe80::1]')?.name).toBe('V6');
  });
  it('goes by who is new where a name was typed', () => {
    expect(acceptedBy(req, { old }, 'steamdeck.local')).toBeNull();
    expect(acceptedBy(req, { old, deck }, 'steamdeck.local')?.name).toBe('Steam Deck');
  });
});
