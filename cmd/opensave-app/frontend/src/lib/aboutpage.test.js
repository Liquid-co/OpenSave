import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { PICTURES, pickPicture, lastPicture, rememberPicture, playedInAll, hoursToSay, playedWords, pictureGames, loadCovers, dropCovers, seatsAt, seatTransform, wallRows, nextLit, PITCH, DRIFT, LIT_FOR } from './aboutpage.js';

vi.mock('./api.js', async (original) => {
  const real = await original();
  return { ...real, isDaemonURL: (url) => url.startsWith('http://daemon/') };
});

const HOUR = 3_600_000;
const t = (key, p) => `${key}:${JSON.stringify(p ?? {})}`;

describe('which picture', () => {
  it('is any of the three with the same chance, never the last one again', () => {
    for (const last of ['', ...PICTURES]) {
      const count = {};
      for (let n = 0; n < 6000; n++) {
        const p = pickPicture(9, last, () => (n + 0.5) / 6000);
        count[p] = (count[p] ?? 0) + 1;
      }
      const can = PICTURES.filter((p) => p !== last);
      expect(Object.keys(count).sort()).toEqual([...can].sort());
      for (const p of can) expect(count[p]).toBe(6000 / can.length);
    }
  });
  it('is one of them even for the largest number a random one can be', () => {
    expect(PICTURES).toContain(pickPicture(9, '', () => 1));
    expect(PICTURES).toContain(pickPicture(9, 'bricks', () => 0.9999999999999999));
  });
  it('is the brick game with fewer than five covers, also twice in a row', () => {
    for (const covers of [0, 1, 4]) for (const last of ['', ...PICTURES]) expect(pickPicture(covers, last, () => 0)).toBe('bricks');
    expect(pickPicture(5, 'bricks', () => 0)).toBe('flow');
  });
  it('is remembered, and forgotten without harm where nothing can be kept', () => {
    const kept = {};
    const storage = { getItem: (k) => kept[k] ?? null, setItem: (k, v) => (kept[k] = v) };
    expect(lastPicture(storage)).toBe('');
    rememberPicture('wall', storage);
    expect(lastPicture(storage)).toBe('wall');
    const none = { getItem() { throw new Error('no'); }, setItem() { throw new Error('no'); } };
    expect(lastPicture(none)).toBe('');
    expect(() => rememberPicture('wall', none)).not.toThrow();
    expect(lastPicture(undefined)).toBe('');
  });
});

describe('the hours', () => {
  const games = { a: { id: 'a', playtimeMs: HOUR }, b: { id: 'b', playtimeMs: 2 * HOUR }, c: { id: 'c' } };
  it('are those of every device, or this one where the others are not known', () => {
    const report = [{ gameId: 'a', devices: [{ playtimeMs: HOUR }, { playtimeMs: 5 * HOUR }] }, { gameId: 'gone', devices: [{ playtimeMs: 90 * HOUR }] }];
    expect(playedInAll(games, report)).toBe(8 * HOUR);
    expect(playedInAll(games)).toBe(3 * HOUR);
    expect(playedInAll(null)).toBe(0);
  });
  it('are said from ten on, and never rounded up', () => {
    expect(hoursToSay(9.99 * HOUR)).toBe(0);
    expect(hoursToSay(10 * HOUR)).toBe(10);
    expect(hoursToSay(214.9 * HOUR)).toBe(214);
    expect(hoursToSay(undefined)).toBe(0);
  });
  it('stand beside a name in hours, in minutes for less, and not at all for none', () => {
    expect(playedWords(12.4 * HOUR, t)).toBe('settings.about.hours:{"n":12,"hours":"12"}');
    expect(playedWords(0.6 * HOUR, t)).toBe('settings.about.hours:{"n":1,"hours":"1"}');
    expect(playedWords(1214 * HOUR, t)).toMatch(/"n":1214,"hours":"1.214"/);
    expect(playedWords(20 * 60_000, t)).toMatch(/20/);
    expect(playedWords(20_000, t)).toBe('');
    expect(playedWords(0, t)).toBe('');
    expect(playedWords(undefined, t)).toBe('');
  });
});

describe('the games in it', () => {
  it('are those played longest, then last, without explicit covers', () => {
    const g = (id, more) => ({ id, name: id, appId: id.charCodeAt(0), ...more });
    const games = {
      z: g('z'), a: g('a'), late: g('late', { lastPlayedAt: '2026-12-01T00:00:00Z' }), early: g('early', { lastPlayedAt: '2026-11-01T00:00:00Z' }),
      most: g('most', { playtimeMs: 9 * HOUR }), some: g('some', { playtimeMs: HOUR }), hidden: g('hidden', { playtimeMs: 99 * HOUR, coverExplicit: true }),
      own: g('own', { playtimeMs: 2 * HOUR, coverUrl: 'https://example.com/cover.png' })
    };
    const list = pictureGames(games, [{ gameId: 'some', devices: [{ playtimeMs: HOUR }, { playtimeMs: 20 * HOUR }] }]);
    expect(list.map((x) => x.id)).toEqual(['some', 'most', 'own', 'late', 'early', 'a', 'z']);
    expect(list[2].src).toBe('https://example.com/cover.png');
    expect(list[0].src).toContain('/api/cover?');
    expect(pictureGames(null)).toEqual([]);
  });
});

describe('loading the covers', () => {
  const list = Array.from({ length: 9 }, (_, i) => ({ id: 'g' + i, src: 's' + i }));
  it('takes the first that have one, in order, passing over those that have none', async () => {
    const asked = [];
    const read = async (src) => {
      asked.push(src);
      await new Promise((r) => setTimeout(r, src === 's0' ? 20 : 1));
      if (src === 's1') throw new Error('dropped');
      return src === 's2' ? '' : 'url-' + src;
    };
    const got = await loadCovers(list, { want: 4, read });
    expect(got.map((g) => g.id)).toEqual(['g0', 'g3', 'g4', 'g5']);
    expect(got[0].url).toBe('url-s0');
    expect(asked).toEqual(['s0', 's1', 's2', 's3', 's4', 's5']);
  });
  it('gives what there is when there are not that many', async () => {
    expect(await loadCovers(list.slice(0, 2), { want: 4, read: async (s) => s })).toHaveLength(2);
    expect(await loadCovers([], { read: async (s) => s })).toEqual([]);
    expect(await loadCovers(list, { want: 4, read: async () => '' })).toEqual([]);
  });
  it('does not wait for one that never comes, and lets go of one that comes too late', async () => {
    const dropped = vi.fn();
    const before = URL.revokeObjectURL;
    URL.revokeObjectURL = dropped;
    let signalled = false;
    let bring;
    const read = (src, signal) => {
      if (src !== 's1') return Promise.resolve('blob:' + src);
      signal.addEventListener('abort', () => (signalled = true));
      return new Promise((r) => (bring = () => r('blob:late')));
    };
    const got = await loadCovers(list, { want: 3, wait: 40, read });
    expect(got.map((g) => g.id)).toEqual(['g0', 'g2']);
    expect(signalled).toBe(true);
    bring();
    await new Promise((r) => setTimeout(r, 5));
    expect(dropped).toHaveBeenCalledWith('blob:late');
    dropCovers([...got, { url: 'https://example.com/own.png' }, {}]);
    expect(dropped.mock.calls.map((c) => c[0])).toEqual(['blob:late', 'blob:s0', 'blob:s2']);
    URL.revokeObjectURL = before;
  });

  describe('from the daemon', () => {
    const before = { fetch: globalThis.fetch, create: URL.createObjectURL };
    beforeEach(() => (URL.createObjectURL = () => 'blob:made'));
    afterEach(() => {
      globalThis.fetch = before.fetch;
      URL.createObjectURL = before.create;
    });
    it('leaves out one it calls explicit and one it does not have', async () => {
      const answers = { ok: [200, null], explicit: [200, '1'], none: [404, null] };
      globalThis.fetch = async (url) => {
        const [status, mark] = answers[url.split('/').pop()];
        return { ok: status === 200, headers: { get: (h) => (h === 'X-Cover-Explicit' ? mark : null) }, blob: async () => ({}) };
      };
      const got = await loadCovers(['explicit', 'none', 'ok'].map((id) => ({ id, src: 'http://daemon/' + id })));
      expect(got.map((g) => g.id)).toEqual(['ok']);
      expect(got[0].url).toBe('blob:made');
    });
  });
});

describe('the covers going by', () => {
  it('stand around the middle one, each moving on by one seat a step', () => {
    for (const count of [5, 6, 7, 8, 9, 12]) {
      for (const step of [-3, 0, 1, 11, 400]) {
        const now = seatsAt(step, count);
        const next = seatsAt(step + 1, count);
        const seen = now.filter((s) => !s.unseen);
        expect(seen).toHaveLength(Math.min(8, count));
        expect(new Set(seen.map((s) => s.i)).size, 'a game twice at once').toBe(seen.length);
        expect(now.find((s) => s.seat === 0)).toMatchObject({ at: step, i: ((step % count) + count) % count, unseen: false });
        for (const s of next) {
          const was = now.find((x) => x.at === s.at);
          if (was) expect([was.seat, was.i]).toEqual([s.seat + 1, s.i]);
          else expect(s.unseen, 'one comes in unseen').toBe(true);
        }
        for (const s of now) if (!next.some((x) => x.at === s.at)) expect(s.unseen, 'one goes out unseen').toBe(true);
      }
    }
  });
  it('turn towards the middle and stand further back the further out', () => {
    expect(seatTransform(0)).toBe('translate3d(0, 0, 60px) rotateY(0deg)');
    expect(seatTransform(1)).toBe('translate3d(134px, 0, -120px) rotateY(-46deg)');
    expect(seatTransform(-3)).toBe('translate3d(-346px, 0, -200px) rotateY(46deg)');
  });
});

describe('the wall', () => {
  it('has rows long enough to fill it wherever they have drifted to', () => {
    for (let count = 5; count <= 12; count++) {
      const rows = wallRows(count);
      expect(rows).toHaveLength(4);
      expect(new Set(rows.map((r) => r.first)).size, `two rows alike with ${count}`).toBe(4);
      for (const r of rows) {
        expect(r.first).toBeLessThan(count);
        expect((r.copies - 1) * count * PITCH).toBeGreaterThanOrEqual(1400);
      }
    }
  });
  it('lights one cover after another where it is seen whole, none again until three others were', () => {
    for (let count = 5; count <= 12; count++) {
      const { copies, first } = wallRows(count)[1];
      const length = count * PITCH;
      const lit = [];
      let twice = 0;
      for (let turn = 0; turn < 400; turn++) {
        const offset = (turn * 3 * DRIFT) % length;
        const next = nextLit({ offset, count, copies, first, lit });
        expect(lit.slice(-3)).not.toContain(next.i);
        for (const spot of next.spots) {
          expect(spot).toBeGreaterThanOrEqual(0);
          expect(spot).toBeLessThan(count * copies);
          expect((first + spot) % count, 'lit where another game is').toBe(next.i);
        }
        if (next.spots.length > 1) twice++;
        // From when it lights until it has gone out, also when the row starts
        // over meanwhile.
        for (const s of [0, LIT_FOR / 2, LIT_FOR]) {
          const drifted = (offset + s * DRIFT) % length;
          const seen = next.spots.map((spot) => spot * PITCH - drifted).filter((x) => x >= 165 && x <= 690);
          expect(seen, `${count} covers, turn ${turn}, after ${s} s`).toHaveLength(1);
        }
        lit.push(next.i);
      }
      expect(new Set(lit).size, 'every game has its turn').toBe(count);
      expect(twice, 'the row starting over was tried').toBeGreaterThan(0);
    }
  });
});
