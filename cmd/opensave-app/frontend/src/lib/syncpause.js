// Pausing syncing, from the app: the wording, and the calls. The state is the
// daemon's (see internal/syncpause); the app shows it and asks for changes.
import { api } from './api.js';
import { get } from 'svelte/store';
import { toast } from './stores.js';
import { t } from './i18n.js';

const say = (key, params) => get(t)(key, params);

/** The lengths offered wherever pausing is, each said whole: what comes
 *  after "pause syncing" does not come after it in every language. null is
 *  until resumed. */
export const PAUSE_CHOICES = [
  { minutes: 15, key: 'pause.for.15' },
  { minutes: 60, key: 'pause.for.60' },
  { minutes: 180, key: 'pause.for.180' },
  { minutes: null, key: 'pause.for.resume' }
];

/** "for 42 more minutes", "for 1 hour 5 minutes", "until you resume". `tr`
 *  is the translate function: $t in a component, so the words follow it. */
export function pauseLength(pause, now = Date.now(), tr = say) {
  if (!pause?.paused) return '';
  if (pause.untilRestart || !pause.endsAt) return tr('pause.length.resume');
  const minutes = Math.max(0, Math.ceil((pause.endsAt - now) / 60000));
  if (minutes >= 60) {
    const h = Math.floor(minutes / 60);
    const m = minutes % 60;
    return m
      ? tr('pause.length.hoursMinutes', { hours: tr('pause.hours', { n: h }), minutes: tr('pause.minutes', { n: m }) })
      : tr('pause.length.hours', { n: h });
  }
  if (minutes <= 1) return tr('pause.length.moment');
  return tr('pause.length.minutes', { n: minutes });
}

/** Short form for the status bar: "42 min left", "until resumed". */
export function pauseShort(pause, now = Date.now(), tr = say) {
  if (!pause?.paused) return '';
  if (pause.untilRestart || !pause.endsAt) return tr('pause.short.resume');
  const minutes = Math.max(0, Math.ceil((pause.endsAt - now) / 60000));
  if (minutes >= 60) {
    const h = Math.floor(minutes / 60);
    const m = minutes % 60;
    return m ? tr('pause.short.hoursMinutes', { h, m }) : tr('pause.short.hours', { h });
  }
  return tr('pause.short.minutes', { m: Math.max(1, minutes) });
}

export async function pauseSync(minutes) {
  try {
    await api.post('/api/sync/pause', minutes ? { minutes } : { untilRestart: true });
    toast(say(minutes ? 'toast.paused' : 'toast.pausedUntil'), 'success');
  } catch (e) {
    toast(e.message, 'error');
  }
}

export async function resumeSync() {
  try {
    await api.post('/api/sync/resume', {});
    toast(say('toast.resumed'), 'success');
  } catch (e) {
    toast(e.message, 'error');
  }
}
