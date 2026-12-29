/// <reference types="vitest/config" />
import { defineConfig, loadEnv } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

/**
 * Where the dev server sends /api: the local API's port, 8080 unless ROZGOR_API_PORT says otherwise
 * (in the shell, or in rozgor-web/.env.local, which git ignores; the shell wins). The API itself is
 * moved with HTTP_ADDR. Development only: the built app talks to its own origin.
 */
function backend(mode: string): string {
  const port = loadEnv(mode, import.meta.dirname, 'ROZGOR_API_PORT').ROZGOR_API_PORT?.trim() || '8080';
  if (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65_535) {
    throw new Error(`ROZGOR_API_PORT must be a port number (1-65535), got "${port}"`);
  }
  return `http://127.0.0.1:${port}`;
}

export default defineConfig(({ mode }) => ({
  plugins: [react(), tailwindcss()],
  // `npm run dev:mock` (= vite --mode mock) is shorthand for VITE_API_MOCK=1 on any OS.
  define: mode === 'mock' ? { 'import.meta.env.VITE_API_MOCK': JSON.stringify('1') } : {},
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': { target: backend(mode), changeOrigin: false },
      '/healthz': { target: backend(mode), changeOrigin: false },
    },
  },
  preview: {
    port: 4173,
  },
  build: {
    // The Go binary embeds this folder: index.html at the root, hashed files under assets/.
    outDir: 'dist',
    assetsDir: 'assets',
    emptyOutDir: true,
    sourcemap: false,
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    include: ['src/**/*.test.{ts,tsx}'],
    restoreMocks: true,
  },
}));
