import { defineConfig, type Plugin } from 'vite';

export default defineConfig(async ({ command, mode }) => {
  const plugins: Plugin[] = [];
  if (command === 'serve' && mode === 'mock') {
    const { mockPlugin } = await import('./dev/mock-api.ts');
    plugins.push(mockPlugin());
  }
  return { plugins, server: { port: 5173, strictPort: true }, preview: { port: 4173, strictPort: true } };
});
