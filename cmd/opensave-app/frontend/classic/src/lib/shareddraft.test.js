import { describe, it, expect } from 'vitest';
import { sharedOf, editedShared, followShared, sameShared } from './shareddraft.js';

describe("a game's settings form, with what is one for all devices", () => {
  const was = sharedOf({ autoSync: true, syncIgnore: '*.log' });
  const form = { appId: '620', ...was };

  it('reads a game that has neither', () => {
    expect(sharedOf({})).toEqual({ autoSync: true, syncIgnore: '' });
  });

  it('sends only what was changed here', () => {
    expect(editedShared({ ...form, appId: '400' }, was)).toEqual({});
    expect(editedShared({ ...form, syncIgnore: '' }, was)).toEqual({ syncIgnore: '' });
    expect(editedShared({ ...form, autoSync: false }, was)).toEqual({ autoSync: false });
  });

  it('follows another device, but not over a change that waits for Save', () => {
    const now = { autoSync: false, syncIgnore: '*.log\n*.cfg' };
    expect(followShared(form, was, now)).toEqual({ appId: '620', ...now });
    expect(followShared({ ...form, syncIgnore: '*.tmp' }, was, now)).toEqual({ appId: '620', autoSync: false, syncIgnore: '*.tmp' });
  });

  it('keeps the order of the fields, which the bar for unsaved changes goes by', () => {
    expect(JSON.stringify(followShared(form, was, { autoSync: true, syncIgnore: 'x' }))).toBe('{"appId":"620","autoSync":true,"syncIgnore":"x"}');
  });

  it('tells whether anything changed', () => {
    expect(sameShared(was, { ...was })).toBe(true);
    expect(sameShared(was, { ...was, syncIgnore: '' })).toBe(false);
  });
});
