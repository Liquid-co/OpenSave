// Whether a game's page shows where its save has been (views/game/
// SaveTimeline.svelte), on this device. One choice for every game. Until it is
// made, the timeline is put away where it would be a tall one: a save that has
// been on more than a few devices has a lane for each of them.
import { writable } from 'svelte/store';

const KEY = 'opensave.saveTimeline';

/** The most devices the timeline opens by itself with. */
export const FEW_DEVICES = 3;

export function loadChoice(storage = globalThis.localStorage) {
  try {
    return { shown: true, hidden: false }[storage?.getItem(KEY)] ?? null;
  } catch {
    return null;
  }
}

export function saveChoice(v, storage = globalThis.localStorage) {
  try {
    if (v === null) storage?.removeItem(KEY);
    else storage?.setItem(KEY, v ? 'shown' : 'hidden');
  } catch {}
}

/** true or false once somebody chose; null leaves it to showsTimeline. */
export const timelineChoice = writable(loadChoice());
timelineChoice.subscribe((v) => saveChoice(v));

/** Whether it is shown for a save that has been on this many devices. */
export const showsTimeline = (choice, devices) => choice ?? devices <= FEW_DEVICES;
