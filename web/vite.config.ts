import { writeFileSync } from 'node:fs'
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// Dev server proxies API and ingestion calls to the Go backend, on :8080
// unless MIXDIVE_API names another address, so `npm run dev` (web) and
// `go run .` (server) work together.
// `npm run build` writes to ./dist, which the Go binary embeds (web/embed.go).
const api = process.env.MIXDIVE_API || 'http://localhost:8080'

export default defineConfig({
  plugins: [
    react(),
    // The build empties dist/; put back the one file git tracks there, which
    // keeps `go build` working on a fresh checkout.
    { name: 'keep-dist', closeBundle: () => writeFileSync('dist/.gitkeep', '') },
  ],
  build: { outDir: 'dist' },
  server: {
    proxy: {
      '/api': api,
      '/ingest': api,
    },
  },
})
