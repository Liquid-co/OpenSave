// The picture over the About page: one of three that move, another one each
// time the page is opened. Two are made of your own games — their covers going
// by, or a slanted wall of them — and one is the OpenSave logo as a level of a
// brick game (lib/brickgame.js). The covers come from the daemon and the hours
// from what it has recorded: nothing is asked of anyone else for it.
import { gameCover, isDaemonURL } from './api.js';
import { playLength } from './format.js';
import { dateLocale } from './i18n.js';
import { playedTotal } from './gamepage.js';

export const PICTURES = ['flow', 'wall', 'bricks'];
/** With fewer covers than this there is no row of them, nor a wall. */
export const ENOUGH_COVERS = 5;
/** The most covers taken: those of the games played longest. */
export const MOST_COVERS = 12;
/** Under this many hours in all, they are not what the page opens with. */
export const HOURS_TO_SAY = 10;
const HOUR = 3_600_000;

/** Which picture this time: any of them with the same chance, but never the
 *  one shown last. */
export function pickPicture(covers, last = '', random = Math.random) {
  if (covers < ENOUGH_COVERS) return 'bricks';
  const can = PICTURES.filter((p) => p !== last);
  return can[Math.min(can.length - 1, Math.floor(random() * can.length))];
}

const LAST_KEY = 'opensave.aboutPicture';
export function lastPicture(storage = globalThis.localStorage) {
  try {
    return storage?.getItem(LAST_KEY) ?? '';
  } catch {
    return '';
  }
}
export function rememberPicture(picture, storage = globalThis.localStorage) {
  try {
    storage?.setItem(LAST_KEY, picture);
  } catch {}
}

/** How long the games were played in all, on every device. `report` is
 *  Activity's list of games. */
export function playedInAll(games, report = []) {
  const told = new Map(report.map((g) => [g.gameId, g]));
  return Object.values(games ?? {}).reduce((sum, g) => sum + playedTotal(told.get(g.id), g), 0);
}

/** Its whole hours, or 0 for too few to say. */
export function hoursToSay(ms) {
  const h = Math.floor((ms ?? 0) / HOUR);
  return h >= HOURS_TO_SAY ? h : 0;
}

/** What a text with hours in it takes: the number, and how it is written. */
export const inHours = (n) => ({ n, hours: n.toLocaleString(dateLocale()) });

/** The time beside a game's name: "12 hours", "45 min", nothing for none. */
export function playedWords(ms, t) {
  const h = Math.round((ms ?? 0) / HOUR);
  if (h >= 1) return t('settings.about.hours', inHours(h));
  return ms >= 60_000 ? playLength(ms) : '';
}

/** The games a picture is made of: played longest first, then played last.
 *  Those whose cover is explicit are left out. */
export function pictureGames(games, report = []) {
  const told = new Map(report.map((g) => [g.gameId, g]));
  return Object.values(games ?? {})
    .filter((g) => !g.coverExplicit)
    .map((g) => ({
      id: g.id,
      name: g.name ?? '',
      ms: playedTotal(told.get(g.id), g),
      last: told.get(g.id)?.lastPlayedAt || Date.parse(g.lastPlayedAt) || 0,
      src: gameCover(g, true)
    }))
    .filter((g) => g.src)
    .sort((a, b) => b.ms - a.ms || b.last - a.last || a.name.localeCompare(b.name));
}

// One cover, read whole, so that a picture never shows a gap filling in. One
// of the daemon's is fetched, which is also how it says a cover is explicit;
// one of your own from elsewhere can only be shown.
async function readCover(src, signal) {
  if (!isDaemonURL(src)) {
    const img = new Image();
    img.src = src;
    await img.decode();
    return src;
  }
  const res = await fetch(src, { signal });
  if (!res.ok || res.headers.get('X-Cover-Explicit') === '1') return '';
  return URL.createObjectURL(await res.blob());
}

/**
 * The covers of the first `want` of these games that have one, each game with
 * the `url` to show. A game without is passed over for the next one. After
 * `wait` ms it is those that have come.
 */
export async function loadCovers(list, { want = MOST_COVERS, wait = 2500, read = readCover } = {}) {
  const stop = new AbortController();
  let late = false;
  let end;
  const timeUp = new Promise((done) => (end = setTimeout(() => done((late = true)), wait)));
  const got = [];
  for (let at = 0; got.length < want && at < list.length && !late; ) {
    const batch = list.slice(at, at + want - got.length);
    at += batch.length;
    const urls = batch.map(() => '');
    const reads = batch.map((g, i) =>
      read(g.src, stop.signal).then(
        (url) => {
          // One that comes after the time is up is not shown, so let go of.
          if (late) dropCovers([{ url }]);
          else urls[i] = url;
        },
        () => {}
      )
    );
    await Promise.race([Promise.all(reads), timeUp]);
    batch.forEach((g, i) => urls[i] && got.push({ ...g, url: urls[i] }));
  }
  clearTimeout(end);
  if (late) stop.abort();
  return got;
}
export function dropCovers(covers) {
  for (const c of covers) if (c.url?.startsWith('blob:')) URL.revokeObjectURL(c.url);
}

// ── The covers going by ──

/**
 * Who stands where at a step: the covers from left to right around the middle
 * seat, 0. `at` stays with a cover as it moves on a seat, so it is the same
 * one on the page; `i` is which game it is. One more waits unseen at each end,
 * to come in and to have gone out.
 */
export function seatsAt(step, count) {
  const shown = Math.min(8, count);
  const left = Math.floor((shown - 1) / 2);
  return Array.from({ length: shown + 2 }, (_, n) => {
    const seat = n - left - 1;
    const at = step + seat;
    return { at, seat, i: ((at % count) + count) % count, unseen: n === 0 || n === shown + 1 };
  });
}

/** Where a seat is, on a stage 330 high with the middle seat at 0. */
export function seatTransform(seat) {
  if (!seat) return 'translate3d(0, 0, 60px) rotateY(0deg)';
  const side = Math.sign(seat);
  const k = Math.abs(seat) - 1;
  return `translate3d(${side * (134 + k * 106)}px, 0, ${-120 - k * 40}px) rotateY(${side * -46}deg)`;
}

// ── The wall ──

/** A cover's width with the gap after it, in the wall's own pixels. */
export const PITCH = 110;
/** How far a row drifts in a second. */
export const DRIFT = 23;
/** How long a cover stays lit, in seconds. */
export const LIT_FOR = 2.6;
const WALL_WIDTH = 1400;
// Between these a cover in the row that is lit is seen whole: further left it
// runs out of the picture's side, further right out of its top. Always four
// covers or more.
const SEEN_FROM = 165;
const SEEN_TO = 690;

/** The rows: which game each starts with, and how often its covers come
 *  round, enough to fill the wall wherever the row has drifted to. */
export function wallRows(count) {
  const copies = Math.ceil(WALL_WIDTH / (count * PITCH)) + 1;
  return [0, 0.4, 0.7, 0.2].map((share, r) => ({ first: Math.round(count * share) % count, copies, back: r % 2 === 0 }));
}

/**
 * The next cover to light in a row that has drifted `offset` to the left: of
 * those seen whole for as long as it stays lit, the one longest not lit
 * (`lit`: the games lit so far, the last one last), or the most central of
 * those never lit. A row starts over after `count` covers, so one lit across
 * that moment is lit in its next place too: `spots` are the places in the row
 * to light, `i` is the game.
 */
export function nextLit({ offset, count, copies, first = 0, lit = [] }) {
  const game = (n) => (first + n) % count;
  let best = null;
  for (let n = 0; n < count * copies; n++) {
    const x = n * PITCH - offset;
    if (x - DRIFT * LIT_FOR < SEEN_FROM || x > SEEN_TO) continue;
    const when = lit.lastIndexOf(game(n));
    const off = Math.abs(x - (SEEN_FROM + SEEN_TO) / 2);
    if (!best || when < best.when || (when === best.when && off < best.off)) best = { n, when, off };
  }
  const startsOver = offset + DRIFT * (LIT_FOR + 0.6) >= count * PITCH;
  return { i: game(best.n), spots: startsOver && best.n >= count ? [best.n, best.n - count] : [best.n] };
}
