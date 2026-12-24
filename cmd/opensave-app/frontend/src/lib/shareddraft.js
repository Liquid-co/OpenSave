// A game's settings form, and what of it is one for all your devices: "Sync
// automatically" and the files that shouldn't sync. Another device can change
// them while the form is open. The form follows, except where the same thing
// was changed in it and waits for Save: saved, that is the later choice, and
// all the devices go by it.

/** What a game's form shares with the other devices, as the game has it. */
export const sharedOf = (game) => ({ autoSync: game?.autoSync ?? true, syncIgnore: game?.syncIgnore ?? '' });

/** What of it was changed in the form. All a save should send: it holds for
 *  every device, and saving something else is no reason to set it on them. */
export function editedShared(form, was) {
  return Object.fromEntries(Object.keys(was).filter((k) => form[k] !== was[k]).map((k) => [k, form[k]]));
}

/** The form with what another device changed, less what was changed in it. */
export const followShared = (form, was, now) => ({ ...form, ...now, ...editedShared(form, was) });

export const sameShared = (a, b) => Object.keys(a).every((k) => a[k] === b[k]);
