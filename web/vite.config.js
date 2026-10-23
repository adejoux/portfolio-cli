import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import path from 'node:path';

export default defineConfig({
  plugins: [svelte()],
  build: {
    outDir: path.resolve('../internal/server/static'),
    // The output is embedded in the Go binary, so only the current build
    // belongs here. index.html is served with no-store and the app is a
    // single bundle, so a previous build's assets are never requested.
    emptyOutDir: true,
    assetsDir: 'assets',
  },
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:8080',
    },
  },
});
