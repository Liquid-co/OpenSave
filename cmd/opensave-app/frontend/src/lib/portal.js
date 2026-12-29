// Svelte action: draws the node at the top of the page, out of whatever it is
// written in. A list would be cut off by the panel it opens in; a dialog, in
// the page area with a stacking context of its own (App.svelte, main), would
// leave the title bar bright and pressable above its dimmed backdrop.
export function portal(node) {
  document.body.appendChild(node);
  return { destroy: () => node.remove() };
}
