import { defineConfig } from 'vite'

export default defineConfig({
  // This is a client-only app; React Query's "use client" directives are for RSC.
  build: { rolldownOptions: { checks: { moduleLevelDirective: false } } },
  server: {
    proxy: { '/api': 'http://127.0.0.1:8080' },
  },
})
