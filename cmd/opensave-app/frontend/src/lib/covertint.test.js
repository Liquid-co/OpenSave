import { describe, it, expect } from 'vitest';
import { tintFromPixels, tintVars, holdFromPixels } from './covertint.js';
import { hexToHsv, contrast } from './appearance.js';

const pixels = (...list) => {
  const out = [];
  for (const [rgb, n] of list) for (let i = 0; i < n; i++) out.push(...rgb, 255);
  return new Uint8ClampedArray(out);
};

describe('tintFromPixels', () => {
  it('takes the colourful part, not the average', () => {
    // Mostly near-black, a little strong gold: gold, not brown.
    const hex = tintFromPixels(pixels([[12, 10, 8], 80], [[220, 170, 60], 20]));
    const { h } = hexToHsv(hex);
    expect(h).toBeGreaterThan(30);
    expect(h).toBeLessThan(50);
  });
  it('averages hues round the circle', () => {
    const { h } = hexToHsv(tintFromPixels(pixels([[230, 30, 60], 50], [[230, 60, 30], 50])));
    expect(h < 15 || h > 345).toBe(true);
  });
  it('gives nothing for a cover with next to no colour', () => {
    expect(tintFromPixels(pixels([[128, 128, 128], 90], [[250, 250, 250], 10]))).toBeNull();
    expect(tintFromPixels(new Uint8ClampedArray())).toBeNull();
  });
});

describe('holdFromPixels', () => {
  it('leaves a dark cover, and one with a few bright parts, as it is', () => {
    expect(holdFromPixels(pixels([[40, 30, 24], 100]))).toBe(1);
    expect(holdFromPixels(pixels([[14, 12, 12], 88], [[240, 230, 200], 12]))).toBe(1);
    expect(holdFromPixels(new Uint8ClampedArray())).toBe(1);
  });
  it('holds a bright one back, a brighter one further', () => {
    const yellow = holdFromPixels(pixels([[250, 205, 60], 100]));
    const white = holdFromPixels(pixels([[255, 255, 255], 100]));
    expect(yellow).toBeLessThan(0.65);
    expect(white).toBeLessThan(yellow);
    expect(white).toBeGreaterThan(0.4);
  });
  it('brings them to the same light', () => {
    const lin = (v) => ((v / 255 + 0.055) / 1.055) ** 2.4;
    const after = (rgb) => {
      const k = holdFromPixels(pixels([rgb, 100]));
      return 0.2126 * lin(rgb[0] * k) + 0.7152 * lin(rgb[1] * k) + 0.0722 * lin(rgb[2] * k);
    };
    expect(after([255, 255, 255])).toBeCloseTo(after([250, 205, 60]), 1);
  });
});

describe('tintVars', () => {
  it('makes a fill its label reads on', () => {
    const v = tintVars('#e2bd62');
    expect(contrast(v['--game-fill'], v['--game-on-fill'])).toBeGreaterThanOrEqual(4.5);
  });
  it('makes a small label that reads in either theme', () => {
    for (const hex of ['#b85131', '#a039bc', '#f2c724', '#1cbb9d', '#20306a']) {
      expect(contrast(tintVars(hex, 'dark')['--game-label'], '#17171a'), hex).toBeGreaterThanOrEqual(6);
      expect(contrast(tintVars(hex, 'light')['--game-label'], '#ffffff'), hex).toBeGreaterThanOrEqual(6);
    }
  });
});
