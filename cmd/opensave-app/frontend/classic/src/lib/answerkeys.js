// What a key answers to a question on screen (ConfirmDialog): true for yes,
// false for no, null for nothing.
//
// Enter presses the button that has the focus by itself. Answered here as well,
// it said yes with the focus on Cancel.
export function answerFor(key, panel, focused) {
  if (key === 'Escape') return false;
  if (key === 'Enter' && !panel?.contains(focused)) return true;
  return null;
}
