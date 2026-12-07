import path from 'path';
import { defineConfig, loadEnv } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import svgr from 'vite-plugin-svgr';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '.', '');
  const backend = `localhost:${env.RGALLERY_PORT || '3000'}`;
  return {
    server: {
      host: '0.0.0.0',
      proxy: {
        '/api/ws': {
          target: `ws://${backend}`,
          ws: true,
          changeOrigin: true,
        },
        '/api': {
          target: `http://${backend}/`,
        },
        '/dist': {
          target: `http://${backend}/`,
        },
        '/fonts': {
          target: `http://${backend}/`,
        },
        '/favicon.ico': {
          target: `http://${backend}/`,
        },
        '/static': {
          target: `http://${backend}/`,
        },
        '/tiles': {
          target: `http://${backend}/`,
        },
      },
    },
    plugins: [react(), tailwindcss(), svgr()],
    resolve: {
      alias: {
        '@': path.resolve(__dirname, '.'),
      },
    },
    build: {
      outDir: '../pkg/dist/spa',
      rollupOptions: {
        input: {
          index: 'index.html',
          sw: 'src/service-worker.js',
        },
      },
    },
  };
});
