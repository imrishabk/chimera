// @ts-check
import { defineConfig } from 'astro/config';
import react from '@astrojs/react';

const apiProxyTarget = process.env.API_PROXY_TARGET ?? 'http://localhost:8000';

// https://astro.build/config
export default defineConfig({
  output: 'static',
  integrations: [react()],
  vite: {
    // React ships CommonJS entry points; pre-bundle them so dev hydration gets
    // proper ESM named exports (createRoot, jsx).
    optimizeDeps: {
      include: ['react', 'react-dom', 'react-dom/client', 'react/jsx-runtime', 'react/jsx-dev-runtime'],
    },
    server: {
      proxy: {
        '/api': {
          target: apiProxyTarget,
          changeOrigin: true,
        },
      },
    },
  },
});
