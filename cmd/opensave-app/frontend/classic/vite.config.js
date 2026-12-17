// The classic interface: the one OpenSave has shipped until now, kept as it
// is while the new one is tried (cmd/opensave-app/interface.go). Built with
// the new one's packages, into its own folder, which the app embeds beside
// dist/:  vite build --config classic/vite.config.js
import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { fileURLToPath } from 'node:url';

export default defineConfig({
  root: fileURLToPath(new URL('.', import.meta.url)),
  plugins: [svelte()],
  build: {
    outDir: '../dist-classic',
    emptyOutDir: true,
    // The default warning is about download time on the web. This bundle is
    // embedded in the app and read from disk, so size matters far less.
    chunkSizeWarningLimit: 1500
  }
});
