import { describe, expect, it } from 'vitest';
import { answerFor } from './answerkeys.js';

const cancel = {};
const panel = { contains: (el) => el === cancel };

describe('answerFor', () => {
  it('leaves Enter to the button that has the focus', () => {
    expect(answerFor('Enter', panel, cancel)).toBe(null);
  });
  it('takes Enter for yes when the focus is outside the question', () => {
    expect(answerFor('Enter', panel, {})).toBe(true);
    expect(answerFor('Enter', null, {})).toBe(true);
  });
  it('takes Escape for no wherever the focus is', () => {
    expect(answerFor('Escape', panel, cancel)).toBe(false);
    expect(answerFor('Escape', panel, {})).toBe(false);
  });
  it('leaves every other key alone', () => {
    expect(answerFor('Tab', panel, {})).toBe(null);
    expect(answerFor(' ', panel, cancel)).toBe(null);
  });
});
