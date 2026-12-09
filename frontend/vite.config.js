import { defineConfig } from 'vite';

export default defineConfig({
  define: { 'process.env.NODE_ENV': JSON.stringify('production') },
  build: {
    outDir: '../internal/server/web/static/react',
    emptyOutDir: true,
    rollupOptions: {
      onwarn(warning, warn) {
        if (warning.code === 'MODULE_LEVEL_DIRECTIVE' && warning.message.includes('"use client"')) return;
        warn(warning);
      },
    },
    lib: {
      entry: { backup: 'src/main.tsx', navigation: 'src/Navigation.tsx', login: 'src/Login.tsx', admin: 'src/Admin.tsx' },
      formats: ['es'],
      fileName: (_format, entry) => entry + '.js',
      cssFileName: 'app',
    },
  },
});
