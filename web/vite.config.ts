import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { VitePWA } from 'vite-plugin-pwa'
import { fileURLToPath, URL } from 'node:url'

export default defineConfig({
  plugins: [
    vue(),
    VitePWA({
      registerType: 'prompt',
      workbox: {
        // PDF.js ships its worker as an .mjs asset; precache it with the app bundle.
        globPatterns: ['**/*.{js,css,html,mjs}', 'templates/*.json'],
        // JSON templates are downloadable files, not SPA navigation routes.
        // Precache them for offline use and keep index.html out of their response.
        navigateFallbackDenylist: [/^\/templates\/[^/]+\.json$/],
        importScripts: ['/push-worker.js'],
        // The main application entry is currently about 3.2 MB. Keep it precached
        // for reliable offline/PWA updates rather than silently omitting it.
        // The optional HEIC decoder is a ~3.2 MiB lazy-loaded WASM chunk. It is
        // fetched only when a user selects HEIC, so do not force every PWA
        // install/update to download and precache it.
        globIgnores: ['**/assets/heic-to-*.js'],
        maximumFileSizeToCacheInBytes: 4 * 1024 * 1024
      },
      includeAssets: [
        'favicon.ico',
        'favicon.svg',
        'favicon-16x16.png',
        'favicon-32x32.png',
        'apple-touch-icon.png',
        'apple-touch-icon-180x180.png',
        'icons/*.png'
      ],
      // Single manifest source of truth: web/public/manifest.json, linked
      // from index.html. Generating a second one here made browsers pick
      // between two diverging manifests (W5).
      manifest: false
    })
  ],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url))
    }
  },
  server: {
    port: 3000,
    proxy: {
      '/api': {
        target: 'http://localhost:8080',
        changeOrigin: true
      },
      '/system': {
        target: 'http://localhost:8080',
        changeOrigin: true,
        rewrite: (path: string) => `/api/v1${path}`
      },
      '/ws': {
        target: 'ws://localhost:8080',
        ws: true,
        changeOrigin: true,
        rewriteWsOrigin: true
      }
    }
  }
})
