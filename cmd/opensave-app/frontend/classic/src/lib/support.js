// Asking for support: a line in the bell once your games have been played for
// a hundred hours in all, on every device together, and again at the hours
// below. It comes while nothing needs you, once for each, and is read and put
// away like the others there. Both interfaces keep the same note of it, so
// changing between them is not asked twice.
import { NOTIFY_DAYS } from './notifications.js';
import { dateLocale } from './i18n.js';

export const MILESTONES = [100, 250, 500, 750, 1000];

const HOUR = 3_600_000;
const DAY = 24 * HOUR;
const ASKED_KEY = 'opensave.supportAsked';
// Where it cannot be kept it is never asked: better that than at every start.
const NEVER = { at: 0, step: Infinity };

/** The last time it was asked here: when (ms), and at which milestone. */
export function loadAsked(storage = globalThis.localStorage) {
  try {
    const v = JSON.parse(storage.getItem(ASKED_KEY) ?? 'null');
    return { at: Number(v?.at) || 0, step: Number(v?.step) || 0 };
  } catch {
    return NEVER;
  }
}

/** Keeps that, and gives back what holds from now on. */
export function saveAsked(asked, storage = globalThis.localStorage) {
  try {
    storage.setItem(ASKED_KEY, JSON.stringify(asked));
    return asked;
  } catch {
    return NEVER;
  }
}

/** How many whole hours the games were played, on every device. `report` is
 *  Activity's list of games; a game it says nothing of has its own count. */
export function hoursPlayed(games, report = []) {
  const told = new Map(report.map((g) => [g.gameId, g]));
  const ms = Object.values(games ?? {}).reduce((sum, g) => {
    const everywhere = (told.get(g.id)?.devices ?? []).reduce((n, d) => n + (d.playtimeMs ?? 0), 0);
    return sum + (everywhere || g.playtimeMs || 0);
  }, 0);
  return Math.floor(ms / HOUR);
}

/** The milestone to ask at now, or 0: the highest one passed, unless it or a
 *  later one was asked at, and not while something needs you. */
export function timeToAsk(hours, asked, needsYou) {
  const step = MILESTONES.filter((m) => m <= hours).at(-1) ?? 0;
  return needsYou === 0 && step > asked.step ? step : 0;
}

/**
 * The line as the bell lists it, or none: from when it was asked until the
 * bell has been opened, and then as long as anything else that happened
 * stays. `t` is the translate function, `go` where the line leads.
 */
export function supportLine({ hours, asked, seenAt, now = Date.now() }, t, go) {
  const unread = asked.at > seenAt;
  if (!asked.at || hours < asked.step || (!unread && now - asked.at >= NOTIFY_DAYS * DAY)) return [];
  return [
    {
      id: `support:${asked.step}`,
      kind: 'support',
      title: t('notifications.support.title', { n: hours, hours: hours.toLocaleString(dateLocale()) }),
      detail: t('notifications.support.detail'),
      unread,
      atMs: asked.at,
      go
    }
  ];
}
