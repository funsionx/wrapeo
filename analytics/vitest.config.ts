import { fileURLToPath, URL } from 'node:url'
import { tanstackRouterGenerator } from '@tanstack/router-plugin/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  plugins: [
    tanstackRouterGenerator({
      target: 'react',
      routesDirectory: 'src/app/routes',
      generatedRouteTree: 'src/routeTree.gen.ts',
    }),
    react(),
  ],
  test: {
    coverage: {
      provider: 'v8',
      include: ['src/**/*.{ts,tsx,mjs}', 'scripts/*.mjs'],
      exclude: ['src/routeTree.gen.ts', '**/*.test.*'],
      reporter: ['text', 'html', 'json-summary'],
      thresholds: { statements: 80, branches: 80, functions: 80, lines: 80 },
    },
  },
})
