import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { resolveApiProxyTarget } from './src/api/proxyTarget';

export default defineConfig({
  plugins: [react()],
  server: {
    allowedHosts: ['ato25fu59gn6.shares.zrok.io', '.shares.zrok.io'],
    proxy: {
      '/api': resolveApiProxyTarget(process.env),
    },
  },
});
