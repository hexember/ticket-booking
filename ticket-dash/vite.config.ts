import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// The site and the API share one address, so the session cookie just works.
const api = { target: 'http://localhost:8080', ws: true }

export default defineConfig({
  plugins: [react()],
  server: { port: 5173, strictPort: true, proxy: { '/api': api } },
  preview: { port: 5173, strictPort: true, proxy: { '/api': api } },
})
