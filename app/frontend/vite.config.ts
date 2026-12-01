
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],

  base: '/static/',

  server: {
    proxy: {
      '/api': {
        target: 'http://localhost:8000',
      },
      '/me': {
        target: 'http://localhost:8000',
      },
      '/ws': {
        target: 'http://localhost:8000',
        ws: true,
      },
    },
  },

  build: {
    outDir: '../static',
    emptyOutDir: true,
  },
});
