import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { resolveApiProxyTarget } from './src/api/proxyTarget';

export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      '/api': resolveApiProxyTarget(process.env),
    },
  },
});
