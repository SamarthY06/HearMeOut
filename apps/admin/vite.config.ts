import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// The admin API has no CORS layer (it is meant to sit behind a private
// reverse proxy in prod). In dev we proxy same-origin requests to the Go
// server so the browser never makes a cross-origin call.
const API_TARGET = process.env.VITE_API_TARGET ?? 'http://localhost:8080';

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5174,
    proxy: {
      '/v1': { target: API_TARGET, changeOrigin: true },
    },
  },
});
