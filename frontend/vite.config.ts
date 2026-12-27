import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  // Reads the "@/*" alias from tsconfig.json.
  resolve: { tsconfigPaths: true },
  test: { environment: 'jsdom' },
})
