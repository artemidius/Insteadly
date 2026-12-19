import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'

// The SPA is served by the Go binary in production. During development Vite proxies the
// API, provider webhooks, and health check to a locally running `bin/insteadly`.
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    fs: {
      // styles.css imports the canonical public-site design system from the repo root.
      allow: ['..'],
    },
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/webhooks': 'http://127.0.0.1:8080',
      '/healthz': 'http://127.0.0.1:8080',
      '/site': 'http://127.0.0.1:8080',
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/setupTests.ts'],
    include: ['src/**/*.test.{ts,tsx}'],
    css: false,
    restoreMocks: true,
  },
})
