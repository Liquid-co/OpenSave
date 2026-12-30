// Svelte action for what opens over the page from a control: a menu, a panel,
// the colour wheel. A press anywhere else in the app closes it, as it does a
// system menu, and still does what it was for.
//
// A press on the control itself is left to the control, which closes it too:
// taken here as well, the click that follows would open it again. The control
// is in the element the pop-up sits in, unless one is named.
//
// Usage:
//   <div class="panel" use:pressElsewhere={close}>
//   <div class="panel" use:pressElsewhere={{ close, control }}>
export function pressElsewhere(node, options) {
  const { close, control } = typeof options === 'function' ? { close: options } : options;
  const win = node.ownerDocument.defaultView;
  const onPress = (e) => {
    if (!node.contains(e.target) && !(control ?? node.parentElement)?.contains(e.target)) close();
  };
  // On its way down: whatever is pressed can keep a press to itself.
  win.addEventListener('pointerdown', onPress, true);
  return { destroy: () => win.removeEventListener('pointerdown', onPress, true) };
}
