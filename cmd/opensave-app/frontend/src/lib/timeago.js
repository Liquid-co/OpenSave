// A stored moment, said the way a person would: "just now", "4 min ago",
// "yesterday". The same thresholds as the CLI's timeAgo, so the app and the
// terminal describe one sync the same way.
//
// Beyond a week the date itself is clearer than a count of days: "Dec 14",
// with the year only when it is not this one. Anything unparseable is returned
// as it came, so a wrong-looking value can be reported instead of vanishing.

import { dateLocale } from './i18n.js';

const SEC = 1000;
const MIN = 60 * SEC;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

/** The date itself, the viewer's way, naming the year only when it isn't
 *  this one. */
export function shortDate(at, now = Date.now()) {
  const d = new Date(at);
  const thisYear = d.getFullYear() === new Date(now).getFullYear();
  return d.toLocaleDateString(dateLocale(), { day: 'numeric', month: 'short', ...(thisYear ? {} : { year: 'numeric' }) });
}

export function timeAgo(iso, now = Date.now()) {
  if (!iso) return 'never';
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return String(iso);
  const d = now - t;
  // A stamp a few seconds in the future is a peer's clock running slightly
  // ahead, not a negative age.
  if (d < 45 * SEC) return 'just now';
  if (d < 90 * SEC) return 'a minute ago';
  if (d < HOUR) return `${Math.round(d / MIN)} min ago`;
  if (d < 90 * MIN) return 'an hour ago';
  if (d < DAY) return `${Math.round(d / HOUR)} hours ago`;
  if (d < 36 * HOUR) return 'yesterday';
  if (d < 7 * DAY) return `${Math.round(d / DAY)} days ago`;
  return shortDate(t, now);
}

// The newest of several stamps, or null when there are none. Used where one
// game gets one line: "synced 4 min ago" is the most recent device.
export function latestOf(stamps) {
  let best = null;
  for (const iso of Object.values(stamps ?? {})) {
    if (iso && (best === null || iso > best)) best = iso;
  }
  return best;
}

/**
 * timeAgo's facts, not its words: what a view needs to say the same thing
 * in its own language (see locales/en.json, "timeAgo."). The thresholds are
 * timeAgo's, so the two never disagree; `text` carries what has no
 * translation — an unparseable stamp as it came, or the date past a week,
 * said the viewer's way.
 */
export function timeAgoParts(iso, now = Date.now()) {
  if (!iso) return { kind: 'never' };
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return { kind: 'invalid', text: String(iso) };
  const d = now - t;
  // A stamp a few seconds in the future is a peer's clock running slightly
  // ahead, not a negative age — as timeAgo says.
  if (d < 45 * SEC) return { kind: 'justNow' };
  if (d < 90 * SEC) return { kind: 'aMinuteAgo' };
  if (d < HOUR) return { kind: 'minutesAgo', n: Math.round(d / MIN) };
  if (d < 90 * MIN) return { kind: 'anHourAgo' };
  if (d < DAY) return { kind: 'hoursAgo', n: Math.round(d / HOUR) };
  if (d < 36 * HOUR) return { kind: 'yesterday' };
  if (d < 7 * DAY) return { kind: 'daysAgo', n: Math.round(d / DAY) };
  return { kind: 'onDate', date: shortDate(t, now) };
}
